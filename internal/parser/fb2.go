package parser

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"MyRreader/internal/hyphen"
	"MyRreader/internal/media"
	"MyRreader/internal/models"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/ianaindex"
	textunicode "golang.org/x/text/encoding/unicode"
)

func parseFB2Zip(filePath string, opts ParseOptions) (*ParsedBook, error) {
	r, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open fb2.zip: %w", err)
	}
	defer r.Close()

	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(f.Name), ".fb2") {
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("open fb2 entry: %w", err)
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("read fb2 entry: %w", err)
			}
			book, err := parseFB2Bytes(data, strings.TrimSuffix(filepath.Base(f.Name), filepath.Ext(f.Name)), opts)
			if err != nil {
				return nil, err
			}
			book.Format = "fb2.zip"
			return book, nil
		}
	}
	return nil, fmt.Errorf("no .fb2 file found inside %s", filepath.Base(filePath))
}

func parseFB2File(filePath string, opts ParseOptions) (*ParsedBook, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read fb2: %w", err)
	}
	fallbackTitle := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	book, err := parseFB2Bytes(data, fallbackTitle, opts)
	if err != nil {
		return nil, err
	}
	book.Format = "fb2"
	return book, nil
}

type fb2Binary struct {
	ContentType string
	Data        []byte
}

type fb2Block struct {
	HTML      string
	PlainText string
	IsTitle   bool
	SourceID  string
}

type fb2TOCAnchor struct {
	Title string
	Level int
}

type fb2Section struct {
	SourceID  string
	Title     string
	TOCLevel  int
	HasTOC    bool
	IsNotes   bool
	Blocks    []fb2Block
	ExtraTOCs []fb2TOCAnchor // merged title-only parent sections
}

const fb2ImgPlaceholderPrefix = "[[FB2IMG:"
const fb2ImgPlaceholderSuffix = "]]"

func parseFB2Bytes(data []byte, fallbackTitle string, opts ParseOptions) (*ParsedBook, error) {
	data = prepareFB2XMLBytes(data)

	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity
	decoder.CharsetReader = fb2CharsetReader

	book := &ParsedBook{
		Format: "fb2",
		Assets: make(map[string]Asset),
		Notes:  make(map[string]models.FootnoteContent),
	}
	binaries := make(map[string]fb2Binary)

	var (
		inDescription bool
		inTitleInfo   bool
		inAuthor      bool
		inCoverpage   bool
		bodyCount     int

		authorFirst  string
		authorMiddle string
		authorLast   string
		authorNick   string
		authors      []string
		genres       []string
		coverID      string

		rawSections []fb2Section
	)

	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse fb2 xml: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)

			if name == "binary" {
				id := attrValue(t.Attr, "id")
				ct := attrValue(t.Attr, "content-type")
				var raw string
				if err := decoder.DecodeElement(&raw, &t); err == nil && id != "" {
					cleaned := strings.Map(func(r rune) rune {
						if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
							return -1
						}
						return r
					}, raw)
					if decoded, decErr := base64.StdEncoding.DecodeString(cleaned); decErr == nil {
						binaries[id] = fb2Binary{ContentType: ct, Data: decoded}
					} else if decoded, decErr := base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "=")); decErr == nil {
						binaries[id] = fb2Binary{ContentType: ct, Data: decoded}
					}
				}
				continue
			}

			if name == "description" {
				inDescription = true
				continue
			}
			if inDescription {
				switch name {
				case "title-info":
					inTitleInfo = true
				case "author":
					if inTitleInfo {
						inAuthor = true
						authorFirst, authorMiddle, authorLast, authorNick = "", "", "", ""
					}
				case "book-title":
					if inTitleInfo {
						var val string
						if err := decoder.DecodeElement(&val, &t); err == nil && book.Title == "" {
							book.Title = strings.TrimSpace(val)
						}
					}
				case "first-name":
					if inAuthor {
						var val string
						if err := decoder.DecodeElement(&val, &t); err == nil {
							authorFirst = strings.TrimSpace(val)
						}
					}
				case "middle-name":
					if inAuthor {
						var val string
						if err := decoder.DecodeElement(&val, &t); err == nil {
							authorMiddle = strings.TrimSpace(val)
						}
					}
				case "last-name":
					if inAuthor {
						var val string
						if err := decoder.DecodeElement(&val, &t); err == nil {
							authorLast = strings.TrimSpace(val)
						}
					}
				case "nickname":
					if inAuthor {
						var val string
						if err := decoder.DecodeElement(&val, &t); err == nil {
							authorNick = strings.TrimSpace(val)
						}
					}
				case "genre":
					if inTitleInfo {
						var val string
						if err := decoder.DecodeElement(&val, &t); err == nil {
							g := strings.Join(strings.Fields(strings.TrimSpace(val)), " ")
							if g != "" {
								genres = append(genres, g)
							}
						}
					}
				case "lang":
					if inTitleInfo && book.Lang == "" {
						var val string
						if err := decoder.DecodeElement(&val, &t); err == nil {
							book.Lang = strings.Join(strings.Fields(strings.TrimSpace(val)), " ")
						}
					}
				case "annotation":
					if inTitleInfo && book.Annotation == "" {
						var rawAnn string
						if err := decoder.DecodeElement(&rawAnn, &t); err == nil {
							book.Annotation = strings.Join(strings.Fields(stripXMLTagsSimple(rawAnn)), " ")
						}
					}
				case "sequence":
					if inTitleInfo && book.Series == "" {
						book.Series = strings.TrimSpace(attrValue(t.Attr, "name"))
						if numStr := attrValue(t.Attr, "number"); numStr != "" {
							if n := parseSeriesIndex(numStr); n > 0 {
								book.SeriesIndex = n
							}
						}
					}
				case "coverpage":
					if inTitleInfo {
						inCoverpage = true
					}
				case "image":
					if inCoverpage && coverID == "" {
						href := attrValue(t.Attr, "href")
						coverID = strings.TrimPrefix(href, "#")
					}
				}
				continue
			}

			if name == "body" {
				bodyCount++
				bodyName := strings.ToLower(strings.TrimSpace(attrValue(t.Attr, "name")))
				isNotes := bodyCount > 1 || bodyName == "notes"
				beforeSecCount := len(rawSections)
				if err := parseFB2Container(decoder, "body", -1, isNotes, &rawSections, attrValue(t.Attr, "id")); err != nil {
					return nil, err
				}
				if !isNotes {
					added := len(rawSections) - beforeSecCount
					if added > 0 {
						book.SectionsCount += added
					}
					if book.Excerpt == "" {
						book.Excerpt = extractExcerptFromSections(rawSections[beforeSecCount:], 800)
					}
				}
			}

		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if name == "description" {
				inDescription = false
				continue
			}
			if inDescription {
				switch name {
				case "title-info":
					inTitleInfo = false
				case "author":
					if inAuthor {
						inAuthor = false
						full := joinNonEmpty(" ", authorFirst, authorMiddle, authorLast)
						if full == "" {
							full = authorNick
						}
						if full != "" {
							authors = append(authors, full)
						}
					}
				case "coverpage":
					inCoverpage = false
				}
			}
		}
	}

	if book.Title == "" {
		book.Title = fallbackTitle
	}
	book.Author = strings.Join(authors, ", ")
	if book.Author == "" {
		book.Author = "Неизвестный автор"
	}
	book.Genres = genres

	if coverID != "" {
		if bin, ok := binaries[coverID]; ok && len(bin.Data) > 0 {
			book.CoverBytes = bin.Data
			book.CoverExt = extFromContentType(bin.ContentType, coverID)
		}
	}

	// Merge title-only parent sections (e.g. "Part I" immediately followed by "Chapter 1")
	merged := mergeTitleOnlySections(rawSections)

	// Convert sections into normalized []Chapter (splitting > MaxChapterHTMLBytes)
	buildFB2Chapters(book, merged)

	// Resolve deferred FB2 image placeholders now that all <binary> elements are loaded
	resolveFB2Images(book, binaries, opts.BookID)

	return book, nil
}

func parseFB2Container(decoder *xml.Decoder, endTag string, level int, isNotes bool, out *[]fb2Section, secID string) error {
	cur := &fb2Section{
		SourceID: secID,
		TOCLevel: max(0, level),
		IsNotes:  isNotes,
	}
	if level >= 0 && secID != "" {
		// Preserve section id anchor inside the section content for intra-book links
		cur.Blocks = append(cur.Blocks, fb2Block{
			HTML: fmt.Sprintf(`<span class="fb2-anchor" id="%s"></span>`, html.EscapeString(secID)),
		})
	}

	flushCurrent := func(isTrailing bool) {
		if len(cur.Blocks) == 0 {
			return
		}
		if isTrailing {
			cur.HasTOC = false
		}
		*out = append(*out, *cur)
		cur = &fb2Section{
			TOCLevel: max(0, level),
			IsNotes:  isNotes,
		}
	}

	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			flushCurrent(false)
			return nil
		}
		if err != nil {
			return fmt.Errorf("parse fb2 %s: %w", endTag, err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if name == "section" {
				flushCurrent(false)
				childID := attrValue(t.Attr, "id")
				if err := parseFB2Container(decoder, "section", level+1, isNotes, out, childID); err != nil {
					return err
				}
				continue
			}

			if name == "title" {
				blk, titleText, err := parseFB2TitleElement(decoder, level)
				if err != nil {
					return err
				}
				if cur.Title == "" && titleText != "" {
					cur.Title = titleText
					if level >= 0 {
						cur.HasTOC = true
					}
				}
				if blk.HTML != "" {
					cur.Blocks = append(cur.Blocks, blk)
				}
				continue
			}

			blk, err := parseFB2BlockElement(decoder, t)
			if err != nil {
				return err
			}
			if blk.HTML != "" || blk.PlainText != "" {
				cur.Blocks = append(cur.Blocks, blk)
			}

		case xml.EndElement:
			if strings.EqualFold(t.Name.Local, endTag) {
				flushCurrent(false)
				return nil
			}

		case xml.CharData:
			txt := strings.TrimSpace(string(t))
			if txt != "" {
				clean := strings.ReplaceAll(txt, string(hyphen.SoftHyphenRune), "")
				hyph := html.EscapeString(hyphen.HyphenateSoft(clean))
				hyph = strings.ReplaceAll(hyph, string(hyphen.SoftHyphenRune), hyphen.SoftHyphenEntity)
				cur.Blocks = append(cur.Blocks, fb2Block{
					HTML:      "<p>" + hyph + "</p>",
					PlainText: clean,
				})
			}
		}
	}
}

func parseFB2TitleElement(decoder *xml.Decoder, level int) (fb2Block, string, error) {
	hLevel := level + 1
	if hLevel < 1 {
		hLevel = 1
	}
	if hLevel > 4 {
		hLevel = 4
	}

	var htmlBuf, plainBuf, titleTextBuf strings.Builder
	fmt.Fprintf(&htmlBuf, `<h%d class="fb2-title">`, hLevel)

	depth := 1
	needSpace := false
	for depth > 0 {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fb2Block{}, "", fmt.Errorf("parse fb2 title: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			name := strings.ToLower(t.Name.Local)
			if name == "p" || name == "v" {
				if titleTextBuf.Len() > 0 {
					needSpace = true
				}
			} else if name == "empty-line" {
				htmlBuf.WriteString("<br/>")
			} else if tag, ok := fb2InlineOpenTag(t); ok {
				htmlBuf.WriteString(tag)
			}
		case xml.EndElement:
			depth--
			if depth == 0 {
				break
			}
			name := strings.ToLower(t.Name.Local)
			if name == "p" || name == "v" {
				if needSpace {
					htmlBuf.WriteString(" ")
					plainBuf.WriteString(" ")
				}
				needSpace = true
			} else if tag, ok := fb2InlineCloseTag(name); ok {
				htmlBuf.WriteString(tag)
			}
		case xml.CharData:
			raw := strings.ReplaceAll(string(t), string(hyphen.SoftHyphenRune), "")
			if needSpace && strings.TrimSpace(raw) != "" && titleTextBuf.Len() > 0 {
				htmlBuf.WriteString(" ")
				plainBuf.WriteString(" ")
				titleTextBuf.WriteString(" ")
				needSpace = false
			}
			titleTextBuf.WriteString(raw)
			plainBuf.WriteString(raw)
			hyph := html.EscapeString(hyphen.HyphenateSoft(raw))
			hyph = strings.ReplaceAll(hyph, string(hyphen.SoftHyphenRune), hyphen.SoftHyphenEntity)
			htmlBuf.WriteString(hyph)
		}
	}

	fmt.Fprintf(&htmlBuf, `</h%d>`, hLevel)
	heading := strings.TrimSpace(joinWhitespace(titleTextBuf.String()))
	if heading == "" {
		return fb2Block{}, "", nil
	}
	return fb2Block{
		HTML:      htmlBuf.String(),
		PlainText: plainBuf.String(),
		IsTitle:   true,
	}, heading, nil
}

func parseFB2BlockElement(decoder *xml.Decoder, start xml.StartElement) (fb2Block, error) {
	var htmlBuf, plainBuf strings.Builder
	var stack []string
	codeDepth := 0

	emitOpen := func(el xml.StartElement) {
		name := strings.ToLower(el.Name.Local)
		idAttr := ""
		if id := attrValue(el.Attr, "id"); id != "" {
			idAttr = fmt.Sprintf(` id="%s"`, html.EscapeString(id))
		}
		switch name {
		case "p":
			fmt.Fprintf(&htmlBuf, `<p%s>`, idAttr)
		case "subtitle":
			fmt.Fprintf(&htmlBuf, `<h4 class="fb2-subtitle"%s>`, idAttr)
		case "empty-line":
			htmlBuf.WriteString(`<div class="fb2-empty-line"></div>`)
		case "epigraph":
			fmt.Fprintf(&htmlBuf, `<blockquote class="fb2-epigraph"%s>`, idAttr)
		case "cite":
			fmt.Fprintf(&htmlBuf, `<blockquote class="fb2-cite"%s>`, idAttr)
		case "poem":
			fmt.Fprintf(&htmlBuf, `<div class="fb2-poem"%s>`, idAttr)
		case "stanza":
			htmlBuf.WriteString(`<div class="fb2-stanza">`)
		case "v":
			fmt.Fprintf(&htmlBuf, `<div class="fb2-verse"%s>`, idAttr)
		case "text-author":
			fmt.Fprintf(&htmlBuf, `<p class="fb2-text-author"%s>`, idAttr)
		case "annotation":
			fmt.Fprintf(&htmlBuf, `<div class="fb2-annotation"%s>`, idAttr)
		case "table":
			fmt.Fprintf(&htmlBuf, `<table class="fb2-table"%s>`, idAttr)
		case "tr":
			htmlBuf.WriteString(`<tr>`)
		case "td":
			htmlBuf.WriteString(`<td>`)
		case "th":
			htmlBuf.WriteString(`<th>`)
		case "image":
			href := strings.TrimPrefix(attrValue(el.Attr, "href"), "#")
			if href != "" {
				htmlBuf.WriteString(fb2ImgPlaceholderPrefix + href + fb2ImgPlaceholderSuffix)
			}
		case "code":
			codeDepth++
			htmlBuf.WriteString(`<code>`)
		default:
			if tag, ok := fb2InlineOpenTag(el); ok {
				htmlBuf.WriteString(tag)
			}
		}
		stack = append(stack, name)
	}

	emitClose := func(name string) {
		switch name {
		case "p", "text-author":
			htmlBuf.WriteString(`</p>`)
		case "subtitle":
			htmlBuf.WriteString(`</h4>`)
		case "epigraph", "cite":
			htmlBuf.WriteString(`</blockquote>`)
		case "poem", "stanza", "v", "annotation":
			htmlBuf.WriteString(`</div>`)
		case "table":
			htmlBuf.WriteString(`</table>`)
		case "tr":
			htmlBuf.WriteString(`</tr>`)
		case "td":
			htmlBuf.WriteString(`</td>`)
		case "th":
			htmlBuf.WriteString(`</th>`)
		case "code":
			if codeDepth > 0 {
				codeDepth--
			}
			htmlBuf.WriteString(`</code>`)
		default:
			if tag, ok := fb2InlineCloseTag(name); ok {
				htmlBuf.WriteString(tag)
			}
		}
	}

	emitOpen(start)
	for len(stack) > 0 {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fb2Block{}, fmt.Errorf("parse fb2 block: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			emitOpen(t)
		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				emitClose(top)
			} else {
				emitClose(name)
			}
		case xml.CharData:
			raw := strings.ReplaceAll(string(t), string(hyphen.SoftHyphenRune), "")
			plainBuf.WriteString(raw)
			if codeDepth > 0 {
				htmlBuf.WriteString(html.EscapeString(raw))
			} else {
				hyph := html.EscapeString(hyphen.HyphenateSoft(raw))
				hyph = strings.ReplaceAll(hyph, string(hyphen.SoftHyphenRune), hyphen.SoftHyphenEntity)
				htmlBuf.WriteString(hyph)
			}
		}
	}

	return fb2Block{
		HTML:      htmlBuf.String(),
		PlainText: plainBuf.String(),
		SourceID:  attrValue(start.Attr, "id"),
	}, nil
}

func fb2InlineOpenTag(el xml.StartElement) (string, bool) {
	name := strings.ToLower(el.Name.Local)
	switch name {
	case "emphasis":
		return "<em>", true
	case "strong":
		return "<strong>", true
	case "strikethrough":
		return "<del>", true
	case "sub":
		return "<sub>", true
	case "sup":
		return "<sup>", true
	case "a":
		href := attrValue(el.Attr, "href")
		if strings.HasPrefix(href, "#") {
			noteID := strings.TrimPrefix(href, "#")
			return fmt.Sprintf(`<a class="fb2-note-link" href="%s" data-note-id="%s">`, html.EscapeString(href), html.EscapeString(noteID)), true
		}
		return `<span class="fb2-link">`, true
	default:
		return "", false
	}
}

func fb2InlineCloseTag(name string) (string, bool) {
	switch name {
	case "emphasis":
		return "</em>", true
	case "strong":
		return "</strong>", true
	case "strikethrough":
		return "</del>", true
	case "sub":
		return "</sub>", true
	case "sup":
		return "</sup>", true
	case "a":
		return "</a>", true
	default:
		return "", false
	}
}

func mergeTitleOnlySections(raw []fb2Section) []fb2Section {
	if len(raw) == 0 {
		return nil
	}
	out := make([]fb2Section, 0, len(raw))
	var pending []fb2Section
	for _, sec := range raw {
		if isTitleOnlySection(sec) {
			pending = append(pending, sec)
			continue
		}
		if len(pending) > 0 {
			var prefixBlocks []fb2Block
			var extraTOCs []fb2TOCAnchor
			for _, p := range pending {
				if p.HasTOC && p.Title != "" {
					extraTOCs = append(extraTOCs, fb2TOCAnchor{Title: p.Title, Level: p.TOCLevel})
				}
				prefixBlocks = append(prefixBlocks, p.Blocks...)
			}
			sec.Blocks = append(prefixBlocks, sec.Blocks...)
			sec.ExtraTOCs = append(extraTOCs, sec.ExtraTOCs...)
			pending = nil
		}
		out = append(out, sec)
	}
	// If book ends with title-only sections, preserve them as-is.
	out = append(out, pending...)
	return out
}

func isTitleOnlySection(sec fb2Section) bool {
	hasContent := false
	for _, b := range sec.Blocks {
		if !b.IsTitle && strings.TrimSpace(b.PlainText) != "" {
			hasContent = true
			break
		}
		if strings.Contains(b.HTML, fb2ImgPlaceholderPrefix) {
			hasContent = true
			break
		}
	}
	return !hasContent && sec.Title != ""
}

func buildFB2Chapters(book *ParsedBook, sections []fb2Section) {
	for _, sec := range sections {
		if len(sec.Blocks) == 0 {
			continue
		}
		firstChIdx := len(book.Chapters)
		firstChID := fmt.Sprintf("ch-%d", firstChIdx)

		for _, extra := range sec.ExtraTOCs {
			book.TOC = append(book.TOC, models.TOCItem{
				ID:         firstChID,
				Title:      extra.Title,
				Level:      extra.Level,
				ChapterIdx: firstChIdx,
			})
		}
		if sec.HasTOC && sec.Title != "" {
			book.TOC = append(book.TOC, models.TOCItem{
				ID:         firstChID,
				Title:      sec.Title,
				Level:      sec.TOCLevel,
				ChapterIdx: firstChIdx,
			})
		}

		baseTitle := sec.Title
		if baseTitle == "" {
			if sec.IsNotes {
				baseTitle = "Примечания"
			} else if firstChIdx == 0 {
				baseTitle = book.Title
			} else {
				baseTitle = fmt.Sprintf("Раздел %d", firstChIdx+1)
			}
		}

		var curHTML, curPlain strings.Builder
		blockCount := 0
		onlyTitlesSoFar := true
		chunkIdx := 0

		flushChunk := func() {
			if curHTML.Len() == 0 {
				return
			}
			idx := len(book.Chapters)
			id := fmt.Sprintf("ch-%d", idx)
			title := baseTitle
			if chunkIdx > 0 {
				title = fmt.Sprintf("%s (ч. %d)", baseTitle, chunkIdx+1)
			}
			secClass := "fb2-section"
			if sec.IsNotes {
				secClass = "fb2-section fb2-notes"
			}
			wrapped := fmt.Sprintf(`<section class="%s" id="%s" data-chapter-idx="%d">%s</section>`,
				secClass, id, idx, curHTML.String())
			book.Chapters = append(book.Chapters, Chapter{
				Index:     idx,
				ID:        id,
				Title:     title,
				HTML:      wrapped,
				PlainText: curPlain.String(),
			})
			curHTML.Reset()
			curPlain.Reset()
			blockCount = 0
			onlyTitlesSoFar = true
			chunkIdx++
		}

		for _, blk := range sec.Blocks {
			if blockCount > 0 && !onlyTitlesSoFar && curHTML.Len()+len(blk.HTML) > MaxChapterHTMLBytes {
				flushChunk()
			}
			curHTML.WriteString(blk.HTML)
			curPlain.WriteString(blk.PlainText)
			blockCount++
			if !blk.IsTitle && strings.TrimSpace(blk.PlainText) != "" {
				onlyTitlesSoFar = false
			}
		}
		flushChunk()

		if sec.IsNotes {
			registerFB2Footnotes(book, sec)
		}
	}
}

func registerFB2Footnotes(book *ParsedBook, sec fb2Section) {
	if book.Notes == nil {
		book.Notes = make(map[string]models.FootnoteContent)
	}
	var noteHTML, noteText strings.Builder
	for _, blk := range sec.Blocks {
		if blk.SourceID != "" {
			if _, exists := book.Notes[blk.SourceID]; !exists && strings.TrimSpace(blk.PlainText) != "" {
				book.Notes[blk.SourceID] = models.FootnoteContent{
					ID:    blk.SourceID,
					Title: sec.Title,
					HTML:  blk.HTML,
					Text:  strings.TrimSpace(blk.PlainText),
				}
			}
		}
		if blk.IsTitle || strings.HasPrefix(blk.HTML, `<span class="fb2-anchor"`) {
			continue
		}
		noteHTML.WriteString(blk.HTML)
		if noteText.Len() > 0 && strings.TrimSpace(blk.PlainText) != "" {
			noteText.WriteString("\n")
		}
		noteText.WriteString(strings.TrimSpace(blk.PlainText))
	}
	if sec.SourceID != "" && (noteHTML.Len() > 0 || sec.Title != "") {
		book.Notes[sec.SourceID] = models.FootnoteContent{
			ID:    sec.SourceID,
			Title: sec.Title,
			HTML:  noteHTML.String(),
			Text:  strings.TrimSpace(noteText.String()),
		}
	}
}

func resolveFB2Images(book *ParsedBook, binaries map[string]fb2Binary, bookID int64) {
	refToAssetID := make(map[string]string)
	assetSeq := 0

	getOrCreateTag := func(href string) string {
		if tag, ok := refToAssetID[href]; ok {
			return tag
		}
		bin, ok := binaries[href]
		if !ok || len(bin.Data) == 0 {
			return ""
		}
		assetSeq++
		ext := extFromContentType(bin.ContentType, href)
		assetID := makeAssetID(assetSeq, ext)
		ct := bin.ContentType
		if ct == "" {
			ct = guessImageMime(assetID)
		}
		book.Assets[assetID] = Asset{
			ID:          assetID,
			ContentType: ct,
			Data:        bin.Data,
		}
		dimAttrs := ""
		if w, h, ok := media.ImageDimensions(bin.Data); ok {
			dimAttrs = fmt.Sprintf(` width="%d" height="%d"`, w, h)
		}
		imgTag := fmt.Sprintf(`<figure class="fb2-image"><img src="%s"%s alt="" loading="lazy"/></figure>`,
			html.EscapeString(assetURL(bookID, assetID)), dimAttrs)
		refToAssetID[href] = imgTag
		return imgTag
	}

	replacePlaceholders := func(h string) string {
		if !strings.Contains(h, fb2ImgPlaceholderPrefix) {
			return h
		}
		var out strings.Builder
		out.Grow(len(h))
		rest := h
		for {
			start := strings.Index(rest, fb2ImgPlaceholderPrefix)
			if start < 0 {
				out.WriteString(rest)
				break
			}
			out.WriteString(rest[:start])
			after := rest[start+len(fb2ImgPlaceholderPrefix):]
			end := strings.Index(after, fb2ImgPlaceholderSuffix)
			if end < 0 {
				out.WriteString(rest[start:])
				break
			}
			href := after[:end]
			out.WriteString(getOrCreateTag(href))
			rest = after[end+len(fb2ImgPlaceholderSuffix):]
		}
		return out.String()
	}

	for i := range book.Chapters {
		book.Chapters[i].HTML = replacePlaceholders(book.Chapters[i].HTML)
	}
	for id, note := range book.Notes {
		updated := replacePlaceholders(note.HTML)
		if updated != note.HTML {
			note.HTML = updated
			book.Notes[id] = note
		}
	}
}

func joinWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var (
	reFB2XMLDeclEncoding = regexp.MustCompile(`(?is)(<\?xml\b[^>]*?\bencoding\s*=\s*["'])([^"']+)(["'][^>]*\?>)`)
)

func prepareFB2XMLBytes(data []byte) []byte {
	if len(data) == 0 {
		return data
	}

	// 1. Detect and transcode UTF-16 (LE/BE, with or without BOM) into UTF-8.
	switch {
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		if decoded, err := textunicode.UTF16(textunicode.LittleEndian, textunicode.UseBOM).NewDecoder().Bytes(data); err == nil {
			data = forceUTF8XMLDecl(decoded)
		}
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		if decoded, err := textunicode.UTF16(textunicode.BigEndian, textunicode.UseBOM).NewDecoder().Bytes(data); err == nil {
			data = forceUTF8XMLDecl(decoded)
		}
	case looksLikeUTF16LE(data):
		if decoded, err := textunicode.UTF16(textunicode.LittleEndian, textunicode.IgnoreBOM).NewDecoder().Bytes(data); err == nil {
			data = forceUTF8XMLDecl(decoded)
		}
	case looksLikeUTF16BE(data):
		if decoded, err := textunicode.UTF16(textunicode.BigEndian, textunicode.IgnoreBOM).NewDecoder().Bytes(data); err == nil {
			data = forceUTF8XMLDecl(decoded)
		}
	}

	// Strip UTF-8 BOM if present.
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	// 2. Reconcile declared XML encoding vs actual byte stream when broken FB2 tools mismatch them.
	declared := strings.ToLower(strings.TrimSpace(extractFB2DeclaredEncoding(data)))
	isValidUTF8 := utf8.Valid(data)

	if isValidUTF8 {
		// File was re-saved as UTF-8, while header still claims an 8-bit Cyrillic encoding.
		if declared != "" && declared != "utf-8" && declared != "utf8" && hasUTF8Cyrillic(data) {
			data = forceUTF8XMLDecl(data)
		}
	} else {
		// File claims UTF-8 (or omits encoding) while containing single-byte Cyrillic (CP1251/KOI8-R).
		if declared == "" || declared == "utf-8" || declared == "utf8" {
			enc := guessSingleByteCyrillicEncoding(data)
			if decoded, err := enc.NewDecoder().Bytes(data); err == nil {
				data = forceUTF8XMLDecl(decoded)
			}
		}
	}

	// 3. Strip illegal XML 1.0 control characters (< 0x20 except \t, \n, \r) that break xml.Decoder.
	return stripIllegalXMLControlBytes(data)
}

func looksLikeUTF16LE(data []byte) bool {
	if len(data) < 10 {
		return false
	}
	return (data[0] == '<' && data[1] == 0x00 && data[2] == '?' && data[3] == 0x00) ||
		(data[0] == '<' && data[1] == 0x00 && data[2] == 'F' && data[3] == 0x00)
}

func looksLikeUTF16BE(data []byte) bool {
	if len(data) < 10 {
		return false
	}
	return (data[0] == 0x00 && data[1] == '<' && data[2] == 0x00 && data[3] == '?') ||
		(data[0] == 0x00 && data[1] == '<' && data[2] == 0x00 && data[3] == 'F')
}

func extractFB2DeclaredEncoding(data []byte) string {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	m := reFB2XMLDeclEncoding.FindSubmatch(head)
	if len(m) < 3 {
		return ""
	}
	return string(m[2])
}

func forceUTF8XMLDecl(data []byte) []byte {
	headLen := min(len(data), 512)
	head := data[:headLen]
	replaced := reFB2XMLDeclEncoding.ReplaceAll(head, []byte(`${1}utf-8${3}`))
	if bytes.Equal(head, replaced) {
		return data
	}
	out := make([]byte, 0, len(replaced)+len(data)-headLen)
	out = append(out, replaced...)
	out = append(out, data[headLen:]...)
	return out
}

func hasUTF8Cyrillic(data []byte) bool {
	sample := data
	if len(sample) > 64*1024 {
		sample = sample[:64*1024]
	}
	for i := 0; i < len(sample); {
		r, w := utf8.DecodeRune(sample[i:])
		if w > 1 && ((r >= 'А' && r <= 'я') || r == 'ё' || r == 'Ё') {
			return true
		}
		i += w
	}
	return false
}

func guessSingleByteCyrillicEncoding(data []byte) encoding.Encoding {
	sample := data
	if len(sample) > 32*1024 {
		sample = sample[:32*1024]
	}
	// In Windows-1251 lowercase Russian letters are 0xE0..0xFF; in KOI8-R lowercase are 0xC0..0xDF.
	cp1251Lower := 0
	koi8Lower := 0
	for _, b := range sample {
		if b >= 0xE0 {
			cp1251Lower++
		} else if b >= 0xC0 && b <= 0xDF {
			koi8Lower++
		}
	}
	if koi8Lower > cp1251Lower*2 && koi8Lower >= 16 {
		return charmap.KOI8R
	}
	return charmap.Windows1251
}

func stripIllegalXMLControlBytes(data []byte) []byte {
	hasIllegal := false
	for _, b := range data {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			hasIllegal = true
			break
		}
	}
	if !hasIllegal {
		return data
	}
	out := make([]byte, 0, len(data))
	for _, b := range data {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			continue
		}
		out = append(out, b)
	}
	return out
}

func fb2CharsetReader(charset string, input io.Reader) (io.Reader, error) {
	norm := strings.ToLower(strings.TrimSpace(charset))
	switch norm {
	case "", "utf-8", "utf8":
		return input, nil
	case "windows-1251", "cp1251", "win-1251", "cp-1251", "x-cp1251", "ansi-1251", "ms-cyrillic":
		return charmap.Windows1251.NewDecoder().Reader(input), nil
	case "koi8-r", "koi8r", "cskoi8r":
		return charmap.KOI8R.NewDecoder().Reader(input), nil
	case "koi8-u", "koi8u":
		return charmap.KOI8U.NewDecoder().Reader(input), nil
	case "cp866", "ibm866", "866", "dos-866", "csibm866":
		return charmap.CodePage866.NewDecoder().Reader(input), nil
	case "iso-8859-5", "iso_8859-5", "iso8859-5", "cyrillic", "csisolatincyrillic":
		return charmap.ISO8859_5.NewDecoder().Reader(input), nil
	case "x-mac-cyrillic", "mac-cyrillic", "maccyrillic":
		return charmap.MacintoshCyrillic.NewDecoder().Reader(input), nil
	case "windows-1252", "cp1252", "win-1252":
		return charmap.Windows1252.NewDecoder().Reader(input), nil
	case "iso-8859-1", "iso_8859-1", "latin1", "us-ascii", "ascii":
		return charmap.ISO8859_1.NewDecoder().Reader(input), nil
	}
	if enc, err := ianaindex.MIME.Encoding(norm); err == nil && enc != nil {
		return enc.NewDecoder().Reader(input), nil
	}
	if enc, err := ianaindex.IANA.Encoding(norm); err == nil && enc != nil {
		return enc.NewDecoder().Reader(input), nil
	}
	return nil, fmt.Errorf("unsupported charset: %s", charset)
}

func attrValue(attrs []xml.Attr, localName string) string {
	for _, a := range attrs {
		if strings.EqualFold(a.Name.Local, localName) {
			return a.Value
		}
	}
	return ""
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func stripXMLTagsSimple(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
			b.WriteRune(' ')
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	return html.UnescapeString(b.String())
}

func extractExcerptFromSections(secs []fb2Section, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 800
	}
	var buf strings.Builder
	for _, sec := range secs {
		for _, blk := range sec.Blocks {
			txt := strings.Join(strings.Fields(blk.PlainText), " ")
			if txt == "" {
				continue
			}
			if buf.Len() > 0 {
				buf.WriteByte(' ')
			}
			buf.WriteString(txt)
			if utf8.RuneCountInString(buf.String()) >= maxRunes {
				runes := []rune(buf.String())
				return string(runes[:maxRunes])
			}
		}
	}
	runes := []rune(buf.String())
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return string(runes)
}
