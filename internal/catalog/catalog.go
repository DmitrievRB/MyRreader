package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"MyRreader/internal/fsutil"
)

const CatalogFileName = "library_catalog.json"

type CatalogMetrics struct {
	TotalLibraryFiles  int     `json:"TotalLibraryFiles"`
	SelectedFiles      int     `json:"SelectedFiles"`
	CatalogBooksCount  int     `json:"CatalogBooksCount"`
	ProcessedThisRun   int     `json:"ProcessedThisRun"`
	SkippedAlreadyDone int     `json:"SkippedAlreadyDone"`
	ErrorsThisRun      int     `json:"ErrorsThisRun"`
	RunElapsedSec      float64 `json:"RunElapsedSec"`
	AvgSecPerBook      float64 `json:"AvgSecPerBook"`
	MinSecPerBook      float64 `json:"MinSecPerBook"`
	MaxSecPerBook      float64 `json:"MaxSecPerBook"`
	TokensThisRun      int     `json:"TokensThisRun"`
	TokensPerSec       float64 `json:"TokensPerSec"`
	CatalogEnriched    int     `json:"CatalogEnriched"`
	MetaNormalized     int     `json:"MetaNormalized"`
	CodeFlaggedCount   int     `json:"CodeFlaggedCount"`
	SverkaFlaggedCount int     `json:"SverkaFlaggedCount"`
}

type CatalogBook struct {
	FilePath          string   `json:"FilePath"`
	FileName          string   `json:"FileName"`
	Authors           string   `json:"Authors"`
	OriginalTitle     string   `json:"OriginalTitle"`
	CatalogTitle      string   `json:"CatalogTitle"`
	OriginalGenres    string   `json:"OriginalGenres"`
	CatalogGenres     []string `json:"CatalogGenres"`
	SequenceName      string   `json:"SequenceName"`
	SequenceNum       string   `json:"SequenceNum"`
	OriginalSequence  string   `json:"OriginalSequence"`
	CatalogSequence   string   `json:"CatalogSequence"`
	Lang              string   `json:"Lang"`
	TextChars         int      `json:"TextChars"`
	SectionsCount     int      `json:"SectionsCount"`
	CodeCheck         string   `json:"CodeCheck"`
	Sverka            string   `json:"Sverka"`
	DescriptionRu     string   `json:"DescriptionRu"`
	TagsRu            []string `json:"TagsRu"`
	SettingToneRu     []string `json:"SettingToneRu"`
	IsMetaNormalized  bool     `json:"IsMetaNormalized"`
	IsCatalogEnriched bool     `json:"IsCatalogEnriched"`
	Changes           []string `json:"Changes"`
}

type CatalogFile struct {
	GeneratedAt string         `json:"GeneratedAt"`
	BooksDir    string         `json:"BooksDir"`
	Metrics     CatalogMetrics `json:"Metrics"`
	Books       []CatalogBook  `json:"Books"`
}

type BookMetadataInput struct {
	FilePath      string
	FileName      string
	Authors       string
	Title         string
	Genres        []string
	SequenceName  string
	SequenceNum   string
	Lang          string
	Annotation    string
	TextChars     int
	SectionsCount int
}

// LoadCatalog reads library_catalog.json if present; missing file returns an empty catalog.
func LoadCatalog(booksDir string) (*CatalogFile, error) {
	catPath := filepath.Join(booksDir, CatalogFileName)
	raw, err := os.ReadFile(catPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &CatalogFile{
				BooksDir: booksDir,
				Books:    []CatalogBook{},
			}, nil
		}
		return nil, fmt.Errorf("read %s: %w", CatalogFileName, err)
	}
	trimmed := bytesTrimBOM(raw)
	if len(strings.TrimSpace(string(trimmed))) == 0 {
		return &CatalogFile{
			BooksDir: booksDir,
			Books:    []CatalogBook{},
		}, nil
	}
	var cf CatalogFile
	if err := json.Unmarshal(trimmed, &cf); err != nil {
		return nil, fmt.Errorf("parse %s: %w", CatalogFileName, err)
	}
	for i := range cf.Books {
		cf.Books[i].CodeCheck = decodeEscapedUnicode(cf.Books[i].CodeCheck)
		cf.Books[i].Sverka = decodeEscapedUnicode(cf.Books[i].Sverka)
		cf.Books[i].DescriptionRu = decodeEscapedUnicode(cf.Books[i].DescriptionRu)
		cf.Books[i].CatalogTitle = decodeEscapedUnicode(cf.Books[i].CatalogTitle)
		cf.Books[i].CatalogSequence = decodeEscapedUnicode(cf.Books[i].CatalogSequence)
	}
	if cf.Books == nil {
		cf.Books = []CatalogBook{}
	}
	if cf.BooksDir == "" {
		cf.BooksDir = booksDir
	}
	return &cf, nil
}

// FindEntry looks up a catalog book entry by FileName (case-insensitive) or normalized FilePath.
func FindEntry(cf *CatalogFile, fileName, filePath string) (*CatalogBook, bool) {
	if cf == nil || len(cf.Books) == 0 {
		return nil, false
	}
	normPath := normalizePathKey(filePath)
	baseName := strings.ToLower(strings.TrimSpace(fileName))
	if baseName == "" && filePath != "" {
		baseName = strings.ToLower(filepath.Base(filePath))
	}

	if normPath != "" {
		for i := range cf.Books {
			if normalizePathKey(cf.Books[i].FilePath) == normPath {
				return &cf.Books[i], true
			}
		}
	}
	if baseName != "" {
		for i := range cf.Books {
			bName := strings.ToLower(strings.TrimSpace(cf.Books[i].FileName))
			if bName == "" && cf.Books[i].FilePath != "" {
				bName = strings.ToLower(filepath.Base(cf.Books[i].FilePath))
			}
			if bName == baseName {
				return &cf.Books[i], true
			}
		}
	}
	return nil, false
}

// BuildEnrichedEntry creates/updates a CatalogBook deterministically while preserving
// any existing LLM-generated DescriptionRu, TagsRu, SettingToneRu, and Sverka.
func BuildEnrichedEntry(in BookMetadataInput, existing *CatalogBook) CatalogBook {
	fileName := strings.TrimSpace(in.FileName)
	if fileName == "" && in.FilePath != "" {
		fileName = filepath.Base(in.FilePath)
	}

	cleanTitle := CleanTitle(in.Title)
	if cleanTitle == "" {
		cleanTitle = strings.TrimSuffix(fileName, filepath.Ext(fileName))
	}

	origGenres := make([]string, 0, len(in.Genres))
	for _, g := range in.Genres {
		if t := strings.TrimSpace(g); t != "" {
			origGenres = append(origGenres, t)
		}
	}
	origGenresJoined := strings.Join(origGenres, ", ")
	catGenres := DeduplicateGenres(origGenres)
	newGenresJoined := strings.Join(catGenres, ", ")

	origSeqName := strings.TrimSpace(in.SequenceName)
	origSeqNum := strings.TrimSpace(in.SequenceNum)
	origSeqDisplay := ""
	if origSeqName != "" {
		if origSeqNum != "" {
			origSeqDisplay = origSeqName + " (#" + origSeqNum + ")"
		} else {
			origSeqDisplay = origSeqName
		}
	}

	cleanSeqNum, catSeqDisplay := NormalizeSequence(origSeqName, origSeqNum)

	titleChanged := cleanTitle != strings.TrimSpace(in.Title)
	genresChanged := origGenresJoined != newGenresJoined
	seqChanged := catSeqDisplay != origSeqDisplay

	codeCheck := RunCodeChecks(fileName, CheckInput{
		Authors:    in.Authors,
		Title:      in.Title,
		Genres:     origGenres,
		Annotation: in.Annotation,
		Sequence:   catSeqDisplay,
		TextChars:  in.TextChars,
	})

	var descRu, sverka string
	var tagsRu, settingToneRu []string
	if existing != nil {
		descRu = strings.TrimSpace(existing.DescriptionRu)
		sverka = strings.TrimSpace(existing.Sverka)
		tagsRu = append([]string{}, existing.TagsRu...)
		settingToneRu = append([]string{}, existing.SettingToneRu...)
	}
	if tagsRu == nil {
		tagsRu = []string{}
	}
	if settingToneRu == nil {
		settingToneRu = []string{}
	}

	var changes []string
	if titleChanged {
		changes = append(changes, fmt.Sprintf("title: '%s' -> '%s'", strings.TrimSpace(in.Title), cleanTitle))
	}
	if genresChanged {
		changes = append(changes, fmt.Sprintf("genres: '%s' -> '%s'", origGenresJoined, newGenresJoined))
	}
	if seqChanged {
		changes = append(changes, fmt.Sprintf("sequence: '%s' -> '%s'", origSeqDisplay, catSeqDisplay))
	}
	if len(tagsRu) > 0 {
		changes = append(changes, "tags_ru: "+strings.Join(tagsRu, ", "))
	}
	if len(settingToneRu) > 0 {
		changes = append(changes, "setting_tone_ru: "+strings.Join(settingToneRu, ", "))
	}
	if descRu != "" {
		changes = append(changes, "description_ru: set")
	}
	if changes == nil {
		changes = []string{}
	}

	isMetaNorm := titleChanged || genresChanged || seqChanged
	isEnriched := descRu != "" || len(tagsRu) > 0 || len(settingToneRu) > 0

	return CatalogBook{
		FilePath:          in.FilePath,
		FileName:          fileName,
		Authors:           strings.TrimSpace(in.Authors),
		OriginalTitle:     strings.TrimSpace(in.Title),
		CatalogTitle:      cleanTitle,
		OriginalGenres:    origGenresJoined,
		CatalogGenres:     catGenres,
		SequenceName:      origSeqName,
		SequenceNum:       cleanSeqNum,
		OriginalSequence:  origSeqDisplay,
		CatalogSequence:   catSeqDisplay,
		Lang:              strings.TrimSpace(in.Lang),
		TextChars:         in.TextChars,
		SectionsCount:     in.SectionsCount,
		CodeCheck:         codeCheck,
		Sverka:            sverka,
		DescriptionRu:     descRu,
		TagsRu:            tagsRu,
		SettingToneRu:     settingToneRu,
		IsMetaNormalized:  isMetaNorm,
		IsCatalogEnriched: isEnriched,
		Changes:           changes,
	}
}

// UpsertBook atomically updates or inserts a CatalogBook into library_catalog.json
// without overwriting existing DescriptionRu, TagsRu, SettingToneRu, or Sverka.
func UpsertBook(booksDir string, entry CatalogBook) (*CatalogFile, error) {
	cf, err := LoadCatalog(booksDir)
	if err != nil {
		return nil, err
	}

	replaced := false
	for i := range cf.Books {
		if sameBookEntry(cf.Books[i], entry) {
			prev := cf.Books[i]
			if strings.TrimSpace(entry.DescriptionRu) == "" {
				entry.DescriptionRu = prev.DescriptionRu
			}
			if len(entry.TagsRu) == 0 && len(prev.TagsRu) > 0 {
				entry.TagsRu = append([]string{}, prev.TagsRu...)
			}
			if len(entry.SettingToneRu) == 0 && len(prev.SettingToneRu) > 0 {
				entry.SettingToneRu = append([]string{}, prev.SettingToneRu...)
			}
			if strings.TrimSpace(entry.Sverka) == "" {
				entry.Sverka = prev.Sverka
			}
			entry.IsCatalogEnriched = strings.TrimSpace(entry.DescriptionRu) != "" || len(entry.TagsRu) > 0 || len(entry.SettingToneRu) > 0
			cf.Books[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		cf.Books = append(cf.Books, entry)
	}

	recomputeMetrics(cf, booksDir)
	cf.GeneratedAt = time.Now().Format(time.RFC3339Nano)
	cf.BooksDir = booksDir

	encoded, err := json.MarshalIndent(cf, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", CatalogFileName, err)
	}
	catPath := filepath.Join(booksDir, CatalogFileName)
	if err := fsutil.WriteFileAtomic(catPath, encoded, 0o644); err != nil {
		return nil, fmt.Errorf("write %s: %w", CatalogFileName, err)
	}
	return cf, nil
}

func recomputeMetrics(cf *CatalogFile, booksDir string) {
	totalFiles := 0
	if entries, err := os.ReadDir(booksDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".fb2" || ext == ".zip" || ext == ".epub" {
				totalFiles++
			}
		}
	}

	enriched := 0
	normMeta := 0
	codeFlags := 0
	sverkaFlags := 0

	for _, b := range cf.Books {
		if b.IsCatalogEnriched || strings.TrimSpace(b.DescriptionRu) != "" || len(b.TagsRu) > 0 || len(b.SettingToneRu) > 0 {
			enriched++
		}
		if b.IsMetaNormalized {
			normMeta++
		}
		cc := strings.TrimSpace(b.CodeCheck)
		if cc != "" && cc != "OK" && !strings.EqualFold(cc, "ОК") {
			codeFlags++
		}
		sv := strings.TrimSpace(b.Sverka)
		if sv != "" && !strings.EqualFold(sv, "ОК") && !strings.EqualFold(sv, "ОК.") && !strings.EqualFold(sv, "OK") {
			sverkaFlags++
		}
	}

	cf.Metrics.TotalLibraryFiles = totalFiles
	cf.Metrics.SelectedFiles = len(cf.Books)
	cf.Metrics.CatalogBooksCount = len(cf.Books)
	cf.Metrics.CatalogEnriched = enriched
	cf.Metrics.MetaNormalized = normMeta
	cf.Metrics.CodeFlaggedCount = codeFlags
	cf.Metrics.SverkaFlaggedCount = sverkaFlags
}

func sameBookEntry(a, b CatalogBook) bool {
	na := normalizePathKey(a.FilePath)
	nb := normalizePathKey(b.FilePath)
	if na != "" && nb != "" && na == nb {
		return true
	}
	fa := strings.ToLower(strings.TrimSpace(a.FileName))
	if fa == "" && a.FilePath != "" {
		fa = strings.ToLower(filepath.Base(a.FilePath))
	}
	fb := strings.ToLower(strings.TrimSpace(b.FileName))
	if fb == "" && b.FilePath != "" {
		fb = strings.ToLower(filepath.Base(b.FilePath))
	}
	return fa != "" && fa == fb
}

func normalizePathKey(p string) string {
	t := strings.TrimSpace(p)
	if t == "" {
		return ""
	}
	return strings.ToLower(filepath.Clean(t))
}

func bytesTrimBOM(raw []byte) []byte {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return raw[3:]
	}
	return raw
}

func decodeEscapedUnicode(s string) string {
	if !strings.Contains(s, `\u`) && !strings.Contains(s, `\U`) {
		return s
	}
	quoted := `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	var out string
	if err := json.Unmarshal([]byte(quoted), &out); err == nil {
		return out
	}
	return s
}
