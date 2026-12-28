package parser

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"MyRreader/internal/hyphen"
)

var imgSrcRe = regexp.MustCompile(`<img[^>]+src="([^"]*)"`)

func TestRealBooksInWorkspace(t *testing.T) {
	booksDir := filepath.Join("..", "..", "build", "bin", "data", "books")
	entries, err := os.ReadDir(booksDir)
	if err != nil {
		t.Skipf("real books directory not found (%s): %v", booksDir, err)
	}

	var bookFiles []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if _, err := DetectFormat(e.Name()); err == nil {
			bookFiles = append(bookFiles, filepath.Join(booksDir, e.Name()))
		}
	}
	if len(bookFiles) == 0 {
		t.Skip("no supported book files in build/bin/data/books")
	}

	for _, bf := range bookFiles {
		name := filepath.Base(bf)
		t.Run(name, func(t *testing.T) {
			parsed, err := ParseBookWithOptions(bf, ParseOptions{BookID: 1})
			if err != nil {
				t.Fatalf("ParseBook(%s) failed: %v", name, err)
			}

			maxChBytes := 0
			totalHTML := 0
			totalShy := 0
			totalImgs := 0
			for _, ch := range parsed.Chapters {
				totalHTML += len(ch.HTML)
				if len(ch.HTML) > maxChBytes {
					maxChBytes = len(ch.HTML)
				}
				totalShy += strings.Count(ch.HTML, hyphen.SoftHyphenEntity)
			}

			t.Logf("Format=%s Title=%q Author=%q Series=%q (#%d)", parsed.Format, parsed.Title, parsed.Author, parsed.Series, parsed.SeriesIndex)
			t.Logf("Cover: %d bytes (%s) | Chapters: %d | MaxChapterHTML: %d bytes | TotalHTML: %d bytes | TotalChars: %d | TOC: %d | Assets: %d | &shy;: %d",
				len(parsed.CoverBytes), parsed.CoverExt, len(parsed.Chapters), maxChBytes, totalHTML, parsed.TotalChars, len(parsed.TOC), len(parsed.Assets), totalShy)
			for i := 0; i < len(parsed.TOC) && i < 5; i++ {
				t.Logf("  TOC[%d]: %q (id=%s, ch=%d)", i, parsed.TOC[i].Title, parsed.TOC[i].ID, parsed.TOC[i].ChapterIdx)
			}

			if strings.TrimSpace(parsed.Title) == "" {
				t.Errorf("empty Title")
			}
			if !utf8.ValidString(parsed.Title) || strings.ContainsRune(parsed.Title, '\uFFFD') {
				t.Errorf("invalid UTF-8 or replacement char in Title: %q", parsed.Title)
			}
			if strings.TrimSpace(parsed.Author) == "" {
				t.Errorf("empty Author")
			}
			if !utf8.ValidString(parsed.Author) || strings.ContainsRune(parsed.Author, '\uFFFD') {
				t.Errorf("invalid UTF-8 or replacement char in Author: %q", parsed.Author)
			}
			if len(parsed.Chapters) == 0 {
				t.Fatalf("expected non-empty Chapters slice")
			}
			if parsed.TotalChars < 500 {
				t.Errorf("TotalChars unexpectedly small: %d", parsed.TotalChars)
			}
			if totalShy == 0 {
				t.Errorf("expected Russian soft hyphens (&shy;) in HTML")
			}

			for i, ch := range parsed.Chapters {
				if ch.Index != i {
					t.Errorf("chapter[%d].Index = %d", i, ch.Index)
				}
				if !utf8.ValidString(ch.HTML) || strings.ContainsRune(ch.HTML, '\uFFFD') {
					t.Errorf("invalid UTF-8 or replacement char in chapter[%d] HTML", i)
				}
				if !utf8.ValidString(ch.PlainText) || strings.ContainsRune(ch.PlainText, '\uFFFD') {
					t.Errorf("invalid UTF-8 or replacement char in chapter[%d] PlainText", i)
				}
				if strings.ContainsRune(ch.PlainText, hyphen.SoftHyphenRune) || strings.Contains(ch.PlainText, hyphen.SoftHyphenEntity) {
					t.Errorf("chapter[%d].PlainText contains soft hyphen", i)
				}
				if !strings.Contains(ch.HTML, "<section") {
					t.Errorf("chapter[%d] missing <section wrapper", i)
				}
				if strings.Contains(strings.ToLower(ch.HTML), "<script") {
					t.Errorf("chapter[%d] contains <script>", i)
				}
				if strings.Contains(strings.ToLower(ch.HTML), "data:image/") {
					t.Errorf("chapter[%d] contains unexpected inline data:image/ URL", i)
				}
				matches := imgSrcRe.FindAllStringSubmatch(ch.HTML, -1)
				totalImgs += len(matches)
				for _, m := range matches {
					if strings.HasPrefix(m[1], "data:") {
						t.Errorf("chapter[%d] still has data: img src", i)
					}
					if strings.HasPrefix(m[1], "/book-asset/1/") {
						assetID := strings.TrimPrefix(m[1], "/book-asset/1/")
						if _, ok := parsed.Assets[assetID]; !ok {
							t.Errorf("chapter[%d] references missing asset %q", i, assetID)
						}
					}
				}
			}
			t.Logf("Embedded <img> tags across all chapters: %d", totalImgs)

			for i, item := range parsed.TOC {
				if item.ID == "" {
					t.Errorf("TOC[%d] has empty ID", i)
				}
				if item.ChapterIdx < 0 || item.ChapterIdx >= len(parsed.Chapters) {
					t.Errorf("TOC[%d].ChapterIdx=%d out of range [0, %d)", i, item.ChapterIdx, len(parsed.Chapters))
				}
				if !utf8.ValidString(item.Title) || strings.ContainsRune(item.Title, '\uFFFD') {
					t.Errorf("TOC[%d] has invalid Title: %q", i, item.Title)
				}
			}
		})
	}
}
