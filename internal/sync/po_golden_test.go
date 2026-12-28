package sync

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"MyRreader/internal/gdrive"
	"MyRreader/internal/models"
)

type poGoldenFixture struct {
	ParseCases    []poParseGoldenCase    `json:"parseCases"`
	FormatCases   []poFormatGoldenCase   `json:"formatCases"`
	ResolveCases  []poResolveGoldenCase  `json:"resolveCases"`
	FilenameCases []poFilenameGoldenCase `json:"filenameCases"`
}

type poParseGoldenCase struct {
	Name      string     `json:"name"`
	Input     string     `json:"input"`
	BOM       bool       `json:"bom"`
	WantError bool       `json:"wantError"`
	Want      PoPosition `json:"want"`
}

type poFormatGoldenCase struct {
	Name string     `json:"name"`
	Pos  PoPosition `json:"pos"`
	Want string     `json:"want"`
}

type poResolveGoldenCase struct {
	Name       string                  `json:"name"`
	Po         PoPosition              `json:"po"`
	Chapters   []models.ChapterSummary `json:"chapters"`
	TotalChars int                     `json:"totalChars"`
	Want       ResolvedPosition        `json:"want"`
}

type poFilenameGoldenCase struct {
	Input      string `json:"input"`
	PoFilename string `json:"poFilename"`
	BookFromPo string `json:"bookFromPo"`
	IsMoonPo   bool   `json:"isMoonPo"`
}

func loadPoGoldenFixture(t *testing.T) poGoldenFixture {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "golden", "po_codec.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var fx poGoldenFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	return fx
}

func TestPoCodec_Golden(t *testing.T) {
	fx := loadPoGoldenFixture(t)
	const eps = 1e-6

	for _, tc := range fx.ParseCases {
		t.Run("parse/"+tc.Name, func(t *testing.T) {
			data := []byte(tc.Input)
			if tc.BOM {
				data = append([]byte{0xEF, 0xBB, 0xBF}, data...)
			}
			got, err := ParsePo(data)
			if tc.WantError {
				if err == nil {
					t.Fatalf("expected error for %q, got %+v", tc.Input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.Input, err)
			}
			if got.TimestampMs != tc.Want.TimestampMs ||
				got.Chapter != tc.Want.Chapter ||
				got.SplitIndex != tc.Want.SplitIndex ||
				got.CharOffset != tc.Want.CharOffset ||
				math.Abs(got.Percent-tc.Want.Percent) > eps {
				t.Fatalf("got %+v, want %+v", got, tc.Want)
			}
		})
	}

	for _, tc := range fx.FormatCases {
		t.Run("format/"+tc.Name, func(t *testing.T) {
			got := string(FormatPo(tc.Pos))
			if got != tc.Want {
				t.Fatalf("got %q, want %q", got, tc.Want)
			}
		})
	}

	for _, tc := range fx.ResolveCases {
		t.Run("resolve/"+tc.Name, func(t *testing.T) {
			got := ResolvePoPosition(tc.Po, tc.Chapters, tc.TotalChars)
			if got.ChapterIdx != tc.Want.ChapterIdx ||
				got.CharOffset != tc.Want.CharOffset ||
				got.UsedPercentFallback != tc.Want.UsedPercentFallback ||
				math.Abs(got.ProgressPercent-tc.Want.ProgressPercent) > eps ||
				math.Abs(got.DivergencePercent-tc.Want.DivergencePercent) > eps {
				t.Fatalf("got %+v, want %+v", got, tc.Want)
			}
		})
	}

	for _, tc := range fx.FilenameCases {
		t.Run("filename/"+tc.Input, func(t *testing.T) {
			if got := PoFilenameForBook(tc.Input); got != tc.PoFilename {
				t.Fatalf("PoFilenameForBook(%q) = %q, want %q", tc.Input, got, tc.PoFilename)
			}
			if got := BookFilenameFromPo(tc.Input); got != tc.BookFromPo {
				t.Fatalf("BookFilenameFromPo(%q) = %q, want %q", tc.Input, got, tc.BookFromPo)
			}
			if got := gdrive.IsMoonPoFile(tc.Input); got != tc.IsMoonPo {
				t.Fatalf("IsMoonPoFile(%q) = %v, want %v", tc.Input, got, tc.IsMoonPo)
			}
		})
	}
}
