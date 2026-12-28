package parser

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"MyRreader/internal/models"
)

// MaxChapterHTMLBytes is the target upper bound (~150 KB) before splitting
// overly long FB2 sections or EPUB spine items into sequential chapters.
const MaxChapterHTMLBytes = 150 * 1024

// ParseOptions configures book parsing behavior.
type ParseOptions struct {
	BookID int64
}

// Chapter holds a single parsed, hyphenated chapter ready for the reader.
type Chapter struct {
	Index      int
	ID         string
	Title      string
	HTML       string
	PlainText  string
	CharLength int
}

// Asset represents an extracted internal illustration or media resource.
type Asset struct {
	ID          string
	ContentType string
	Data        []byte
}

// ParsedBook holds metadata, cover bytes, chapters, table of contents, and extracted assets.
type ParsedBook struct {
	Title         string
	Author        string
	Series        string
	SeriesIndex   int
	Lang          string
	Genres        []string
	Annotation    string
	Excerpt       string
	SectionsCount int
	Format        string
	CoverBytes    []byte
	CoverExt      string
	Chapters      []Chapter
	TOC           []models.TOCItem
	Assets        map[string]Asset
	Notes         map[string]models.FootnoteContent
	TotalChars    int
}

// DetectFormat returns the normalized book format ("fb2.zip", "fb2", "epub") or an error.
func DetectFormat(filePath string) (string, error) {
	lower := strings.ToLower(filePath)
	switch {
	case strings.HasSuffix(lower, ".fb2.zip"):
		return "fb2.zip", nil
	case strings.HasSuffix(lower, ".fb2"):
		return "fb2", nil
	case strings.HasSuffix(lower, ".epub"):
		return "epub", nil
	default:
		return "", fmt.Errorf("unsupported book format: %s", filepath.Base(filePath))
	}
}

// ParseBook parses a .fb2.zip, .fb2, or .epub file into chapters and assets (BookID 0).
func ParseBook(filePath string) (*ParsedBook, error) {
	return ParseBookWithOptions(filePath, ParseOptions{})
}

// ParseBookWithOptions parses a book using the supplied ParseOptions (e.g. BookID for /book-asset/ URLs).
func ParseBookWithOptions(filePath string, opts ParseOptions) (*ParsedBook, error) {
	format, err := DetectFormat(filePath)
	if err != nil {
		return nil, err
	}

	var book *ParsedBook
	switch format {
	case "fb2.zip":
		book, err = parseFB2Zip(filePath, opts)
	case "fb2":
		book, err = parseFB2File(filePath, opts)
	case "epub":
		book, err = parseEPUB(filePath, opts)
	default:
		return nil, fmt.Errorf("unsupported format: %s", format)
	}
	if err != nil {
		return nil, err
	}
	finalizeBookMetrics(book)
	return book, nil
}

// FileHashes computes hex-encoded SHA-256 and MD5 checksums of a file in a single read pass.
func FileHashes(filePath string) (sha256Hex, md5Hex string, err error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", "", err
	}
	defer f.Close()

	h256 := sha256.New()
	hMD5 := md5.New()
	if _, err := io.Copy(io.MultiWriter(h256, hMD5), f); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(h256.Sum(nil)), hex.EncodeToString(hMD5.Sum(nil)), nil
}

// FileSHA256 computes the hex-encoded SHA-256 hash of a file.
func FileSHA256(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FileMD5 computes the hex-encoded MD5 checksum of a file (matching Google Drive md5Checksum).
func FileMD5(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func finalizeBookMetrics(book *ParsedBook) {
	if book.Assets == nil {
		book.Assets = make(map[string]Asset)
	}
	if book.Notes == nil {
		book.Notes = make(map[string]models.FootnoteContent)
	}
	total := 0
	for i := range book.Chapters {
		ch := &book.Chapters[i]
		ch.Index = i
		if ch.ID == "" {
			ch.ID = fmt.Sprintf("ch-%d", i)
		}
		ch.CharLength = utf8.RuneCountInString(ch.PlainText)
		total += ch.CharLength
	}
	book.TotalChars = total
}

func assetURL(bookID int64, assetID string) string {
	return fmt.Sprintf("/book-asset/%d/%s", bookID, assetID)
}

func makeAssetID(seq int, ext string) string {
	if ext == "" || !strings.HasPrefix(ext, ".") {
		ext = ".jpg"
	}
	return fmt.Sprintf("asset_%04d%s", seq, ext)
}

func parseSeriesIndex(raw string) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		if n > 0 {
			return n
		}
		return 0
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && f >= 1 && f <= float64(^uint(0)>>1) {
		n := int(f)
		if n > 0 {
			return n
		}
	}
	return 0
}

func extFromContentType(ct string, fallbackName string) string {
	ct = strings.ToLower(strings.TrimSpace(ct))
	switch {
	case strings.Contains(ct, "png"):
		return ".png"
	case strings.Contains(ct, "webp"):
		return ".webp"
	case strings.Contains(ct, "gif"):
		return ".gif"
	case strings.Contains(ct, "svg"):
		return ".svg"
	case strings.Contains(ct, "jpeg"), strings.Contains(ct, "jpg"):
		return ".jpg"
	}
	ext := strings.ToLower(filepath.Ext(fallbackName))
	if ext != "" {
		return ext
	}
	return ".jpg"
}
