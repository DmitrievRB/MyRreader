package gdrive

import (
	"MyRreader/internal/models"
	"MyRreader/internal/sync/matchutil"
)

const (
	MatchByDriveID          = matchutil.MatchByDriveID
	MatchByMD5              = matchutil.MatchByMD5
	MatchByFilename         = matchutil.MatchByFilename
	MatchByFilenameConflict = matchutil.MatchByFilenameConflict
	MatchLocalOnly          = matchutil.MatchLocalOnly
	MatchRemoteOnly         = matchutil.MatchRemoteOnly
)

// BookMatch represents a deterministic reconciliation link between a local SQLite book
// and a remote Google Drive file.
type BookMatch struct {
	LocalBookID      int64      `json:"localBookId"`
	LocalTitle       string     `json:"localTitle"`
	LocalAuthor      string     `json:"localAuthor"`
	LocalFilename    string     `json:"localFilename"`
	LocalMD5         string     `json:"localMd5"`
	LocalDriveFileID string     `json:"localDriveFileId"`
	RemoteFile       *DriveFile `json:"remoteFile,omitempty"`
	MatchedBy        string     `json:"matchedBy"`
	NeedsLink        bool       `json:"needsLink"`
	ContentChanged   bool       `json:"contentChanged"`
}

// IsSupportedBookFile reports whether name has a supported e-book extension (.fb2.zip, .fb2, .epub).
func IsSupportedBookFile(name string) bool {
	return matchutil.IsSupportedBookFile(name)
}

// IsMoonPoFile reports whether name is a reading position file (.po).
func IsMoonPoFile(name string) bool {
	return matchutil.IsMoonPoFile(name)
}

// ReconcileBooks performs strict 3-pass 1-to-1 matching between local library books
// and remote Drive files in priority order: drive_file_id -> file_md5 -> filename.
func ReconcileBooks(localBooks []models.Book, remoteFiles []DriveFile) []BookMatch {
	entries := make([]matchutil.RemoteEntry, len(remoteFiles))
	for i, rf := range remoteFiles {
		entries[i] = matchutil.RemoteEntry{
			ID:          rf.ID,
			Name:        rf.Name,
			MD5Checksum: rf.MD5Checksum,
			IsFolder:    rf.IsFolder,
			Trashed:     rf.Trashed,
		}
	}

	raw := matchutil.ReconcileEntries(localBooks, entries)
	out := make([]BookMatch, len(raw))
	for i, m := range raw {
		var rfPtr *DriveFile
		if m.RemoteIndex >= 0 && m.RemoteIndex < len(remoteFiles) {
			rfCopy := remoteFiles[m.RemoteIndex]
			rfPtr = &rfCopy
		}
		out[i] = BookMatch{
			LocalBookID:      m.LocalBookID,
			LocalTitle:       m.LocalTitle,
			LocalAuthor:      m.LocalAuthor,
			LocalFilename:    m.LocalFilename,
			LocalMD5:         m.LocalMD5,
			LocalDriveFileID: m.LocalDriveFileID,
			RemoteFile:       rfPtr,
			MatchedBy:        m.MatchedBy,
			NeedsLink:        m.NeedsLink,
			ContentChanged:   m.ContentChanged,
		}
	}
	return out
}

// MatchSingleRemote finds the best local book match for a single remote DriveFile.
func MatchSingleRemote(remote DriveFile, localBooks []models.Book) *BookMatch {
	matches := ReconcileBooks(localBooks, []DriveFile{remote})
	for i := range matches {
		if matches[i].RemoteFile != nil && matches[i].RemoteFile.ID == remote.ID {
			m := matches[i]
			return &m
		}
	}
	return nil
}
