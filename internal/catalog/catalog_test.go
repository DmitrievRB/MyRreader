package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeAndCodeChecks(t *testing.T) {
	if got := CleanTitle("  Книга $1 / Тест*  "); got != "Книга 1 Тест" {
		t.Fatalf("unexpected CleanTitle: %q", got)
	}
	genres := DeduplicateGenres([]string{" фантастика ", "Фантастика", "", "боевик"})
	if len(genres) != 2 || genres[0] != "фантастика" || genres[1] != "боевик" {
		t.Fatalf("unexpected DeduplicateGenres: %#v", genres)
	}
	num, disp := NormalizeSequence("Цикл", "007")
	if num != "7" || disp != "Цикл (#7)" {
		t.Fatalf("unexpected NormalizeSequence: num=%q disp=%q", num, disp)
	}
	chk := RunCodeChecks("01_Попаданец_том_2.fb2", CheckInput{
		Authors:    "Иван Иванов",
		Title:      "Другое название",
		Genres:     []string{"popadanc_ru"},
		Annotation: "Коротко",
		Sequence:   "",
		TextChars:  500,
	})
	if chk == "ОК" || chk == "" {
		t.Fatalf("expected issues in RunCodeChecks, got %q", chk)
	}
}

func TestUpsertPreservesEnrichment(t *testing.T) {
	tmpDir := t.TempDir()
	bookFile := filepath.Join(tmpDir, "test_book.fb2")
	if err := os.WriteFile(bookFile, []byte("<xml/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	first := BuildEnrichedEntry(BookMetadataInput{
		FilePath:      bookFile,
		FileName:      "test_book.fb2",
		Authors:       "Автор",
		Title:         "Тест",
		Genres:        []string{"sf_fantasy"},
		SequenceName:  "Сага",
		SequenceNum:   "01",
		Lang:          "ru",
		Annotation:    "Достаточно длинная аннотация книги для прохождения проверки длины.",
		TextChars:     5000,
		SectionsCount: 3,
	}, nil)
	first.DescriptionRu = "Ручное описание от LLM."
	first.TagsRu = []string{"тег один", "тег два"}
	first.SettingToneRu = []string{"мрачный тон"}
	first.Sverka = "ОК"

	if _, err := UpsertBook(tmpDir, first); err != nil {
		t.Fatal(err)
	}

	updated := BuildEnrichedEntry(BookMetadataInput{
		FilePath:      bookFile,
		FileName:      "test_book.fb2",
		Authors:       "Автор",
		Title:         "Тест $1",
		Genres:        []string{"sf_fantasy", "sf_fantasy"},
		SequenceName:  "Сага",
		SequenceNum:   "01",
		Lang:          "ru",
		Annotation:    "Достаточно длинная аннотация книги для прохождения проверки длины.",
		TextChars:     5000,
		SectionsCount: 3,
	}, nil)

	cf, err := UpsertBook(tmpDir, updated)
	if err != nil {
		t.Fatal(err)
	}
	if len(cf.Books) != 1 {
		t.Fatalf("expected 1 book, got %d", len(cf.Books))
	}
	got := cf.Books[0]
	if got.CatalogTitle != "Тест 1" {
		t.Fatalf("expected normalized CatalogTitle 'Тест 1', got %q", got.CatalogTitle)
	}
	if got.DescriptionRu != "Ручное описание от LLM." {
		t.Fatalf("expected DescriptionRu preserved, got %q", got.DescriptionRu)
	}
	if len(got.TagsRu) != 2 || got.TagsRu[0] != "тег один" {
		t.Fatalf("expected TagsRu preserved, got %#v", got.TagsRu)
	}
	if cf.Metrics.CatalogEnriched != 1 {
		t.Fatalf("expected CatalogEnriched metric 1, got %d", cf.Metrics.CatalogEnriched)
	}
}
