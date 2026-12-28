package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const driveFileFields = "id,name,mimeType,size,md5Checksum,modifiedTime,parents,trashed"

type driveFileWire struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	MimeType     string   `json:"mimeType"`
	Size         string   `json:"size"`
	MD5Checksum  string   `json:"md5Checksum"`
	ModifiedTime string   `json:"modifiedTime"`
	Parents      []string `json:"parents"`
	Trashed      bool     `json:"trashed"`
}

func (w driveFileWire) toDriveFile() DriveFile {
	var sizeVal int64
	if w.Size != "" {
		if parsed, err := strconv.ParseInt(w.Size, 10, 64); err == nil {
			sizeVal = parsed
		}
	}
	var modMs int64
	if w.ModifiedTime != "" {
		if t, err := time.Parse(time.RFC3339Nano, w.ModifiedTime); err == nil {
			modMs = t.UnixMilli()
		} else if t, err := time.Parse(time.RFC3339, w.ModifiedTime); err == nil {
			modMs = t.UnixMilli()
		}
	}
	return DriveFile{
		ID:           w.ID,
		Name:         w.Name,
		MimeType:     w.MimeType,
		Size:         sizeVal,
		MD5Checksum:  strings.ToLower(strings.TrimSpace(w.MD5Checksum)),
		ModifiedTime: w.ModifiedTime,
		ModifiedMs:   modMs,
		Parents:      w.Parents,
		Trashed:      w.Trashed,
		IsFolder:     w.MimeType == FolderMimeType,
	}
}

// RefreshAccountInfo fetches the authenticated Google user's name and email from Drive About
// and saves them in data/gdrive_config.json.
func (m *Manager) RefreshAccountInfo(ctx context.Context) (name, email string, err error) {
	endpoint := strings.TrimRight(m.opts.APIBaseURL, "/") + "/about?fields=user(displayName,emailAddress)"
	var payload struct {
		User struct {
			DisplayName  string `json:"displayName"`
			EmailAddress string `json:"emailAddress"`
		} `json:"user"`
	}
	if err := m.doAuthorizedJSON(ctx, http.MethodGet, endpoint, nil, &payload); err != nil {
		return "", "", err
	}

	m.stateMu.Lock()
	m.cfg.AccountName = strings.TrimSpace(payload.User.DisplayName)
	m.cfg.AccountEmail = strings.TrimSpace(payload.User.EmailAddress)
	m.cfg.NeedsReconnect = false
	m.cfg.LastError = ""
	_ = m.saveConfigLocked()
	name = m.cfg.AccountName
	email = m.cfg.AccountEmail
	m.stateMu.Unlock()
	return name, email, nil
}

// GetStorageQuota fetches Drive storage usage and total quota from /about.
func (m *Manager) GetStorageQuota(ctx context.Context) (used, total int64, known bool, err error) {
	endpoint := strings.TrimRight(m.opts.APIBaseURL, "/") + "/about?fields=storageQuota(limit,usage)"
	var payload struct {
		StorageQuota struct {
			Limit string `json:"limit"`
			Usage string `json:"usage"`
		} `json:"storageQuota"`
	}
	if err := m.doAuthorizedJSON(ctx, http.MethodGet, endpoint, nil, &payload); err != nil {
		return 0, 0, false, err
	}
	if payload.StorageQuota.Limit == "" && payload.StorageQuota.Usage == "" {
		return 0, 0, false, nil
	}
	if payload.StorageQuota.Usage != "" {
		if v, pErr := strconv.ParseInt(payload.StorageQuota.Usage, 10, 64); pErr == nil && v >= 0 {
			used = v
		}
	}
	if payload.StorageQuota.Limit != "" {
		if v, pErr := strconv.ParseInt(payload.StorageQuota.Limit, 10, 64); pErr == nil && v >= 0 {
			total = v
		}
	}
	return used, total, true, nil
}

// OpenFile opens a streaming reader for a Google Drive file's media content.
// Callers are responsible for closing the returned ReadCloser.
func (m *Manager) OpenFile(ctx context.Context, fileID string) (io.ReadCloser, error) {
	if strings.TrimSpace(fileID) == "" {
		return nil, errors.New("пустой fileID")
	}
	endpoint := fmt.Sprintf(
		"%s/files/%s?alt=media&supportsAllDrives=true",
		strings.TrimRight(m.opts.APIBaseURL, "/"),
		url.PathEscape(fileID),
	)
	resp, err := m.doAuthorizedRaw(ctx, http.MethodGet, endpoint, nil, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, parseDriveAPIError(resp)
	}
	return resp.Body, nil
}

// GetFile fetches metadata for a single Google Drive file or folder.
func (m *Manager) GetFile(ctx context.Context, fileID string) (*DriveFile, error) {
	if strings.TrimSpace(fileID) == "" {
		return nil, errors.New("пустой fileID")
	}
	endpoint := fmt.Sprintf(
		"%s/files/%s?fields=%s&supportsAllDrives=true",
		strings.TrimRight(m.opts.APIBaseURL, "/"),
		url.PathEscape(fileID),
		url.QueryEscape(driveFileFields),
	)
	var wire driveFileWire
	if err := m.doAuthorizedJSON(ctx, http.MethodGet, endpoint, nil, &wire); err != nil {
		return nil, err
	}
	f := wire.toDriveFile()
	return &f, nil
}

// ListFiles queries Google Drive files matching q across paginated pages.
func (m *Manager) ListFiles(ctx context.Context, query string, pageSize int) ([]DriveFile, error) {
	if pageSize <= 0 || pageSize > 1000 {
		pageSize = 200
	}
	base := strings.TrimRight(m.opts.APIBaseURL, "/") + "/files"
	var result []DriveFile
	pageToken := ""

	for page := 0; page < 100; page++ {
		params := url.Values{
			"fields":                    {"nextPageToken,files(" + driveFileFields + ")"},
			"pageSize":                  {strconv.Itoa(pageSize)},
			"orderBy":                   {"folder,name_natural"},
			"supportsAllDrives":         {"true"},
			"includeItemsFromAllDrives": {"true"},
		}
		if query != "" {
			params.Set("q", query)
		}
		if pageToken != "" {
			params.Set("pageToken", pageToken)
		}

		var payload struct {
			NextPageToken string          `json:"nextPageToken"`
			Files         []driveFileWire `json:"files"`
		}
		if err := m.doAuthorizedJSON(ctx, http.MethodGet, base+"?"+params.Encode(), nil, &payload); err != nil {
			return nil, err
		}
		for _, w := range payload.Files {
			result = append(result, w.toDriveFile())
		}
		if payload.NextPageToken == "" {
			break
		}
		pageToken = payload.NextPageToken
	}
	return result, nil
}

// ListChildren returns direct children inside folderID (defaults to "root").
func (m *Manager) ListChildren(ctx context.Context, folderID string, onlyFolders bool) ([]DriveFile, error) {
	if strings.TrimSpace(folderID) == "" {
		folderID = "root"
	}
	q := fmt.Sprintf("'%s' in parents and trashed = false", escapeDriveQueryValue(folderID))
	if onlyFolders {
		q += fmt.Sprintf(" and mimeType = '%s'", FolderMimeType)
	}
	return m.ListFiles(ctx, q, 1000)
}

// BrowseFolder returns folder metadata, breadcrumbs up to "Мой Диск", subfolders, and files.
func (m *Manager) BrowseFolder(ctx context.Context, folderID string) (*FolderListing, error) {
	if strings.TrimSpace(folderID) == "" {
		folderID = "root"
	}

	var current *DriveFile
	if folderID == "root" {
		if meta, err := m.GetFile(ctx, "root"); err == nil && meta != nil {
			current = meta
		} else {
			current = &DriveFile{ID: "root", Name: "Мой Диск", MimeType: FolderMimeType, IsFolder: true}
		}
	} else {
		meta, err := m.GetFile(ctx, folderID)
		if err != nil {
			return nil, err
		}
		current = meta
	}

	children, err := m.ListChildren(ctx, folderID, false)
	if err != nil {
		return nil, err
	}

	folders := make([]DriveFile, 0)
	files := make([]DriveFile, 0)
	for _, ch := range children {
		if ch.IsFolder {
			folders = append(folders, ch)
		} else {
			files = append(files, ch)
		}
	}

	sortDriveFiles(folders)
	sortDriveFiles(files)

	cache := map[string]*DriveFile{current.ID: current}
	breadcrumbs := m.buildBreadcrumbs(ctx, current, cache)

	return &FolderListing{
		Current:     *current,
		Breadcrumbs: breadcrumbs,
		Folders:     folders,
		Files:       files,
	}, nil
}

// DiscoverFolders searches Google Drive for Books folders containing supported book files.
func (m *Manager) DiscoverFolders(ctx context.Context) (*DiscoveryResult, error) {
	folderMetaCache := make(map[string]*DriveFile)

	type candidateAcc struct {
		id      string
		name    string
		score   int
		reasons []string
	}
	booksMap := make(map[string]*candidateAcc)

	addCandidate := func(target map[string]*candidateAcc, id, name string, score int, reason string) {
		if id == "" {
			return
		}
		if existing, ok := target[id]; ok {
			existing.score += score
			if reason != "" && !containsString(existing.reasons, reason) {
				existing.reasons = append(existing.reasons, reason)
			}
			if existing.name == "" && name != "" {
				existing.name = name
			}
			return
		}
		reasons := []string{}
		if reason != "" {
			reasons = append(reasons, reason)
		}
		target[id] = &candidateAcc{id: id, name: name, score: score, reasons: reasons}
	}

	resolveFolderMeta := func(id string) *DriveFile {
		if id == "" {
			return nil
		}
		if f, ok := folderMetaCache[id]; ok {
			return f
		}
		f, err := m.GetFile(ctx, id)
		if err != nil || f == nil {
			return nil
		}
		folderMetaCache[id] = f
		if f.ID != "" {
			folderMetaCache[f.ID] = f
		}
		return f
	}

	// 1. Named Books folders
	booksFolderQuery := fmt.Sprintf(
		"trashed = false and mimeType = '%s' and (name = 'Books' or name = 'Книги' or name = 'eBooks' or name = 'My Books' or name = 'Библиотека')",
		FolderMimeType,
	)
	if bookFolders, err := m.ListFiles(ctx, booksFolderQuery, 50); err == nil {
		for i := range bookFolders {
			f := bookFolders[i]
			folderMetaCache[f.ID] = &f
			addCandidate(booksMap, f.ID, f.Name, 70, "Папка "+f.Name)
		}
	}

	// 2. Actual book files (.fb2, .fb2.zip, .epub)
	bookFilesQuery := "trashed = false and (name contains '.fb2' or name contains '.epub')"
	if bookFiles, err := m.ListFiles(ctx, bookFilesQuery, 60); err == nil {
		bookCounts := make(map[string]int)
		for _, bf := range bookFiles {
			if bf.IsFolder || !IsSupportedBookFile(bf.Name) {
				continue
			}
			for _, pid := range bf.Parents {
				bookCounts[pid]++
			}
		}
		for pid, count := range bookCounts {
			name := pid
			if meta := resolveFolderMeta(pid); meta != nil {
				name = meta.Name
			}
			addCandidate(booksMap, pid, name, 85+minInt(count*5, 50), fmt.Sprintf("Найдены книги (%d)", count))
		}
	}

	finalize := func(src map[string]*candidateAcc) []FolderCandidate {
		out := make([]FolderCandidate, 0, len(src))
		for _, c := range src {
			meta := resolveFolderMeta(c.id)
			path := c.name
			if meta != nil {
				if c.name == "" || c.name == c.id {
					c.name = meta.Name
				}
				crumbs := m.buildBreadcrumbs(ctx, meta, folderMetaCache)
				if len(crumbs) > 0 {
					parts := make([]string, 0, len(crumbs))
					for _, cr := range crumbs {
						parts = append(parts, cr.Name)
					}
					path = strings.Join(parts, " / ")
				}
			}
			out = append(out, FolderCandidate{
				ID:     c.id,
				Name:   c.name,
				Path:   path,
				Reason: strings.Join(c.reasons, "; "),
				Score:  c.score,
			})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Score != out[j].Score {
				return out[i].Score > out[j].Score
			}
			return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path)
		})
		return out
	}

	return &DiscoveryResult{
		BooksCandidates: finalize(booksMap),
	}, nil
}

// CreateFolder creates a subfolder inside parentID (defaults to "root").
func (m *Manager) CreateFolder(ctx context.Context, parentID, name string) (*DriveFile, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("имя папки не может быть пустым")
	}
	if strings.TrimSpace(parentID) == "" {
		parentID = "root"
	}

	reqBody := struct {
		Name     string   `json:"name"`
		MimeType string   `json:"mimeType"`
		Parents  []string `json:"parents"`
	}{
		Name:     cleanName,
		MimeType: FolderMimeType,
		Parents:  []string{parentID},
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	endpoint := fmt.Sprintf(
		"%s/files?fields=%s&supportsAllDrives=true",
		strings.TrimRight(m.opts.APIBaseURL, "/"),
		url.QueryEscape(driveFileFields),
	)
	var wire driveFileWire
	if err := m.doAuthorizedJSON(ctx, http.MethodPost, endpoint, raw, &wire); err != nil {
		return nil, err
	}
	f := wire.toDriveFile()
	return &f, nil
}

// DownloadFile fetches file metadata and downloads the file atomically to destPath.
func (m *Manager) DownloadFile(ctx context.Context, fileID, destPath string) (*DriveFile, error) {
	if strings.TrimSpace(fileID) == "" {
		return nil, errors.New("пустой fileID")
	}
	meta, err := m.GetFile(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if meta.IsFolder {
		return nil, errors.New("нельзя скачать папку как файл")
	}
	if err := m.DownloadFileToPath(ctx, fileID, destPath); err != nil {
		return nil, err
	}
	return meta, nil
}

// DownloadFileToPath downloads a Google Drive file directly (?alt=media) and saves it atomically
// to destPath without an extra metadata round-trip, retrying transient network/429/5xx failures.
func (m *Manager) DownloadFileToPath(ctx context.Context, fileID, destPath string) error {
	if strings.TrimSpace(fileID) == "" {
		return errors.New("пустой fileID")
	}
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}

	endpoint := fmt.Sprintf(
		"%s/files/%s?alt=media&supportsAllDrives=true",
		strings.TrimRight(m.opts.APIBaseURL, "/"),
		url.PathEscape(fileID),
	)

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if err := sleepWithContext(ctx, retryDelay(attempt, 0)); err != nil {
				return err
			}
		}

		err := m.downloadOnceToPath(ctx, endpoint, dir, destPath)
		if err == nil {
			return nil
		}
		lastErr = err
		if !isRetryableError(ctx, err) {
			return err
		}
	}
	return lastErr
}

func (m *Manager) downloadOnceToPath(ctx context.Context, endpoint, dir, destPath string) error {
	resp, err := m.doAuthorizedRaw(ctx, http.MethodGet, endpoint, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return parseDriveAPIError(resp)
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(destPath)+".dl-*")
	if err != nil {
		return fmt.Errorf("create temp download file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		return fmt.Errorf("stream download: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync downloaded file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close downloaded file: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("rename downloaded file: %w", err)
	}
	cleanup = false
	return nil
}

// DownloadBytes downloads a small file (such as a .po position file) into memory up to maxBytes.
func (m *Manager) DownloadBytes(ctx context.Context, fileID string, maxBytes int64) ([]byte, error) {
	if strings.TrimSpace(fileID) == "" {
		return nil, errors.New("пустой fileID")
	}
	if maxBytes <= 0 {
		maxBytes = 2 << 20 // 2 MiB default safety limit
	}
	endpoint := fmt.Sprintf(
		"%s/files/%s?alt=media&supportsAllDrives=true",
		strings.TrimRight(m.opts.APIBaseURL, "/"),
		url.PathEscape(fileID),
	)

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if err := sleepWithContext(ctx, retryDelay(attempt, 0)); err != nil {
				return nil, err
			}
		}

		resp, err := m.doAuthorizedRaw(ctx, http.MethodGet, endpoint, nil, "")
		if err != nil {
			lastErr = err
			if !isRetryableError(ctx, err) {
				return nil, err
			}
			continue
		}

		if resp.StatusCode >= 400 {
			apiErr := parseDriveAPIError(resp)
			_ = resp.Body.Close()
			lastErr = apiErr
			if !isRetryableError(ctx, apiErr) {
				return nil, apiErr
			}
			continue
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if !isRetryableError(ctx, readErr) {
				return nil, readErr
			}
			continue
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("файл превышает лимит %d байт", maxBytes)
		}
		return data, nil
	}
	return nil, lastErr
}

// UploadNewFile uploads a new file into parentID (defaults to "root") using Drive resumable upload.
func (m *Manager) UploadNewFile(ctx context.Context, parentID, name, mimeType string, r io.Reader, size int64) (*DriveFile, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("имя файла не может быть пустым")
	}
	if strings.TrimSpace(parentID) == "" {
		parentID = "root"
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	meta := map[string]any{
		"name":    cleanName,
		"parents": []string{parentID},
	}
	endpoint := fmt.Sprintf(
		"%s/files?uploadType=resumable&fields=%s&supportsAllDrives=true",
		strings.TrimRight(m.opts.UploadBaseURL, "/"),
		url.QueryEscape(driveFileFields),
	)
	return m.uploadResumable(ctx, http.MethodPost, endpoint, meta, mimeType, r, size)
}

// UpdateFileContent replaces an existing Drive file's content (files.update) without creating duplicates.
func (m *Manager) UpdateFileContent(ctx context.Context, fileID, newName, mimeType string, r io.Reader, size int64) (*DriveFile, error) {
	if strings.TrimSpace(fileID) == "" {
		return nil, errors.New("пустой fileID")
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	meta := map[string]any{}
	if strings.TrimSpace(newName) != "" {
		meta["name"] = strings.TrimSpace(newName)
	}
	endpoint := fmt.Sprintf(
		"%s/files/%s?uploadType=resumable&fields=%s&supportsAllDrives=true",
		strings.TrimRight(m.opts.UploadBaseURL, "/"),
		url.PathEscape(fileID),
		url.QueryEscape(driveFileFields),
	)
	return m.uploadResumable(ctx, http.MethodPatch, endpoint, meta, mimeType, r, size)
}

// DeleteFile deletes a file on Google Drive by ID (404 is treated as already deleted).
func (m *Manager) DeleteFile(ctx context.Context, fileID string) error {
	id := strings.TrimSpace(fileID)
	if id == "" {
		return nil
	}
	endpoint := fmt.Sprintf(
		"%s/files/%s?supportsAllDrives=true",
		strings.TrimRight(m.opts.APIBaseURL, "/"),
		url.PathEscape(id),
	)
	resp, err := m.doAuthorizedRaw(ctx, http.MethodDelete, endpoint, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK {
		return nil
	}
	return parseDriveAPIError(resp)
}

// MoveFile moves an existing Drive file from removeParentID to addParentID (and optionally renames it).
func (m *Manager) MoveFile(ctx context.Context, fileID, addParentID, removeParentID, newName string) (*DriveFile, error) {
	id := strings.TrimSpace(fileID)
	if id == "" {
		return nil, errors.New("пустой fileID")
	}
	q := url.Values{}
	if add := strings.TrimSpace(addParentID); add != "" {
		q.Set("addParents", add)
	}
	if rem := strings.TrimSpace(removeParentID); rem != "" {
		q.Set("removeParents", rem)
	}
	q.Set("fields", driveFileFields)
	q.Set("supportsAllDrives", "true")

	meta := map[string]any{}
	if cleanName := strings.TrimSpace(newName); cleanName != "" {
		meta["name"] = cleanName
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}

	endpoint := fmt.Sprintf(
		"%s/files/%s?%s",
		strings.TrimRight(m.opts.APIBaseURL, "/"),
		url.PathEscape(id),
		q.Encode(),
	)
	var wire driveFileWire
	if err := m.doAuthorizedJSON(ctx, http.MethodPatch, endpoint, raw, &wire); err != nil {
		return nil, err
	}
	f := wire.toDriveFile()
	return &f, nil
}

// UploadLocalFile uploads a local file from disk into parentID (creating a new Drive file).
func (m *Manager) UploadLocalFile(ctx context.Context, parentID, remoteName, localPath, mimeType string) (*DriveFile, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(remoteName) == "" {
		remoteName = filepath.Base(localPath)
	}
	return m.UploadNewFile(ctx, parentID, remoteName, mimeType, f, info.Size())
}

func (m *Manager) uploadResumable(ctx context.Context, method, initURL string, metadata map[string]any, mimeType string, r io.Reader, size int64) (*DriveFile, error) {
	metaBytes, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}

	extraHeaders := map[string]string{
		"X-Upload-Content-Type": mimeType,
	}
	if size >= 0 {
		extraHeaders["X-Upload-Content-Length"] = strconv.FormatInt(size, 10)
	}

	initResp, err := m.doAuthorizedRawWithHeaders(ctx, method, initURL, metaBytes, "application/json; charset=UTF-8", extraHeaders)
	if err != nil {
		return nil, err
	}
	defer initResp.Body.Close()

	if initResp.StatusCode >= 400 {
		return nil, parseDriveAPIError(initResp)
	}

	loc := initResp.Header.Get("Location")
	if loc == "" {
		return nil, errors.New("Google Drive API не вернул заголовок Location для загрузки")
	}

	baseParsed, err := url.Parse(initURL)
	if err != nil {
		return nil, err
	}
	locParsed, err := url.Parse(loc)
	if err != nil {
		return nil, err
	}
	uploadURL := baseParsed.ResolveReference(locParsed).String()

	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, r)
	if err != nil {
		return nil, err
	}
	putReq.Header.Set("Content-Type", mimeType)
	if size >= 0 {
		putReq.ContentLength = size
	}
	if tok, tokErr := m.EnsureValidToken(ctx); tokErr == nil && tok != "" {
		putReq.Header.Set("Authorization", "Bearer "+tok)
	}

	putResp, err := m.opts.HTTPClient.Do(putReq)
	if err != nil {
		return nil, fmt.Errorf("загрузка файла на Google Drive: %w", err)
	}
	defer putResp.Body.Close()

	if putResp.StatusCode >= 400 {
		return nil, parseDriveAPIError(putResp)
	}

	var wire driveFileWire
	if err := json.NewDecoder(io.LimitReader(putResp.Body, 1<<20)).Decode(&wire); err != nil {
		return nil, fmt.Errorf("разбор ответа загрузки Drive: %w", err)
	}
	df := wire.toDriveFile()
	return &df, nil
}

func (m *Manager) doAuthorizedJSON(ctx context.Context, method, endpoint string, body []byte, out any) error {
	resp, err := m.doAuthorizedRaw(ctx, method, endpoint, body, "application/json; charset=UTF-8")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return parseDriveAPIError(resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return fmt.Errorf("разбор JSON ответа Google Drive: %w", err)
	}
	return nil
}

func (m *Manager) doAuthorizedRaw(ctx context.Context, method, endpoint string, body []byte, contentType string) (*http.Response, error) {
	return m.doAuthorizedRawWithHeaders(ctx, method, endpoint, body, contentType, nil)
}

func (m *Manager) doAuthorizedRawWithHeaders(ctx context.Context, method, endpoint string, body []byte, contentType string, extraHeaders map[string]string) (*http.Response, error) {
	tok, err := m.EnsureValidToken(ctx)
	if err != nil {
		return nil, err
	}

	makeReq := func(bearer string) (*http.Request, error) {
		var bodyReader io.Reader
		if body != nil {
			bodyReader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		if body != nil && contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		return req, nil
	}

	req, err := makeReq(tok)
	if err != nil {
		return nil, err
	}

	var resp *http.Response
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			req, err = makeReq(tok)
			if err != nil {
				return nil, err
			}
		}
		resp, err = m.opts.HTTPClient.Do(req)
		if err != nil {
			if attempt < 2 && isRetryableError(ctx, err) {
				if sErr := sleepWithContext(ctx, retryDelay(attempt+1, 0)); sErr != nil {
					return nil, sErr
				}
				continue
			}
			return nil, err
		}

		if resp.StatusCode == http.StatusUnauthorized {
			_ = resp.Body.Close()
			refreshed, refErr := m.ForceRefreshToken(ctx, tok)
			if refErr != nil {
				return nil, refErr
			}
			tok = refreshed
			retryReq, reqErr := makeReq(refreshed)
			if reqErr != nil {
				return nil, reqErr
			}
			resp, err = m.opts.HTTPClient.Do(retryReq)
			if err != nil {
				return nil, err
			}
		}

		if attempt < 2 && isRetryableStatus(resp.StatusCode) {
			wait := retryDelay(attempt+1, parseRetryAfter(resp.Header.Get("Retry-After")))
			_ = resp.Body.Close()
			if sErr := sleepWithContext(ctx, wait); sErr != nil {
				return nil, sErr
			}
			continue
		}
		return resp, nil
	}
	return resp, err
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusInternalServerError ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func isRetryableError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return isRetryableStatus(apiErr.StatusCode)
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "tls handshake timeout") ||
		strings.Contains(msg, "unexpected eof")
}

func parseRetryAfter(raw string) time.Duration {
	if raw == "" {
		return 0
	}
	secs, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || secs <= 0 {
		return 0
	}
	if secs > 5 {
		secs = 5
	}
	return time.Duration(secs) * time.Second
}

func retryDelay(attempt int, hint time.Duration) time.Duration {
	if hint > 0 {
		return hint
	}
	base := 300 * time.Millisecond
	for i := 1; i < attempt; i++ {
		base *= 3
	}
	jitter := time.Duration(rand.IntN(150)) * time.Millisecond
	return base + jitter
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (m *Manager) buildBreadcrumbs(ctx context.Context, current *DriveFile, cache map[string]*DriveFile) []DriveBreadcrumb {
	if current == nil {
		return []DriveBreadcrumb{{ID: "root", Name: "Мой Диск"}}
	}
	chain := []DriveBreadcrumb{}
	visited := map[string]bool{}
	node := current

	for depth := 0; depth < 12 && node != nil; depth++ {
		if visited[node.ID] {
			break
		}
		visited[node.ID] = true

		label := node.Name
		if node.ID == "root" || (len(node.Parents) == 0 && strings.EqualFold(node.Name, "My Drive")) {
			label = "Мой Диск"
		}
		chain = append(chain, DriveBreadcrumb{ID: node.ID, Name: label})

		if len(node.Parents) == 0 {
			break
		}
		parentID := node.Parents[0]
		if cached, ok := cache[parentID]; ok {
			node = cached
			continue
		}
		parentMeta, err := m.GetFile(ctx, parentID)
		if err != nil || parentMeta == nil {
			break
		}
		cache[parentID] = parentMeta
		node = parentMeta
	}

	// Reverse so root is first
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

func parseDriveAPIError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	retryAfter := parseRetryAfterDuration(resp.Header.Get("Retry-After"))
	var envelope struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Errors  []struct {
				Reason  string `json:"reason"`
				Message string `json:"message"`
			} `json:"errors"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && envelope.Error.Message != "" {
		reason := ""
		if len(envelope.Error.Errors) > 0 {
			reason = envelope.Error.Errors[0].Reason
		}
		return &APIError{
			StatusCode: resp.StatusCode,
			Code:       reason,
			Message:    envelope.Error.Message,
			RetryAfter: retryAfter,
		}
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		msg = resp.Status
	}
	return &APIError{
		StatusCode: resp.StatusCode,
		Message:    msg,
		RetryAfter: retryAfter,
	}
}

func parseRetryAfterDuration(raw string) time.Duration {
	if raw == "" {
		return 0
	}
	secs, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || secs <= 0 {
		return 0
	}
	return time.Duration(secs) * time.Second
}

func escapeDriveQueryValue(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

func sortDriveFiles(files []DriveFile) {
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
