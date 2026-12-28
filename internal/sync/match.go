package sync

import (
	"MyRreader/internal/models"
	"MyRreader/internal/sync/matchutil"
	"MyRreader/internal/sync/transport"
)

const (
	MatchByDriveID          = matchutil.MatchByDriveID
	MatchByMD5              = matchutil.MatchByMD5
	MatchByFilename         = matchutil.MatchByFilename
	MatchByFilenameConflict = matchutil.MatchByFilenameConflict
	MatchLocalOnly          = matchutil.MatchLocalOnly
	MatchRemoteOnly         = matchutil.MatchRemoteOnly
)

// TransportBookMatch represents a deterministic 1-to-1 link between a local SQLite book
// and a remote transport.RemoteFile.
type TransportBookMatch struct {
	LocalBookID      int64
	LocalTitle       string
	LocalAuthor      string
	LocalFilename    string
	LocalMD5         string
	LocalDriveFileID string
	RemoteFile       *transport.RemoteFile
	RemoteProviderID string
	MatchedBy        string
	NeedsLink        bool
	ContentChanged   bool
}

// IsSupportedBookFile reports whether name has a supported e-book extension (.fb2.zip, .fb2, .epub).
func IsSupportedBookFile(name string) bool {
	return matchutil.IsSupportedBookFile(name)
}

// IsMoonPoFile reports whether name is a reading position file (.po).
func IsMoonPoFile(name string) bool {
	return matchutil.IsMoonPoFile(name)
}

// ReconcileTransportBooks performs strict 3-pass 1-to-1 matching between local library books
// and remote Transport files: remote ID (when known, e.g. gdrive_legacy) -> file_md5 -> filename.
func ReconcileTransportBooks(localBooks []models.Book, remoteFiles []transport.RemoteFile, providerIDByPath map[string]string) []TransportBookMatch {
	entries := make([]matchutil.RemoteEntry, len(remoteFiles))
	for i, rf := range remoteFiles {
		id := ""
		if providerIDByPath != nil {
			id = providerIDByPath[transport.PathKey(rf.Path)]
		}
		if id == "" {
			id = rf.Path
		}
		entries[i] = matchutil.RemoteEntry{
			ID:          id,
			Path:        rf.Path,
			Name:        rf.Name,
			MD5Checksum: rf.MD5,
			IsFolder:    rf.IsDir,
		}
	}

	raw := matchutil.ReconcileEntries(localBooks, entries)
	out := make([]TransportBookMatch, len(raw))
	for i, m := range raw {
		var rfPtr *transport.RemoteFile
		pid := ""
		if m.RemoteIndex >= 0 && m.RemoteIndex < len(remoteFiles) {
			rfCopy := remoteFiles[m.RemoteIndex]
			rfPtr = &rfCopy
			pid = entries[m.RemoteIndex].ID
		}
		out[i] = TransportBookMatch{
			LocalBookID:      m.LocalBookID,
			LocalTitle:       m.LocalTitle,
			LocalAuthor:      m.LocalAuthor,
			LocalFilename:    m.LocalFilename,
			LocalMD5:         m.LocalMD5,
			LocalDriveFileID: m.LocalDriveFileID,
			RemoteFile:       rfPtr,
			RemoteProviderID: pid,
			MatchedBy:        m.MatchedBy,
			NeedsLink:        m.NeedsLink,
			ContentChanged:   m.ContentChanged,
		}
	}
	return out
}
