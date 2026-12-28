package matchutil

import (
	"path/filepath"
	"strings"

	"MyRreader/internal/models"
)

const (
	MatchByDriveID          = "drive_id"
	MatchByMD5              = "md5"
	MatchByFilename         = "filename"
	MatchByFilenameConflict = "filename_conflict"
	MatchLocalOnly          = "local_only"
	MatchRemoteOnly         = "remote_only"
)

// RemoteEntry is a transport-agnostic remote file descriptor used by 3-pass reconciliation.
type RemoteEntry struct {
	ID          string
	Path        string
	Name        string
	MD5Checksum string
	IsFolder    bool
	Trashed     bool
}

// EntryMatch represents a deterministic 1-to-1 link between a local book and a RemoteEntry.
type EntryMatch struct {
	LocalBookID      int64
	LocalTitle       string
	LocalAuthor      string
	LocalFilename    string
	LocalMD5         string
	LocalDriveFileID string
	RemoteIndex      int // -1 when unmatched locally
	MatchedBy        string
	NeedsLink        bool
	ContentChanged   bool
}

// IsSupportedBookFile reports whether name has a supported e-book extension (.fb2.zip, .fb2, .epub).
func IsSupportedBookFile(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || strings.HasPrefix(lower, ".") {
		return false
	}
	return strings.HasSuffix(lower, ".fb2.zip") ||
		strings.HasSuffix(lower, ".fb2") ||
		strings.HasSuffix(lower, ".epub")
}

// IsMoonPoFile reports whether name is a reading position file (.po).
func IsMoonPoFile(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasSuffix(lower, ".po") && len(lower) > 3
}

// ReconcileEntries performs strict 3-pass 1-to-1 matching between local library books
// and remote files in priority order: remote ID -> file_md5 -> filename.
func ReconcileEntries(localBooks []models.Book, remoteFiles []RemoteEntry) []EntryMatch {
	type indexedRemote struct {
		entry       RemoteEntry
		origIndex   int
	}
	remoteBooks := make([]indexedRemote, 0, len(remoteFiles))
	for i, rf := range remoteFiles {
		if rf.IsFolder || rf.Trashed || !IsSupportedBookFile(rf.Name) {
			continue
		}
		remoteBooks = append(remoteBooks, indexedRemote{entry: rf, origIndex: i})
	}

	localMatched := make([]bool, len(localBooks))
	remoteMatched := make([]bool, len(remoteBooks))
	matches := make([]EntryMatch, 0, len(localBooks)+len(remoteBooks))

	// Index remote files by ID, MD5, and normalized filename for O(1) lookup.
	remoteByID := make(map[string]int, len(remoteBooks))
	remoteByMD5 := make(map[string][]int, len(remoteBooks))
	remoteByName := make(map[string][]int, len(remoteBooks))
	for idx, ir := range remoteBooks {
		rf := ir.entry
		if rf.ID != "" {
			remoteByID[rf.ID] = idx
		}
		if md5 := strings.ToLower(strings.TrimSpace(rf.MD5Checksum)); md5 != "" {
			remoteByMD5[md5] = append(remoteByMD5[md5], idx)
		}
		if norm := normalizeFilename(rf.Name); norm != "" {
			remoteByName[norm] = append(remoteByName[norm], idx)
		}
	}

	// Pass 1: Match by explicit remote ID (e.g. drive_file_id).
	for li, lb := range localBooks {
		if lb.DriveFileID == "" {
			continue
		}
		ri, ok := remoteByID[lb.DriveFileID]
		if !ok || remoteMatched[ri] {
			continue
		}
		ir := remoteBooks[ri]
		rf := ir.entry
		localMatched[li] = true
		remoteMatched[ri] = true
		changed := lb.FileMD5 != "" && rf.MD5Checksum != "" && !strings.EqualFold(lb.FileMD5, rf.MD5Checksum)
		matches = append(matches, newEntryMatch(lb, ir.origIndex, MatchByDriveID, false, changed))
	}

	// Pass 2: Match by MD5 checksum (identical content, even if renamed or unlinked).
	for li, lb := range localBooks {
		if localMatched[li] {
			continue
		}
		localMD5 := strings.ToLower(strings.TrimSpace(lb.FileMD5))
		if localMD5 == "" {
			continue
		}
		candidates := remoteByMD5[localMD5]
		picked := pickPreferredRemote(candidates, remoteMatched, func(idx int) string {
			return remoteBooks[idx].entry.Name
		}, LocalFilename(lb))
		if picked < 0 {
			continue
		}
		ir := remoteBooks[picked]
		rf := ir.entry
		localMatched[li] = true
		remoteMatched[picked] = true
		matches = append(matches, newEntryMatch(lb, ir.origIndex, MatchByMD5, lb.DriveFileID != rf.ID, false))
	}

	// Pass 3: Match by filename (case-insensitive), flagging MD5 mismatches as conflicts.
	for li, lb := range localBooks {
		if localMatched[li] {
			continue
		}
		norm := normalizeFilename(LocalFilename(lb))
		if norm == "" {
			continue
		}
		picked := -1
		for _, ri := range remoteByName[norm] {
			if !remoteMatched[ri] {
				picked = ri
				break
			}
		}
		if picked < 0 {
			continue
		}
		ir := remoteBooks[picked]
		rf := ir.entry
		localMatched[li] = true
		remoteMatched[picked] = true

		if lb.FileMD5 != "" && rf.MD5Checksum != "" && !strings.EqualFold(lb.FileMD5, rf.MD5Checksum) {
			matches = append(matches, newEntryMatch(lb, ir.origIndex, MatchByFilenameConflict, false, true))
		} else {
			matches = append(matches, newEntryMatch(lb, ir.origIndex, MatchByFilename, lb.DriveFileID != rf.ID, false))
		}
	}

	// Remaining unmatched local books.
	for li, lb := range localBooks {
		if localMatched[li] {
			continue
		}
		matches = append(matches, newEntryMatch(lb, -1, MatchLocalOnly, false, false))
	}

	// Remaining unmatched remote books.
	for ri, ir := range remoteBooks {
		if remoteMatched[ri] {
			continue
		}
		matches = append(matches, EntryMatch{
			RemoteIndex: ir.origIndex,
			MatchedBy:   MatchRemoteOnly,
		})
	}

	return matches
}

func pickPreferredRemote(candidates []int, remoteMatched []bool, getName func(int) string, localName string) int {
	normLocal := normalizeFilename(localName)
	firstFree := -1
	for _, ri := range candidates {
		if remoteMatched[ri] {
			continue
		}
		if firstFree < 0 {
			firstFree = ri
		}
		if normLocal != "" && normalizeFilename(getName(ri)) == normLocal {
			return ri
		}
	}
	return firstFree
}

func newEntryMatch(lb models.Book, remoteIdx int, matchedBy string, needsLink bool, changed bool) EntryMatch {
	return EntryMatch{
		LocalBookID:      lb.ID,
		LocalTitle:       lb.Title,
		LocalAuthor:      lb.Author,
		LocalFilename:    LocalFilename(lb),
		LocalMD5:         strings.ToLower(strings.TrimSpace(lb.FileMD5)),
		LocalDriveFileID: lb.DriveFileID,
		RemoteIndex:      remoteIdx,
		MatchedBy:        matchedBy,
		NeedsLink:        needsLink,
		ContentChanged:   changed,
	}
}

// LocalFilename returns the effective filename for a local Book record.
func LocalFilename(lb models.Book) string {
	if strings.TrimSpace(lb.Filename) != "" {
		return strings.TrimSpace(lb.Filename)
	}
	if strings.TrimSpace(lb.FilePath) != "" {
		return filepath.Base(lb.FilePath)
	}
	return ""
}

func normalizeFilename(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	return strings.ToLower(filepath.Base(trimmed))
}
