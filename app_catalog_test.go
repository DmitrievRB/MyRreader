package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/catalog"
	"MyRreader/internal/db"
	"MyRreader/internal/paths"
)

func TestCatalogSyncAndImportEnrichment(t *testing.T) {
	tmpBase := t.TempDir()
	appPaths, err := paths.ResolveFromBase(tmpBase)
	if err != nil {
		t.Fatalf("ResolveFromBase: %v", err)
	}

	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	app := NewApp(appPaths)
	app.initStore(conn)

	// Pre-seed library_catalog.json with an LLM-enriched entry
	seeded := catalog.CatalogBook{
		FilePath:          filepath.Join(appPaths.BooksDir, "hero_saga_1.fb2"),
		FileName:          "hero_saga_1.fb2",
		Authors:           "Иван Петров",
		OriginalTitle:     "Путь $1",
		CatalogTitle:      "Путь 1",
		CatalogGenres:     []string{"фэнтези"},
		SequenceName:      "Сага",
		SequenceNum:       "1",
		CatalogSequence:   "Сага (#1)",
		DescriptionRu:     "Нейтральное описание завязки книги.",
		TagsRu:            []string{"магия", "приключения"},
		SettingToneRu:     []string{"тёмное фэнтези"},
		CodeCheck:         "ОК",
		Sverka:            "ОК",
		IsMetaNormalized:  true,
		IsCatalogEnriched: true,
	}
	if _, err := catalog.UpsertBook(appPaths.BooksDir, seeded); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}

	// Create sample FB2 book matching hero_saga_1.fb2
	srcDir := t.TempDir()
	fb2Path := filepath.Join(srcDir, "hero_saga_1.fb2")
	fb2Body := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <genre>sf_fantasy</genre>
      <author><first-name>Иван</first-name><last-name>Петров</last-name></author>
      <book-title>Путь $1</book-title>
      <annotation><p>Длинная аннотация книги о приключениях героя в магическом мире.</p></annotation>
      <lang>ru</lang>
      <sequence name="Сага" number="01"/>
    </title-info>
  </description>
  <body>
    <section><title><p>Глава 1</p></title><p>` + strings.Repeat("Текст главы книги. ", 150) + `</p></section>
  </body>
</FictionBook>`
	if err := os.WriteFile(fb2Path, []byte(fb2Body), 0o644); err != nil {
		t.Fatalf("write fb2: %v", err)
	}

	imported, err := app.ImportBook(fb2Path)
	if err != nil {
		t.Fatalf("ImportBook: %v", err)
	}
	if imported.CatalogTitle != "Путь 1" {
		t.Fatalf("expected CatalogTitle 'Путь 1', got %q", imported.CatalogTitle)
	}
	if imported.DescriptionRu != "Нейтральное описание завязки книги." {
		t.Fatalf("expected DescriptionRu preserved, got %q", imported.DescriptionRu)
	}
	if len(imported.TagsRu) != 2 || imported.TagsRu[0] != "магия" {
		t.Fatalf("expected TagsRu preserved, got %#v", imported.TagsRu)
	}
	if !imported.IsCatalogEnriched {
		t.Fatalf("expected IsCatalogEnriched=true")
	}

	// Import a brand-new book not in catalog yet -> should be normalized and upserted
	fb2NewPath := filepath.Join(srcDir, "new_book.fb2")
	fb2New := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <genre>sf</genre>
      <genre>sf</genre>
      <author><first-name>Анна</first-name><last-name>Смирнова</last-name></author>
      <book-title>Новая * Книга</book-title>
      <annotation><p>Подробная аннотация новой книги, достаточной длины для проверки.</p></annotation>
      <lang>ru</lang>
      <sequence name="Звёзды" number="02"/>
    </title-info>
  </description>
  <body>
    <section><title><p>Глава 1</p></title><p>` + strings.Repeat("Космический корабль летел вперёд. ", 120) + `</p></section>
  </body>
</FictionBook>`
	if err := os.WriteFile(fb2NewPath, []byte(fb2New), 0o644); err != nil {
		t.Fatalf("write new fb2: %v", err)
	}

	newBook, err := app.ImportBook(fb2NewPath)
	if err != nil {
		t.Fatalf("ImportBook new: %v", err)
	}
	if newBook.CatalogTitle != "Новая Книга" {
		t.Fatalf("expected CatalogTitle 'Новая Книга', got %q", newBook.CatalogTitle)
	}
	if newBook.CatalogSequence != "Звёзды (#2)" {
		t.Fatalf("expected CatalogSequence 'Звёзды (#2)', got %q", newBook.CatalogSequence)
	}

	cf, err := catalog.LoadCatalog(appPaths.BooksDir)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	if len(cf.Books) != 2 {
		t.Fatalf("expected 2 books in library_catalog.json, got %d", len(cf.Books))
	}
}
