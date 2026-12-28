package parser

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/hyphen"
	"golang.org/x/text/encoding/charmap"
	textunicode "golang.org/x/text/encoding/unicode"
)

func makeSamplePNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestParseFB2_UTF8_Zip_Assets_And_Hyphens(t *testing.T) {
	coverBytes := makeSamplePNG(20, 30)
	coverB64 := base64.StdEncoding.EncodeToString(coverBytes)
	illBytes := makeSamplePNG(120, 80)
	illB64 := base64.StdEncoding.EncodeToString(illBytes)

	fb2XML := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
  <description>
    <title-info>
      <author><first-name>Лев</first-name><last-name>Толстой</last-name></author>
      <book-title>Война и мир</book-title>
      <sequence name="Русская классика" number="1"/>
      <coverpage><image l:href="#cover.png"/></coverpage>
    </title-info>
  </description>
  <body>
    <section>
      <title><p>Глава первая</p></title>
      <p>Первый абзац с <emphasis>выделением</emphasis> и переносом слова молоко.</p>
      <image l:href="#pic1.png"/>
    </section>
  </body>
  <binary id="cover.png" content-type="image/png">` + coverB64 + `</binary>
  <binary id="pic1.png" content-type="image/png">` + illB64 + `</binary>
</FictionBook>`

	tmp := t.TempDir()
	fb2Path := filepath.Join(tmp, "book.fb2")
	if err := os.WriteFile(fb2Path, []byte(fb2XML), 0o644); err != nil {
		t.Fatal(err)
	}

	parsed, err := ParseBookWithOptions(fb2Path, ParseOptions{BookID: 42})
	if err != nil {
		t.Fatalf("ParseBook(.fb2) failed: %v", err)
	}
	if parsed.Title != "Война и мир" {
		t.Errorf("got title %q, want %q", parsed.Title, "Война и мир")
	}
	if parsed.Author != "Лев Толстой" {
		t.Errorf("got author %q, want %q", parsed.Author, "Лев Толстой")
	}
	if parsed.Series != "Русская классика" || parsed.SeriesIndex != 1 {
		t.Errorf("got series %q #%d", parsed.Series, parsed.SeriesIndex)
	}
	if len(parsed.CoverBytes) != len(coverBytes) {
		t.Errorf("got cover len %d, want %d", len(parsed.CoverBytes), len(coverBytes))
	}
	if len(parsed.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1", len(parsed.Chapters))
	}
	ch := parsed.Chapters[0]
	if len(parsed.TOC) != 1 || parsed.TOC[0].Title != "Глава первая" || parsed.TOC[0].ChapterIdx != 0 {
		t.Errorf("unexpected TOC: %+v", parsed.TOC)
	}
	if !strings.Contains(ch.HTML, "<em>") || !strings.Contains(ch.HTML, "&shy;") {
		t.Errorf("expected <em> and &shy; in HTML, got: %s", ch.HTML)
	}
	if strings.Contains(ch.HTML, "data:image/") {
		t.Errorf("unexpected inline base64 image in HTML")
	}
	if !strings.Contains(ch.HTML, `src="/book-asset/42/asset_0001.png"`) {
		t.Errorf("expected /book-asset/42/asset_0001.png in HTML, got: %s", ch.HTML)
	}
	if !strings.Contains(ch.HTML, `width="120" height="80"`) {
		t.Errorf("expected image dimensions in HTML, got: %s", ch.HTML)
	}
	if _, ok := parsed.Assets["asset_0001.png"]; !ok {
		t.Errorf("expected asset_0001.png in parsed.Assets")
	}
	if strings.Contains(ch.PlainText, "&shy;") || strings.ContainsRune(ch.PlainText, hyphen.SoftHyphenRune) {
		t.Errorf("PlainText must not contain soft hyphens: %q", ch.PlainText)
	}
	if parsed.TotalChars <= 0 || ch.CharLength != parsed.TotalChars {
		t.Errorf("unexpected TotalChars=%d CharLength=%d", parsed.TotalChars, ch.CharLength)
	}

	// Test .fb2.zip + FileMD5
	zipPath := filepath.Join(tmp, "book.fb2.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("book.fb2")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(fb2XML))
	_ = zw.Close()
	_ = zf.Close()

	parsedZip, err := ParseBook(zipPath)
	if err != nil {
		t.Fatalf("ParseBook(.fb2.zip) failed: %v", err)
	}
	if parsedZip.Format != "fb2.zip" || parsedZip.Title != "Война и мир" {
		t.Errorf("unexpected zip result: %+v", parsedZip)
	}
	md5sum, err := FileMD5(zipPath)
	if err != nil || len(md5sum) != 32 {
		t.Errorf("unexpected FileMD5 result: %q (err=%v)", md5sum, err)
	}
}

func TestParseFB2_SplitsLongSection(t *testing.T) {
	var body strings.Builder
	body.WriteString("<title><p>Длинная глава</p></title>")
	para := "<p>Программирование на языке Го позволяет создавать надёжные и производительные приложения для чтения книг.</p>\n"
	for body.Len() < MaxChapterHTMLBytes*2+20000 {
		body.WriteString(para)
	}

	fb2XML := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description><title-info><book-title>Большая</book-title></title-info></description>
  <body><section>` + body.String() + `</section></body>
</FictionBook>`

	p := filepath.Join(t.TempDir(), "long.fb2")
	if err := os.WriteFile(p, []byte(fb2XML), 0o644); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseBook(p)
	if err != nil {
		t.Fatalf("ParseBook failed: %v", err)
	}
	if len(parsed.Chapters) < 2 {
		t.Fatalf("expected oversized FB2 section to split into >= 2 chapters, got %d", len(parsed.Chapters))
	}
	for i, ch := range parsed.Chapters {
		if len(ch.HTML) > MaxChapterHTMLBytes+8192 {
			t.Errorf("chapter[%d] too large: %d bytes", i, len(ch.HTML))
		}
		if !strings.HasPrefix(ch.HTML, "<section ") || !strings.HasSuffix(ch.HTML, "</section>") {
			t.Errorf("chapter[%d] has broken section wrapper", i)
		}
	}
	if len(parsed.TOC) != 1 || parsed.TOC[0].ChapterIdx != 0 {
		t.Errorf("expected TOC entry pointing to start of split section (0), got %+v", parsed.TOC)
	}
}

func TestParseFB2_Windows1251(t *testing.T) {
	utf8XML := `<?xml version="1.0" encoding="windows-1251"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Фёдор</first-name><last-name>Достоевский</last-name></author>
      <book-title>Идиот</book-title>
    </title-info>
  </description>
  <body>
    <section>
      <title><p>Часть I</p></title>
      <p>В конце ноября, в оттепель...</p>
    </section>
  </body>
</FictionBook>`

	encoded, err := charmap.Windows1251.NewEncoder().Bytes([]byte(utf8XML))
	if err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	p := filepath.Join(tmp, "win1251.fb2")
	if err := os.WriteFile(p, encoded, 0o644); err != nil {
		t.Fatal(err)
	}

	parsed, err := ParseBook(p)
	if err != nil {
		t.Fatalf("ParseBook(windows-1251) failed: %v", err)
	}
	if parsed.Title != "Идиот" {
		t.Errorf("got title %q, want Идиот", parsed.Title)
	}
	if parsed.Author != "Фёдор Достоевский" {
		t.Errorf("got author %q, want Фёдор Достоевский", parsed.Author)
	}
	if len(parsed.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1", len(parsed.Chapters))
	}
	if !strings.Contains(parsed.Chapters[0].PlainText, "В конце ноября, в оттепель...") {
		t.Errorf("expected decoded Cyrillic text in PlainText, got: %s", parsed.Chapters[0].PlainText)
	}
}

func TestParseEPUB_WithAssetsAndHyphens(t *testing.T) {
	tmp := t.TempDir()
	epubPath := filepath.Join(tmp, "sample.epub")

	f, err := os.Create(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)

	writeEntry := func(name string, content []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(content)
	}

	writeEntry("META-INF/container.xml", []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`))

	writeEntry("OEBPS/content.opf", []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Test EPUB</dc:title>
    <dc:creator>Test Author</dc:creator>
  </metadata>
  <manifest>
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="img1" href="images/fig.png" media-type="image/png"/>
  </manifest>
  <spine toc="ncx">
    <itemref idref="ch1"/>
  </spine>
</package>`))

	writeEntry("OEBPS/toc.ncx", []byte(`<?xml version="1.0" encoding="utf-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <navMap>
    <navPoint id="np1" playOrder="1">
      <navLabel><text>Chapter One</text></navLabel>
      <content src="ch1.xhtml"/>
    </navPoint>
  </navMap>
</ncx>`))

	writeEntry("OEBPS/images/fig.png", makeSamplePNG(64, 48))

	writeEntry("OEBPS/ch1.xhtml", []byte(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
  <head><script>alert(1)</script></head>
  <body><h1>Chapter One</h1><p>Hello EPUB и молоко.</p><img src="images/fig.png" alt="fig"/></body>
</html>`))

	_ = zw.Close()
	_ = f.Close()

	parsed, err := ParseBookWithOptions(epubPath, ParseOptions{BookID: 7})
	if err != nil {
		t.Fatalf("ParseBook(.epub) failed: %v", err)
	}
	if parsed.Title != "Test EPUB" || parsed.Author != "Test Author" {
		t.Errorf("unexpected metadata: %+v", parsed)
	}
	if len(parsed.TOC) != 1 || parsed.TOC[0].Title != "Chapter One" {
		t.Errorf("unexpected TOC: %+v", parsed.TOC)
	}
	if len(parsed.Chapters) != 1 {
		t.Fatalf("expected 1 chapter, got %d", len(parsed.Chapters))
	}
	ch := parsed.Chapters[0]
	if strings.Contains(ch.HTML, "<script>") {
		t.Errorf("expected <script> to be stripped")
	}
	if strings.Contains(ch.HTML, "data:image/") {
		t.Errorf("expected image moved out of data: URI")
	}
	if !strings.Contains(ch.HTML, `src="/book-asset/7/asset_0001.png"`) {
		t.Errorf("expected /book-asset/7/asset_0001.png in HTML, got: %s", ch.HTML)
	}
	if !strings.Contains(ch.HTML, "мо&shy;ло&shy;ко") {
		t.Errorf("expected Russian hyphenation in EPUB chapter HTML, got: %s", ch.HTML)
	}
	if strings.Contains(ch.PlainText, "&shy;") || strings.ContainsRune(ch.PlainText, hyphen.SoftHyphenRune) {
		t.Errorf("PlainText should not contain soft hyphens")
	}
	if _, ok := parsed.Assets["asset_0001.png"]; !ok {
		t.Errorf("expected asset_0001.png in parsed.Assets")
	}
}

func TestParseFB2_Footnotes(t *testing.T) {
	fb2XML := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
  <description><title-info><book-title>Сноски</book-title></title-info></description>
  <body>
    <section>
      <title><p>Текст</p></title>
      <p>Упоминание факта<a l:href="#n1" type="note">[1]</a> и ещё<a l:href="#n2" type="note">[2]</a>.</p>
    </section>
  </body>
  <body name="notes">
    <section id="n1">
      <title><p>1</p></title>
      <p>Первое пояснение к тексту.</p>
    </section>
    <section id="n2">
      <p id="p2">Второе пояснение.</p>
    </section>
  </body>
</FictionBook>`

	p := filepath.Join(t.TempDir(), "notes.fb2")
	if err := os.WriteFile(p, []byte(fb2XML), 0o644); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseBook(p)
	if err != nil {
		t.Fatalf("ParseBook failed: %v", err)
	}
	if !strings.Contains(parsed.Chapters[0].HTML, `data-note-id="n1"`) {
		t.Errorf("expected data-note-id=\"n1\" in chapter HTML: %s", parsed.Chapters[0].HTML)
	}
	n1, ok := parsed.Notes["n1"]
	if !ok || n1.Title != "1" || !strings.Contains(n1.Text, "Первое пояснение") {
		t.Errorf("unexpected note n1: %+v (ok=%v)", n1, ok)
	}
	if _, ok := parsed.Notes["n2"]; !ok {
		t.Errorf("expected note n2 in parsed.Notes")
	}
}

func TestParseFB2_NonStandardEncodingsAndBrokenHeaders(t *testing.T) {
	makeFB2 := func(declaredEncoding, title, bodyText string) string {
		decl := `<?xml version="1.0"?>`
		if declaredEncoding != "" {
			decl = `<?xml version="1.0" encoding="` + declaredEncoding + `"?>`
		}
		return decl + `
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Антон</first-name><last-name>Чехов</last-name></author>
      <book-title>` + title + `</book-title>
    </title-info>
  </description>
  <body>
    <section>
      <title><p>Глава 1</p></title>
      <p>` + bodyText + `</p>
    </section>
  </body>
</FictionBook>`
	}

	tmp := t.TempDir()
	cases := []struct {
		name     string
		encode   func(string) ([]byte, error)
		declared string
		title    string
		body     string
	}{
		{
			name:     "koi8-r",
			declared: "koi8-r",
			title:    "Вишнёвый сад",
			body:     "Старый дом в весеннем саду и яблони.",
			encode: func(s string) ([]byte, error) {
				return charmap.KOI8R.NewEncoder().Bytes([]byte(s))
			},
		},
		{
			name:     "cp866",
			declared: "cp866",
			title:    "Дама с собачкой",
			body:     "На набережной показалось новое лицо.",
			encode: func(s string) ([]byte, error) {
				return charmap.CodePage866.NewEncoder().Bytes([]byte(s))
			},
		},
		{
			name:     "iso-8859-5",
			declared: "iso-8859-5",
			title:    "Чайка",
			body:     "Озеро спокойно отражало вечернее небо.",
			encode: func(s string) ([]byte, error) {
				return charmap.ISO8859_5.NewEncoder().Bytes([]byte(s))
			},
		},
		{
			name:     "utf16-le-bom",
			declared: "utf-16",
			title:    "Палата №6",
			body:     "Во дворе стоит небольшой флигель.",
			encode: func(s string) ([]byte, error) {
				return textunicode.UTF16(textunicode.LittleEndian, textunicode.UseBOM).NewEncoder().Bytes([]byte(s))
			},
		},
		{
			name:     "utf16-be-nobom",
			declared: "utf-16",
			title:    "Три сестры",
			body:     "В Москву, в Москву, в Москву!",
			encode: func(s string) ([]byte, error) {
				return textunicode.UTF16(textunicode.BigEndian, textunicode.IgnoreBOM).NewEncoder().Bytes([]byte(s))
			},
		},
		{
			name:     "utf8-claiming-windows-1251",
			declared: "windows-1251",
			title:    "Каштанка",
			body:     "Молодая рыжая собака бегала взад и вперёд по тротуару.",
			encode: func(s string) ([]byte, error) {
				return []byte(s), nil // UTF-8 bytes despite windows-1251 header!
			},
		},
		{
			name:     "windows-1251-claiming-utf8",
			declared: "utf-8",
			title:    "Хамелеон",
			body:     "Через базарную площадь идёт полицейский надзиратель Очумелов.",
			encode: func(s string) ([]byte, error) {
				return charmap.Windows1251.NewEncoder().Bytes([]byte(s))
			},
		},
		{
			name:     "illegal-xml-control-chars",
			declared: "utf-8",
			title:    "Толстый и тонкий",
			body:     "На вокзале\x07 Николаевской\x1f железной дороги встретились два приятеля.",
			encode: func(s string) ([]byte, error) {
				return []byte(s), nil
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rawXML := makeFB2(tc.declared, tc.title, tc.body)
			encoded, err := tc.encode(rawXML)
			if err != nil {
				t.Fatalf("encode failed: %v", err)
			}
			p := filepath.Join(tmp, tc.name+".fb2")
			if err := os.WriteFile(p, encoded, 0o644); err != nil {
				t.Fatal(err)
			}
			parsed, err := ParseBook(p)
			if err != nil {
				t.Fatalf("ParseBook(%s) failed: %v", tc.name, err)
			}
			if parsed.Title != tc.title {
				t.Errorf("got title %q, want %q", parsed.Title, tc.title)
			}
			if parsed.Author != "Антон Чехов" {
				t.Errorf("got author %q, want Антон Чехов", parsed.Author)
			}
			expectedSub := strings.ReplaceAll(strings.ReplaceAll(tc.body, "\x07", ""), "\x1f", "")
			if len(parsed.Chapters) == 0 || !strings.Contains(parsed.Chapters[0].PlainText, expectedSub) {
				t.Errorf("expected %q in PlainText, got %d chapters", expectedSub, len(parsed.Chapters))
			}
		})
	}
}

func TestParseEPUB_SelfClosingRawTextTagsAndSequence(t *testing.T) {
	tmp := t.TempDir()
	epubPath := filepath.Join(tmp, "fb2epub.epub")

	f, err := os.Create(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	writeEntry := func(name string, content []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(content)
	}

	writeEntry("META-INF/container.xml", []byte(`<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`))

	writeEntry("OPS/content.opf", []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Книга с self-closing title</dc:title>
    <dc:creator>Тест Автор</dc:creator>
    <meta name="FB2.book-info.sequence" content="Мой Цикл; number=7"/>
  </metadata>
  <manifest>
    <item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="ch1"/></spine>
</package>`))

	var body strings.Builder
	for i := 0; i < 1600; i++ {
		body.WriteString("<p class=\"p1\">Длинный абзац текста на русском языке с переносом слова программирование и молоко для проверки разбивки.</p>")
	}
	writeEntry("OPS/ch1.xhtml", []byte(`<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><title/><link rel="stylesheet" href="style.css" type="text/css"/></head>
<body><span id="id1"><div class="title1"><p>Глава 14</p></div>`+body.String()+`</span></body>
</html>`))

	_ = zw.Close()
	_ = f.Close()

	parsed, err := ParseBook(epubPath)
	if err != nil {
		t.Fatalf("ParseBook(.epub) failed: %v", err)
	}
	if parsed.Series != "Мой Цикл" || parsed.SeriesIndex != 7 {
		t.Errorf("expected series Мой Цикл #7, got %q #%d", parsed.Series, parsed.SeriesIndex)
	}
	if len(parsed.Chapters) < 2 {
		t.Fatalf("expected wrapped span chapter to split into >= 2 chapters, got %d (totalChars=%d)", len(parsed.Chapters), parsed.TotalChars)
	}
	if !strings.Contains(parsed.Chapters[0].PlainText, "Глава 14") || !strings.Contains(parsed.Chapters[0].HTML, "&shy;") {
		t.Errorf("unexpected chapter 0 content after <title/> fix: len=%d", len(parsed.Chapters[0].PlainText))
	}
}

func TestParseFB2_HeavyOmnibusStress(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description><title-info><author><first-name>Максим</first-name><last-name>Тестов</last-name></author><book-title>Омнибус 1-6</book-title><sequence name="Огромный цикл" number="1"/></title-info></description>
  <body>`)

	para := `<p>Это длинный абзац художественного текста для нагрузочной проверки тяжёлого омнибуса, переносов слов и поглавной разбивки секций.</p>`
	for vol := 1; vol <= 6; vol++ {
		sb.WriteString(`<section><title><p>Том ` + string(rune('0'+vol)) + `</p></title>`)
		for ch := 1; ch <= 8; ch++ {
			sb.WriteString(`<section><title><p>Глава</p></title>`)
			for p := 0; p < 120; p++ {
				sb.WriteString(para)
			}
			sb.WriteString(`</section>`)
		}
		sb.WriteString(`</section>`)
	}
	sb.WriteString(`</body></FictionBook>`)

	p := filepath.Join(t.TempDir(), "omnibus.fb2")
	if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	parsed, err := ParseBook(p)
	if err != nil {
		t.Fatalf("ParseBook(omnibus) failed: %v", err)
	}
	if len(parsed.Chapters) < 48 {
		t.Fatalf("expected >= 48 chapters in omnibus, got %d", len(parsed.Chapters))
	}
	if parsed.TotalChars < 500000 {
		t.Fatalf("expected large omnibus TotalChars, got %d", parsed.TotalChars)
	}
	for i, ch := range parsed.Chapters {
		if len(ch.HTML) > MaxChapterHTMLBytes+16*1024 {
			t.Fatalf("chapter[%d] exceeded split limit: %d", i, len(ch.HTML))
		}
	}
}

func TestFileHashes_MatchesSeparateHelpers(t *testing.T) {
	tmp := t.TempDir()
	goldenPath := filepath.Join(tmp, "golden.fb2.zip")

	zf, err := os.Create(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("golden.fb2")
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.Repeat("Тестовый текст для проверки однопроходного хеширования SHA-256 и MD5.\n", 2048)
	if _, err := w.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	wantSHA, err := FileSHA256(goldenPath)
	if err != nil {
		t.Fatalf("FileSHA256 failed: %v", err)
	}
	wantMD5, err := FileMD5(goldenPath)
	if err != nil {
		t.Fatalf("FileMD5 failed: %v", err)
	}

	gotSHA, gotMD5, err := FileHashes(goldenPath)
	if err != nil {
		t.Fatalf("FileHashes failed: %v", err)
	}
	if gotSHA != wantSHA {
		t.Errorf("SHA-256 mismatch: got %q, want %q", gotSHA, wantSHA)
	}
	if gotMD5 != wantMD5 {
		t.Errorf("MD5 mismatch: got %q, want %q", gotMD5, wantMD5)
	}

	if _, _, err := FileHashes(filepath.Join(tmp, "missing.fb2")); err == nil {
		t.Errorf("expected error for missing file")
	}
}

func TestQA1_EPUBPercentEncodedPathsAndDecimalSeriesIndex(t *testing.T) {
	tmp := t.TempDir()
	epubPath := filepath.Join(tmp, "encoded.epub")

	zf, err := os.Create(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	writeEntry := func(name, content string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	writeEntry("mimetype", "application/epub+zip")
	writeEntry("META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS\content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`)
	writeEntry("OEBPS/content.opf", `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Кодированный том</dc:title>
    <dc:creator>Тест Автор</dc:creator>
    <meta name="calibre:series" content="Цикл Тест"/>
    <meta name="calibre:series_index" content="2.0"/>
    <meta name="cover" content="cov"/>
  </metadata>
  <manifest>
    <item id="ch1" href="Глава%201.xhtml" media-type="application/xhtml+xml"/>
    <item id="ncx" href="toc%20file.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="nav-other" href="other.xhtml" media-type="application/xhtml+xml" properties="nav-custom"/>
    <item id="cov" href="cover%20art.jpg" media-type="image/jpeg"/>
  </manifest>
  <spine toc="ncx">
    <itemref idref="ch1"/>
  </spine>
</package>`)
	writeEntry("OEBPS/Глава 1.xhtml", `<html><body><h1>Начало</h1><p>Проверка percent-encoded пути главы и кириллицы внутри EPUB-контейнера.</p></body></html>`)
	writeEntry("OEBPS/toc file.ncx", `<?xml version="1.0" encoding="UTF-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <navMap>
    <navPoint id="p1" playOrder="1">
      <navLabel><text>Первая глава</text></navLabel>
      <content src="глава%201.xhtml"/>
    </navPoint>
  </navMap>
</ncx>`)
	writeEntry("OEBPS/cover art.jpg", "\xff\xd8\xff\xe0dummyjpeg")

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	parsed, err := ParseBook(epubPath)
	if err != nil {
		t.Fatalf("ParseBook(encoded.epub) failed: %v", err)
	}
	if parsed.Series != "Цикл Тест" || parsed.SeriesIndex != 2 {
		t.Errorf("Series/SeriesIndex = %q/#%d, want Цикл Тест/#2", parsed.Series, parsed.SeriesIndex)
	}
	if len(parsed.CoverBytes) == 0 {
		t.Errorf("expected percent-encoded cover art.jpg to be extracted")
	}
	if len(parsed.Chapters) != 1 {
		t.Fatalf("expected 1 chapter from percent-encoded path, got %d", len(parsed.Chapters))
	}
	if len(parsed.TOC) != 1 || parsed.TOC[0].Title != "Первая глава" {
		t.Errorf("unexpected TOC: %+v", parsed.TOC)
	}
}

func TestQA1_FB2DecimalSeriesIndex(t *testing.T) {
	xml := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook>
  <description><title-info>
    <author><first-name>Иван</first-name><last-name>Петров</last-name></author>
    <book-title>Серийная книга</book-title>
    <sequence name="Хроники" number="3.0"/>
  </title-info></description>
  <body><section><title><p>Глава 1</p></title><p>Текст главы.</p></section></body>
</FictionBook>`
	parsed, err := parseFB2Bytes([]byte(xml), "fallback", ParseOptions{})
	if err != nil {
		t.Fatalf("parseFB2Bytes failed: %v", err)
	}
	if parsed.Series != "Хроники" || parsed.SeriesIndex != 3 {
		t.Errorf("Series/SeriesIndex = %q/#%d, want Хроники/#3", parsed.Series, parsed.SeriesIndex)
	}
}
