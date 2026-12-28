package gdrive

import (
	"testing"

	"MyRreader/internal/models"
)

func TestReconcileBooksPriorityAndConflicts(t *testing.T) {
	local := []models.Book{
		{
			ID:          1,
			Title:       "Renamed Book",
			Filename:    "local-renamed.fb2.zip",
			FileMD5:     "11111111111111111111111111111111",
			DriveFileID: "drv-1",
		},
		{
			ID:       2,
			Title:    "Matched By MD5",
			Filename: "different-name.epub",
			FileMD5:  "22222222222222222222222222222222",
		},
		{
			ID:       3,
			Title:    "Matched By Name Conflict",
			Filename: "Conflict.fb2",
			FileMD5:  "33333333333333333333333333333333",
		},
		{
			ID:       4,
			Title:    "Matched By Name No MD5",
			Filename: "Legacy.fb2",
		},
		{
			ID:       5,
			Title:    "Local Only Book",
			Filename: "local-only.epub",
			FileMD5:  "55555555555555555555555555555555",
		},
	}

	remote := []DriveFile{
		{
			ID:          "drv-1",
			Name:        "old-drive-name.fb2.zip",
			MD5Checksum: "99999999999999999999999999999999", // modified on Drive
		},
		{
			ID:          "drv-2",
			Name:        "cloud-name.epub",
			MD5Checksum: "22222222222222222222222222222222",
		},
		{
			ID:          "drv-3",
			Name:        "conflict.fb2",
			MD5Checksum: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		},
		{
			ID:   "drv-4",
			Name: "legacy.fb2",
		},
		{
			ID:          "drv-6",
			Name:        "CloudOnly.fb2.zip",
			MD5Checksum: "66666666666666666666666666666666",
		},
		{
			// Should be ignored as non-book file
			ID:   "drv-po",
			Name: "CloudOnly.fb2.zip.po",
		},
		{
			// Should be ignored as folder
			ID:       "drv-dir",
			Name:     "Subfolder.fb2",
			MimeType: FolderMimeType,
			IsFolder: true,
		},
	}

	matches := ReconcileBooks(local, remote)
	byLocal := map[int64]BookMatch{}
	var remoteOnly []BookMatch
	for _, m := range matches {
		if m.LocalBookID != 0 {
			byLocal[m.LocalBookID] = m
		} else {
			remoteOnly = append(remoteOnly, m)
		}
	}

	if m := byLocal[1]; m.MatchedBy != MatchByDriveID || !m.ContentChanged || m.NeedsLink {
		t.Errorf("unexpected book 1 match: %+v", m)
	}
	if m := byLocal[2]; m.MatchedBy != MatchByMD5 || !m.NeedsLink || m.RemoteFile.ID != "drv-2" {
		t.Errorf("unexpected book 2 match: %+v", m)
	}
	if m := byLocal[3]; m.MatchedBy != MatchByFilenameConflict || !m.ContentChanged {
		t.Errorf("unexpected book 3 match: %+v", m)
	}
	if m := byLocal[4]; m.MatchedBy != MatchByFilename || !m.NeedsLink {
		t.Errorf("unexpected book 4 match: %+v", m)
	}
	if m := byLocal[5]; m.MatchedBy != MatchLocalOnly || m.RemoteFile != nil {
		t.Errorf("unexpected book 5 match: %+v", m)
	}
	if len(remoteOnly) != 1 || remoteOnly[0].RemoteFile.ID != "drv-6" || remoteOnly[0].MatchedBy != MatchRemoteOnly {
		t.Errorf("unexpected remoteOnly matches: %+v", remoteOnly)
	}
}
