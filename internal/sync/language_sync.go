package sync

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"MyRreader/internal/fsutil"
	"MyRreader/internal/langlayer"
	"MyRreader/internal/models"
	"MyRreader/internal/sync/transport"
)

const (
	layersSubfolderName         = ".myreader_layers"
	vocabSubfolderName          = ".myreader_vocab"
	vocabProcessedSubfolderName = "processed"
	maxLayerFileBytes     int64 = 16 * 1024 * 1024
	maxVocabPacketBytes   int64 = 4 * 1024 * 1024
	vocabBatchChunkSize         = 200
)

// LanguageSyncResult summarizes a single pass over Books/.myreader_layers/ and Books/.myreader_vocab/.
type LanguageSyncResult struct {
	LayersPulled int
	LayersPushed int
	VocabPulled  int
	VocabPushed  int
	Errors       []string
}

// SyncLanguage synchronizes sidecar language layers (Books/.myreader_layers/) and
// append-only vocabulary event batches (Books/.myreader_vocab/ + processed/).
func (e *Engine) SyncLanguage(ctx context.Context) LanguageSyncResult {
	if e.cfg.Transport == nil || e.cfg.Repo == nil {
		return LanguageSyncResult{Errors: []string{"движок синхронизации не инициализирован"}}
	}
	if !e.isConnected() {
		return LanguageSyncResult{}
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	res := e.syncLanguageLocked(ctx)
	if res.LayersPulled > 0 || res.LayersPushed > 0 || res.VocabPulled > 0 || res.VocabPushed > 0 {
		e.emitUpdated()
	}
	return res
}

func (e *Engine) syncLanguageLocked(ctx context.Context) LanguageSyncResult {
	var res LanguageSyncResult
	if e.cfg.Repo == nil || e.cfg.Transport == nil {
		return res
	}

	_, _ = e.cfg.Repo.RelinkOrphanBookLayers()

	// 1. Sync sidecar layer files (heavy contour: controlled by SyncBookFiles).
	if e.syncBookFilesEnabled() {
		lPulled, lPushed, lErrs := e.syncLayersLocked(ctx)
		res.LayersPulled = lPulled
		res.LayersPushed = lPushed
		res.Errors = append(res.Errors, lErrs...)
	}

	// 2. Sync append-only vocabulary event batches (fast metadata contour: controlled by SyncMetadata).
	if e.syncMetadataEnabled() && ctx.Err() == nil {
		vPulled, vPushed, vErrs := e.syncVocabLocked(ctx)
		res.VocabPulled = vPulled
		res.VocabPushed = vPushed
		res.Errors = append(res.Errors, vErrs...)
	}

	if res.LayersPulled > 0 || res.LayersPushed > 0 || res.VocabPulled > 0 || res.VocabPushed > 0 {
		e.logEvent("info", "language", "", fmt.Sprintf(
			"Языковой слой: слои ↙%d ↗%d, словарь ↙%d ↗%d",
			res.LayersPulled, res.LayersPushed, res.VocabPulled, res.VocabPushed,
		))
	}
	return res
}

func (e *Engine) syncLayersLocked(ctx context.Context) (pulled int, pushed int, errs []string) {
	readyLayers, err := e.cfg.Repo.ListBookLayersByStatus(models.BookLayerStatusReady)
	if err != nil {
		return 0, 0, []string{fmt.Sprintf("список языковых слоёв: %v", err)}
	}
	if strings.TrimSpace(e.cfg.LayersDir) == "" && len(readyLayers) == 0 {
		return 0, 0, nil
	}

	hasUploadCandidate := false
	for _, l := range readyLayers {
		if resolveLocalLayerPath(e.cfg.LayersDir, l) != "" {
			hasUploadCandidate = true
			break
		}
	}

	layersDir := e.booksRelPath(layersSubfolderName)
	listCtx, listCancel := withOpTimeout(ctx, apiOpTimeout)
	children, dirExists, fErr := e.listOrCreateDir(listCtx, layersDir, hasUploadCandidate)
	listCancel()
	if fErr != nil {
		errs = append(errs, fmt.Sprintf("папка слоёв (%s): %v", layersSubfolderName, fErr))
		e.logEvent("warn", "language", "", fmt.Sprintf("Не удалось открыть %s: %v", layersSubfolderName, fErr))
		return 0, 0, errs
	}
	if !dirExists {
		return 0, 0, nil
	}

	tID := e.cfg.Transport.ID()
	localByHash := make(map[string]models.BookLayer, len(readyLayers))
	for _, l := range readyLayers {
		h := models.NormalizeFileHash(l.FileHash)
		if h != "" {
			localByHash[h] = l
		}
	}

	remoteByName := make(map[string]transport.RemoteFile)
	downloadedHashes := make(map[string]bool)

	// Pull remote .layer.json files that are missing locally (e.g. fresh PC or second desktop).
	for _, ch := range children {
		if ch.IsDir {
			continue
		}
		lowerName := strings.ToLower(strings.TrimSpace(ch.Name))
		if !strings.HasSuffix(lowerName, ".layer.json") {
			continue
		}
		remoteByName[lowerName] = ch

		if strings.TrimSpace(e.cfg.LayersDir) == "" || ctx.Err() != nil {
			continue
		}
		fileHashFromName := strings.TrimSuffix(lowerName, ".layer.json")
		if existing, ok := localByHash[fileHashFromName]; ok {
			p := resolveLocalLayerPath(e.cfg.LayersDir, existing)
			if p != "" {
				if _, statErr := os.Stat(p); statErr == nil {
					continue
				}
			}
		}

		dlCtx, dlCancel := withOpTimeout(ctx, apiOpTimeout)
		raw, info, dlErr := transport.ReadAll(dlCtx, e.cfg.Transport, ch.Path, maxLayerFileBytes)
		dlCancel()
		if dlErr != nil {
			errs = append(errs, fmt.Sprintf("скачивание слоя %s: %v", ch.Name, dlErr))
			continue
		}

		lf, parseErr := parseLayerFileBytes(raw, fileHashFromName)
		if parseErr != nil {
			errs = append(errs, fmt.Sprintf("разбор слоя %s: %v", ch.Name, parseErr))
			e.logEvent("warn", "language", "", fmt.Sprintf("Некорректный слой %s: %v", ch.Name, parseErr))
			continue
		}
		normHash := models.NormalizeFileHash(lf.Book.FileHash)
		if existing, ok := localByHash[normHash]; ok {
			p := resolveLocalLayerPath(e.cfg.LayersDir, existing)
			if p != "" {
				if _, statErr := os.Stat(p); statErr == nil {
					continue
				}
			}
		}

		dstPath := langlayer.LayerFilePath(e.cfg.LayersDir, normHash)
		trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		if wErr := fsutil.WriteFileAtomic(dstPath, trimmed, 0o644); wErr != nil {
			errs = append(errs, fmt.Sprintf("сохранение слоя %s: %v", ch.Name, wErr))
			continue
		}

		if info.Path == "" {
			info = ch
		}
		e.remoteState.RecordRemoteFile(tID, info)

		driveRef := e.layerRemoteRef(tID, info.Path)
		saved, upErr := e.cfg.Repo.UpsertBookLayer(models.BookLayer{
			BookID:          0,
			LayerID:         strings.TrimSpace(lf.LayerID),
			SchemaVersion:   lf.SchemaVersion,
			Status:          models.BookLayerStatusReady,
			FileHash:        normHash,
			FileMD5:         models.NormalizeFileHash(lf.Book.FileMD5),
			Filename:        strings.TrimSpace(lf.Book.Filename),
			Format:          strings.ToLower(strings.TrimSpace(lf.Book.Format)),
			LocalPath:       dstPath,
			DriveFileID:     driveRef,
			GeneratorEngine: strings.TrimSpace(lf.Generator.Engine),
			GeneratorModel:  strings.TrimSpace(lf.Generator.Model),
			EntriesCount:    len(lf.Entries),
			ErrorMessage:    "",
			UpdatedAt:       time.Now().UnixMilli(),
		})
		if upErr != nil {
			errs = append(errs, fmt.Sprintf("регистрация слоя %s: %v", ch.Name, upErr))
			continue
		}
		if saved != nil {
			localByHash[normHash] = *saved
		}
		downloadedHashes[normHash] = true
		pulled++
	}

	if pulled > 0 {
		_, _ = e.cfg.Repo.RelinkOrphanBookLayers()
	}

	// Push local ready layers to Books/.myreader_layers/<file_hash>.layer.json.
	sort.SliceStable(readyLayers, func(i, j int) bool {
		return readyLayers[i].FileHash < readyLayers[j].FileHash
	})
	for _, layer := range readyLayers {
		if ctx.Err() != nil {
			break
		}
		normHash := models.NormalizeFileHash(layer.FileHash)
		if normHash == "" || downloadedHashes[normHash] {
			continue
		}
		localPath := resolveLocalLayerPath(e.cfg.LayersDir, layer)
		if localPath == "" {
			continue
		}
		data, rErr := os.ReadFile(localPath)
		if rErr != nil {
			errs = append(errs, fmt.Sprintf("чтение слоя %s: %v", normHash, rErr))
			continue
		}
		fileName := normHash + ".layer.json"
		targetPath := e.booksRelPath(layersSubfolderName, fileName)
		localMD5 := md5HexBytes(data)

		existing, hasExisting := remoteByName[strings.ToLower(fileName)]
		if hasExisting && existing.MD5 != "" && strings.EqualFold(existing.MD5, localMD5) {
			e.remoteState.RecordRemoteFile(tID, existing)
			ref := e.layerRemoteRef(tID, existing.Path)
			if ref != "" && layer.DriveFileID != ref && tID == TransportGDriveLegacy {
				layer.DriveFileID = ref
				layer.LocalPath = localPath
				_, _ = e.cfg.Repo.UpsertBookLayer(layer)
			}
			continue
		}

		upCtx, upCancel := withOpTimeout(ctx, apiOpTimeout)
		upFile, upErr := transport.PutBytes(upCtx, e.cfg.Transport, targetPath, data, transport.PutOptions{})
		upCancel()
		if upErr != nil {
			errs = append(errs, fmt.Sprintf("выгрузка слоя %s: %v", fileName, upErr))
			continue
		}

		remoteByName[strings.ToLower(fileName)] = upFile
		e.remoteState.RecordRemoteFile(tID, upFile)
		if ref := e.layerRemoteRef(tID, upFile.Path); ref != "" {
			layer.DriveFileID = ref
		}
		layer.LocalPath = localPath
		if _, dbErr := e.cfg.Repo.UpsertBookLayer(layer); dbErr != nil {
			errs = append(errs, fmt.Sprintf("обновление слоя %s: %v", fileName, dbErr))
			continue
		}
		pushed++
	}

	return pulled, pushed, errs
}

func (e *Engine) layerRemoteRef(transportID, relPath string) string {
	if transportID == TransportGDriveLegacy {
		if pid, ok := e.remoteState.GetProviderID(transportID, relPath); ok && pid != "" {
			return pid
		}
	}
	return relPath
}

func (e *Engine) syncVocabLocked(ctx context.Context) (pulled int, pushed int, errs []string) {
	localDeviceID := e.effectiveDeviceID()

	pendingQueue, qErr := e.cfg.Repo.ListPendingVocabSyncQueue()
	if qErr != nil {
		errs = append(errs, fmt.Sprintf("очередь словаря: %v", qErr))
	}

	vocabDir := e.booksRelPath(vocabSubfolderName)
	listCtx, listCancel := withOpTimeout(ctx, apiOpTimeout)
	children, dirExists, fErr := e.listOrCreateDir(listCtx, vocabDir, len(pendingQueue) > 0)
	listCancel()
	if fErr != nil {
		errs = append(errs, fmt.Sprintf("папка словаря (%s): %v", vocabSubfolderName, fErr))
		e.logEvent("warn", "language", "", fmt.Sprintf("Не удалось открыть %s: %v", vocabSubfolderName, fErr))
		return 0, 0, errs
	}
	if !dirExists {
		return 0, 0, nil
	}

	type downloadedVocabPacket struct {
		file transport.RemoteFile
		raw  []byte
		pkt  models.VocabSyncPacket
	}
	var foreignPackets []downloadedVocabPacket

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
		raw, _, dlErr := transport.ReadAll(dlCtx, e.cfg.Transport, ch.Path, maxVocabPacketBytes)
		dlCancel()
		if dlErr != nil {
			errs = append(errs, fmt.Sprintf("скачивание пакета словаря %s: %v", ch.Name, dlErr))
			continue
		}
		trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		var pkt models.VocabSyncPacket
		if uErr := json.Unmarshal(trimmed, &pkt); uErr != nil {
			errs = append(errs, fmt.Sprintf("разбор пакета словаря %s: %v", ch.Name, uErr))
			continue
		}
		if pkt.SchemaVersion != models.VocabPacketSchemaVersion || strings.TrimSpace(pkt.PacketUUID) == "" {
			continue
		}
		// Self-echo protection: leave own packets untouched for the peer device.
		if strings.EqualFold(strings.TrimSpace(pkt.DeviceID), localDeviceID) {
			continue
		}
		foreignPackets = append(foreignPackets, downloadedVocabPacket{
			file: ch,
			raw:  trimmed,
			pkt:  pkt,
		})
	}

	sort.SliceStable(foreignPackets, func(i, j int) bool {
		if foreignPackets[i].pkt.CreatedAtMs != foreignPackets[j].pkt.CreatedAtMs {
			return foreignPackets[i].pkt.CreatedAtMs < foreignPackets[j].pkt.CreatedAtMs
		}
		if foreignPackets[i].pkt.PacketUUID != foreignPackets[j].pkt.PacketUUID {
			return foreignPackets[i].pkt.PacketUUID < foreignPackets[j].pkt.PacketUUID
		}
		return foreignPackets[i].file.Name < foreignPackets[j].file.Name
	})

	processedEnsured := false
	for _, dp := range foreignPackets {
		if ctx.Err() != nil {
			break
		}
		applied, aErr := e.cfg.Repo.ApplyIncomingVocabEvents(dp.pkt.Events, dp.pkt.DeviceID)
		if aErr != nil {
			errs = append(errs, fmt.Sprintf("применение пакета словаря %s: %v", dp.file.Name, aErr))
			e.logEvent("warn", "language", "", fmt.Sprintf("Ошибка применения %s: %v", dp.file.Name, aErr))
			continue
		}
		pulled += applied

		if !processedEnsured {
			ensCtx, ensCancel := withOpTimeout(ctx, apiOpTimeout)
			_ = e.cfg.Transport.EnsureDir(ensCtx, e.booksRelPath(vocabSubfolderName, vocabProcessedSubfolderName))
			ensCancel()
			processedEnsured = true
		}
		dstPath := e.booksRelPath(vocabSubfolderName, vocabProcessedSubfolderName, dp.file.Name)
		if archErr := e.archiveVocabPacket(ctx, dp.file.Path, dstPath, dp.raw); archErr != nil {
			errs = append(errs, fmt.Sprintf("архивация пакета словаря %s: %v", dp.file.Name, archErr))
		}
	}

	// Upload pending local events as immutable vocab_<UUID>.json batches.
	pendingQueue, qErr = e.cfg.Repo.ListPendingVocabSyncQueue()
	if qErr != nil {
		errs = append(errs, fmt.Sprintf("перечитывание очереди словаря: %v", qErr))
		return pulled, pushed, errs
	}
	if len(pendingQueue) == 0 {
		return pulled, pushed, errs
	}

	type queuedEvent struct {
		itemID int64
		event  models.VocabSyncEvent
	}
	ready := make([]queuedEvent, 0, len(pendingQueue))
	for _, item := range pendingQueue {
		var ev models.VocabSyncEvent
		if uErr := json.Unmarshal([]byte(item.PayloadJSON), &ev); uErr != nil ||
			strings.TrimSpace(ev.EventUUID) == "" ||
			models.NormalizeVocabLemma(ev.Lemma) == "" ||
			!models.IsValidVocabEventType(strings.TrimSpace(ev.Type)) {
			errs = append(errs, fmt.Sprintf("некорректный элемент очереди словаря %s", item.EventUUID))
			_ = e.cfg.Repo.DeleteVocabSyncQueueItem(item.ID)
			continue
		}
		ev.EventUUID = strings.TrimSpace(ev.EventUUID)
		ev.EntityUUID = strings.TrimSpace(ev.EntityUUID)
		ev.Lemma = models.NormalizeVocabLemma(ev.Lemma)
		ev.BookFileHash = models.NormalizeFileHash(ev.BookFileHash)
		ev.BookFileMD5 = models.NormalizeFileHash(ev.BookFileMD5)
		ev.EntryID = strings.TrimSpace(ev.EntryID)
		ev.Type = strings.TrimSpace(ev.Type)
		ev.DeviceID = "" // packet-level deviceId carries sender identity per TZ 6.2
		ready = append(ready, queuedEvent{itemID: item.ID, event: ev})
	}

	for start := 0; start < len(ready) && ctx.Err() == nil; start += vocabBatchChunkSize {
		end := start + vocabBatchChunkSize
		if end > len(ready) {
			end = len(ready)
		}
		chunk := ready[start:end]
		events := make([]models.VocabSyncEvent, len(chunk))
		for i, qe := range chunk {
			events[i] = qe.event
		}
		sort.SliceStable(events, func(i, j int) bool {
			if events[i].TimestampMs != events[j].TimestampMs {
				return events[i].TimestampMs < events[j].TimestampMs
			}
			return events[i].EventUUID < events[j].EventUUID
		})

		pktUUID, uErr := newLangSyncUUID()
		if uErr != nil {
			errs = append(errs, fmt.Sprintf("генерация UUID пакета словаря: %v", uErr))
			break
		}
		pkt := models.VocabSyncPacket{
			SchemaVersion: models.VocabPacketSchemaVersion,
			PacketUUID:    pktUUID,
			DeviceID:      localDeviceID,
			CreatedAtMs:   time.Now().UnixMilli(),
			Events:        events,
		}
		payload, mErr := json.MarshalIndent(pkt, "", "  ")
		if mErr != nil {
			for _, qe := range chunk {
				_ = e.cfg.Repo.MarkVocabSyncFailure(qe.itemID, mErr.Error())
			}
			errs = append(errs, fmt.Sprintf("сериализация пакета словаря: %v", mErr))
			continue
		}

		fileName := fmt.Sprintf("vocab_%s.json", sanitizeFilename(pktUUID))
		targetPath := e.booksRelPath(vocabSubfolderName, fileName)
		upCtx, upCancel := withOpTimeout(ctx, apiOpTimeout)
		_, upErr := transport.PutBytes(upCtx, e.cfg.Transport, targetPath, payload, transport.PutOptions{})
		upCancel()
		if upErr != nil {
			for _, qe := range chunk {
				_ = e.cfg.Repo.MarkVocabSyncFailure(qe.itemID, upErr.Error())
			}
			errs = append(errs, fmt.Sprintf("выгрузка %s: %v", fileName, upErr))
			continue
		}

		for _, qe := range chunk {
			if delErr := e.cfg.Repo.DeleteVocabSyncQueueItem(qe.itemID); delErr != nil {
				errs = append(errs, fmt.Sprintf("очистка очереди %s: %v", qe.event.EventUUID, delErr))
				continue
			}
			pushed++
		}
	}

	return pulled, pushed, errs
}

func (e *Engine) archiveVocabPacket(ctx context.Context, srcPath, dstPath string, raw []byte) error {
	mvCtx, mvCancel := withOpTimeout(ctx, apiOpTimeout)
	mvErr := e.cfg.Transport.Move(mvCtx, srcPath, dstPath)
	mvCancel()
	if mvErr == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Fallback mirroring Android LanguageSyncEngine.archivePacket for transports where Move fails.
	putCtx, putCancel := withOpTimeout(ctx, apiOpTimeout)
	_, putErr := transport.PutBytes(putCtx, e.cfg.Transport, dstPath, raw, transport.PutOptions{})
	putCancel()
	if putErr != nil {
		return fmt.Errorf("move: %v; fallback copy: %w", mvErr, putErr)
	}
	delCtx, delCancel := withOpTimeout(ctx, apiOpTimeout)
	delErr := e.cfg.Transport.Delete(delCtx, srcPath)
	delCancel()
	if delErr != nil {
		return fmt.Errorf("move: %v; fallback delete: %w", mvErr, delErr)
	}
	return nil
}

func resolveLocalLayerPath(layersDir string, layer models.BookLayer) string {
	if p := strings.TrimSpace(layer.LocalPath); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if strings.TrimSpace(layersDir) != "" && strings.TrimSpace(layer.FileHash) != "" {
		candidate := langlayer.LayerFilePath(layersDir, layer.FileHash)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func parseLayerFileBytes(raw []byte, expectedHashFromName string) (*langlayer.LayerFile, error) {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var lf langlayer.LayerFile
	if err := json.Unmarshal(trimmed, &lf); err != nil {
		return nil, err
	}
	if lf.SchemaVersion != langlayer.SchemaVersion {
		return nil, fmt.Errorf("неподдерживаемая schemaVersion=%d", lf.SchemaVersion)
	}
	normHash := models.NormalizeFileHash(lf.Book.FileHash)
	if normHash == "" {
		return nil, errors.New("пустой book.fileHash")
	}
	if isHexSHA256(expectedHashFromName) && !strings.EqualFold(normHash, expectedHashFromName) {
		return nil, fmt.Errorf("несовпадение fileHash: имя=%s, тело=%s", expectedHashFromName, normHash)
	}
	return &lf, nil
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func md5HexBytes(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

func newLangSyncUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
