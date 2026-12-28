package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"MyRreader/internal/models"
	"MyRreader/internal/sync/transport"
)

const (
	quotesSubfolderName          = ".myreader_quotes"
	quotesProcessedSubfolderName = "processed"
	maxQuotePacketBytes    int64 = 2 * 1024 * 1024
)

// SyncQuotes performs event-driven two-way synchronization of quotes, bookmarks, and tags
// through Books/.myreader_quotes/ (pull & merge LWW -> archive to processed/ -> push pending queue).
func (e *Engine) SyncQuotes(ctx context.Context) (pulled int, pushed int, errs []string) {
	if e.cfg.Transport == nil || e.cfg.Repo == nil {
		return 0, 0, []string{"движок синхронизации не инициализирован"}
	}
	if !e.isConnected() || !e.syncMetadataEnabled() {
		return 0, 0, nil
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	pulled, pushed, errs = e.syncQuotesLocked(ctx)
	if pulled > 0 {
		e.emitQuotesUpdated()
	}
	if pulled > 0 || pushed > 0 {
		e.emitUpdated()
	}
	return pulled, pushed, errs
}

// TrySyncQuotes runs SyncQuotes only if no other sync is currently holding the engine mutex.
// Intended for background tickers so they do not stall on a full Sync and fail with an expired context.
func (e *Engine) TrySyncQuotes(ctx context.Context) (pulled int, pushed int, errs []string, ran bool) {
	if e.cfg.Transport == nil || e.cfg.Repo == nil {
		return 0, 0, nil, false
	}
	if !e.isConnected() || !e.syncMetadataEnabled() || ctx.Err() != nil {
		return 0, 0, nil, false
	}
	if !e.mu.TryLock() {
		return 0, 0, nil, false
	}
	defer e.mu.Unlock()
	if ctx.Err() != nil {
		return 0, 0, nil, false
	}

	pulled, pushed, errs = e.syncQuotesLocked(ctx)
	if pulled > 0 {
		e.emitQuotesUpdated()
	}
	if pulled > 0 || pushed > 0 {
		e.emitUpdated()
	}
	return pulled, pushed, errs, true
}

func (e *Engine) emitQuotesUpdated() {
	if e.cfg.EmitQuotesUpdated != nil {
		e.cfg.EmitQuotesUpdated()
	}
}

func (e *Engine) syncQuotesLocked(ctx context.Context) (pulled int, pushed int, errs []string) {
	if e.cfg.Repo == nil || e.cfg.Transport == nil || !e.syncMetadataEnabled() {
		return 0, 0, nil
	}

	_ = e.cfg.Repo.BackfillBookmarkSyncIDs()
	if tid := strings.TrimSpace(e.cfg.Transport.ID()); tid != "" {
		_, _ = e.cfg.Repo.EnsureBookmarksSeededForTransport(tid)
	}
	_, _ = e.cfg.Repo.RelinkOrphanQuotesAndAnchors()

	localDeviceID := e.effectiveDeviceID()

	pendingQueue, qErr := e.cfg.Repo.ListQuoteSyncQueue()
	if qErr != nil {
		errs = append(errs, fmt.Sprintf("очередь цитат: %v", qErr))
	}

	quotesDir := e.booksRelPath(quotesSubfolderName)
	listCtx, listCancel := withOpTimeout(ctx, apiOpTimeout)
	children, dirExists, fErr := e.listOrCreateDir(listCtx, quotesDir, len(pendingQueue) > 0)
	listCancel()
	if fErr != nil {
		errs = append(errs, fmt.Sprintf("папка цитат (.myreader_quotes): %v", fErr))
		e.logEvent("warn", "quotes", "", fmt.Sprintf("Не удалось открыть %s: %v", quotesSubfolderName, fErr))
		return 0, 0, errs
	}
	if !dirExists {
		// No remote .myreader_quotes folder yet and nothing pending locally.
		return 0, 0, nil
	}

	type downloadedPacket struct {
		file transport.RemoteFile
		pkt  models.QuoteSyncPacket
	}
	var foreignPackets []downloadedPacket

	for _, ch := range children {
		if ch.IsDir {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(ch.Name)), ".json") {
			continue
		}

		if ctx.Err() != nil {
			break
		}
		dlCtx, dlCancel := withOpTimeout(ctx, apiOpTimeout)
		raw, _, dlErr := transport.ReadAll(dlCtx, e.cfg.Transport, ch.Path, maxQuotePacketBytes)
		dlCancel()
		if dlErr != nil {
			errs = append(errs, fmt.Sprintf("скачивание пакета %s: %v", ch.Name, dlErr))
			continue
		}
		trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		var pkt models.QuoteSyncPacket
		if uErr := json.Unmarshal(trimmed, &pkt); uErr != nil {
			errs = append(errs, fmt.Sprintf("разбор пакета %s: %v", ch.Name, uErr))
			continue
		}
		if strings.TrimSpace(pkt.EntityUUID) == "" || strings.TrimSpace(pkt.EntityType) == "" {
			continue
		}
		// Keep own unconsumed packets in .myreader_quotes/ for the peer device.
		if strings.EqualFold(strings.TrimSpace(pkt.DeviceID), localDeviceID) {
			continue
		}
		foreignPackets = append(foreignPackets, downloadedPacket{
			file: ch,
			pkt:  pkt,
		})
	}

	sort.SliceStable(foreignPackets, func(i, j int) bool {
		if foreignPackets[i].pkt.TimestampMs != foreignPackets[j].pkt.TimestampMs {
			return foreignPackets[i].pkt.TimestampMs < foreignPackets[j].pkt.TimestampMs
		}
		return foreignPackets[i].file.Name < foreignPackets[j].file.Name
	})

	processedEnsured := false
	for _, dp := range foreignPackets {
		if ctx.Err() != nil {
			break
		}
		applied, aErr := e.cfg.Repo.ApplyIncomingQuoteSyncPacket(dp.pkt)
		if aErr != nil {
			errs = append(errs, fmt.Sprintf("применение %s: %v", dp.file.Name, aErr))
			e.logEvent("warn", "quotes", "", fmt.Sprintf("Ошибка применения пакета %s: %v", dp.file.Name, aErr))
			continue
		}
		if applied {
			pulled++
		}

		// Archive consumed packet into Books/.myreader_quotes/processed/ via Transport.Move.
		if !processedEnsured {
			ensCtx, ensCancel := withOpTimeout(ctx, apiOpTimeout)
			_ = e.cfg.Transport.EnsureDir(ensCtx, e.booksRelPath(quotesSubfolderName, quotesProcessedSubfolderName))
			ensCancel()
			processedEnsured = true
		}
		dstPath := e.booksRelPath(quotesSubfolderName, quotesProcessedSubfolderName, dp.file.Name)
		mvCtx, mvCancel := withOpTimeout(ctx, apiOpTimeout)
		mvErr := e.cfg.Transport.Move(mvCtx, dp.file.Path, dstPath)
		mvCancel()
		if mvErr != nil {
			errs = append(errs, fmt.Sprintf("архивация %s: %v", dp.file.Name, mvErr))
		}
	}

	// Re-read pending queue after pull (stale items superseded by newer remote packets were removed).
	pendingQueue, qErr = e.cfg.Repo.ListQuoteSyncQueue()
	if qErr != nil {
		errs = append(errs, fmt.Sprintf("перечитывание очереди цитат: %v", qErr))
		return pulled, pushed, errs
	}

	for _, item := range pendingQueue {
		if ctx.Err() != nil {
			break
		}
		pkt, bErr := e.cfg.Repo.BuildQuoteSyncPacket(item, localDeviceID)
		if bErr != nil || pkt == nil {
			_ = e.cfg.Repo.DeleteQuoteSyncQueueItem(item.ID)
			continue
		}
		payload, mErr := json.MarshalIndent(pkt, "", "  ")
		if mErr != nil {
			_ = e.cfg.Repo.MarkQuoteSyncFailure(item.ID, mErr.Error())
			errs = append(errs, fmt.Sprintf("сериализация %s: %v", item.EntityUUID, mErr))
			continue
		}

		fileName := quotePacketFilename(pkt.EntityType, pkt.EntityUUID)
		targetPath := e.booksRelPath(quotesSubfolderName, fileName)

		upCtx, upCancel := withOpTimeout(ctx, apiOpTimeout)
		_, upErr := transport.PutBytes(upCtx, e.cfg.Transport, targetPath, payload, transport.PutOptions{})
		upCancel()
		if upErr != nil {
			_ = e.cfg.Repo.MarkQuoteSyncFailure(item.ID, upErr.Error())
			errs = append(errs, fmt.Sprintf("выгрузка %s: %v", fileName, upErr))
			continue
		}
		if err := e.cfg.Repo.MarkQuoteSyncProcessed(item, pkt.TimestampMs, pkt.Action == "delete"); err != nil {
			errs = append(errs, fmt.Sprintf("фиксация %s: %v", fileName, err))
			continue
		}
		pushed++
	}

	if pulled > 0 || pushed > 0 {
		e.logEvent("info", "quotes", "", fmt.Sprintf("Цитаты и закладки: ↙%d получено, ↗%d отправлено", pulled, pushed))
	}
	return pulled, pushed, errs
}

func (e *Engine) listOrCreateDir(ctx context.Context, relDir string, createIfMissing bool) ([]transport.RemoteFile, bool, error) {
	items, err := e.cfg.Transport.List(ctx, relDir)
	if err == nil {
		return items, true, nil
	}
	if !errors.Is(err, transport.ErrNotFound) {
		return nil, false, err
	}
	if !createIfMissing {
		return nil, false, nil
	}
	if ensErr := e.cfg.Transport.EnsureDir(ctx, relDir); ensErr != nil {
		return nil, false, ensErr
	}
	return nil, true, nil
}

func quotePacketFilename(entityType, entityUUID string) string {
	cleanUUID := sanitizeFilename(strings.TrimSpace(entityUUID))
	if strings.EqualFold(strings.TrimSpace(entityType), "tag") {
		return fmt.Sprintf("tag_%s.json", cleanUUID)
	}
	return fmt.Sprintf("quote_%s.json", cleanUUID)
}
