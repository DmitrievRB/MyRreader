package catalog

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reBookPart      = regexp.MustCompile(`(?i)(книга|том|часть|\b0?\d\b)`)
	reNonStdGenre   = regexp.MustCompile(`(?i)(boyar|popadanc|sf_heroic)`)
	reTitleBadChars = regexp.MustCompile(`[\$<>|/\*\?]`)
	reLeadingNumSep = regexp.MustCompile(`^\d+[\s._-]+`)
	reUnderscores   = regexp.MustCompile(`[_]+`)
)

// CheckInput holds metadata and text stats for local quality checks (no LLM).
type CheckInput struct {
	Authors    string
	Title      string
	Genres     []string
	Annotation string
	Sequence   string
	TextChars  int
}

// RunCodeChecks mirrors Run-LibraryCatalog.ps1 Get-CodeChecks without external LLM.
func RunCodeChecks(fileName string, meta CheckInput) string {
	var issues []string

	if strings.TrimSpace(meta.Authors) == "" {
		issues = append(issues, "нет автора")
	}
	if strings.TrimSpace(meta.Title) == "" {
		issues = append(issues, "нет названия")
	}
	if len(meta.Genres) == 0 {
		issues = append(issues, "нет жанров")
	}
	if strings.TrimSpace(meta.Annotation) == "" {
		issues = append(issues, "нет аннотации")
	} else if len([]rune(meta.Annotation)) < 40 {
		issues = append(issues, fmt.Sprintf("короткая аннотация (%d симв.)", len([]rune(meta.Annotation))))
	}

	if reTitleBadChars.MatchString(meta.Title) {
		issues = append(issues, fmt.Sprintf("спецсимволы в названии (%s)", meta.Title))
	}

	if len(meta.Genres) > 0 {
		counts := make(map[string]int, len(meta.Genres))
		var dups []string
		var nonStd []string
		for _, g := range meta.Genres {
			gt := strings.TrimSpace(g)
			if gt == "" {
				continue
			}
			lk := strings.ToLower(gt)
			counts[lk]++
			if counts[lk] == 2 {
				dups = append(dups, gt)
			}
			if reNonStdGenre.MatchString(gt) && !containsFold(nonStd, gt) {
				nonStd = append(nonStd, gt)
			}
		}
		if len(dups) > 0 {
			issues = append(issues, "дубли жанров: "+strings.Join(dups, ", "))
		}
		if len(nonStd) > 0 {
			issues = append(issues, "нестандартные жанры: "+strings.Join(nonStd, ", "))
		}
	}

	if strings.TrimSpace(meta.Sequence) == "" && reBookPart.MatchString(fileName) {
		issues = append(issues, "не заполнена серия при наличии номера/тома в файле")
	}

	baseFile := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	baseFile = strings.TrimSuffix(strings.ToLower(baseFile), ".fb2")
	cleanFile := strings.TrimSpace(reUnderscores.ReplaceAllString(reLeadingNumSep.ReplaceAllString(baseFile, ""), " "))
	cleanTitle := strings.ToLower(strings.Join(strings.Fields(reTitleBadChars.ReplaceAllString(meta.Title, "")), " "))
	if cleanTitle != "" && cleanFile != "" &&
		cleanFile != cleanTitle &&
		!strings.Contains(cleanFile, cleanTitle) &&
		!strings.Contains(cleanTitle, cleanFile) {
		issues = append(issues, "расхождение имени файла и названия")
	}

	if meta.TextChars == 0 {
		issues = append(issues, "пустой текст книги")
	} else if meta.TextChars < 2000 {
		issues = append(issues, fmt.Sprintf("малый объём текста (%d симв.)", meta.TextChars))
	}

	if len(issues) == 0 {
		return "ОК"
	}
	return strings.Join(issues, "; ")
}

func containsFold(slice []string, item string) bool {
	for _, s := range slice {
		if strings.EqualFold(s, item) {
			return true
		}
	}
	return false
}
