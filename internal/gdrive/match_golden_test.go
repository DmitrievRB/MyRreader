package gdrive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"MyRreader/internal/models"
)

type bookMatcherGoldenFixture struct {
	Scenarios []bookMatcherGoldenScenario `json:"scenarios"`
}

type bookMatcherGoldenScenario struct {
	Name        string                     `json:"name"`
	LocalBooks  []models.Book              `json:"localBooks"`
	RemoteFiles []DriveFile                `json:"remoteFiles"`
	Expected    []bookMatcherExpectedMatch `json:"expected"`
}

type bookMatcherExpectedMatch struct {
	LocalBookID    int64  `json:"localBookId"`
	RemoteFileID   string `json:"remoteFileId"`
	MatchedBy      string `json:"matchedBy"`
	NeedsLink      bool   `json:"needsLink"`
	ContentChanged bool   `json:"contentChanged"`
}

func TestReconcileBooks_Golden(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "golden", "book_matcher.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var fx bookMatcherGoldenFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}

	for _, sc := range fx.Scenarios {
		t.Run(sc.Name, func(t *testing.T) {
			got := ReconcileBooks(sc.LocalBooks, sc.RemoteFiles)
			if len(got) != len(sc.Expected) {
				t.Fatalf("len(matches) = %d, want %d; got=%+v", len(got), len(sc.Expected), got)
			}
			for i, want := range sc.Expected {
				m := got[i]
				remoteID := ""
				if m.RemoteFile != nil {
					remoteID = m.RemoteFile.ID
				}
				if m.LocalBookID != want.LocalBookID ||
					remoteID != want.RemoteFileID ||
					m.MatchedBy != want.MatchedBy ||
					m.NeedsLink != want.NeedsLink ||
					m.ContentChanged != want.ContentChanged {
					t.Fatalf("match[%d]: got {local=%d remote=%q by=%q needsLink=%v changed=%v}, want %+v",
						i, m.LocalBookID, remoteID, m.MatchedBy, m.NeedsLink, m.ContentChanged, want)
				}
			}
		})
	}
}
