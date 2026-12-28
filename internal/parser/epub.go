package parser

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"MyRreader/internal/hyphen"
	"MyRreader/internal/media"
	"MyRreader/internal/models"
	xhtml "golang.org/x/net/html"
)

type containerXML struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

type opfPackage struct {
	Metadata struct {
		Titles       []string `xml:"title"`
		Creators     []string `xml:"creator"`
		Subjects     []string `xml:"subject"`
		Languages    []string `xml:"language"`
		Descriptions []string `xml:"description"`
		Metas        []struct {
			Name     string `xml:"name,attr"`
			Content  string `xml:"content,attr"`
			Property string `xml:"property,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []opfItem `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		Toc      string `xml:"toc,attr"`
		Itemrefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

type opfItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

type ncxDoc struct {
	NavMap struct {
		Points []ncxNavPoint `xml:"navPoint"`
	} `xml:"navMap"`
}

type ncxNavPoint struct {
	NavLabel struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []ncxNavPoint `xml:"navPoint"`
}

type epubAssetRegistry struct {
	bookID   int64
	assets   map[string]Asset
	pathToID map[string]string
	seq      int
	zipFiles map[string]*zip.File
}

func (r *epubAssetRegistry) register(zipPath string) (assetID string, imgBytes []byte, ok bool) {
	if existingID, exists := r.pathToID[zipPath]; exists {
		a := r.assets[existingID]
		return existingID, a.Data, true
	}
	data, err := readZipEntry(r.zipFiles, zipPath)
	if err != nil || len(data) == 0 {
		// Retry URL-unescaped path (common in EPUBs with spaces/Cyrillic)
		if unescaped, uErr := url.PathUnescape(zipPath); uErr == nil && unescaped != zipPath {
			if existingID, exists := r.pathToID[unescaped]; exists {
				a := r.assets[existingID]
				return existingID, a.Data, true
			}
			data, err = readZipEntry(r.zipFiles, unescaped)
			if err == nil && len(data) > 0 {
				zipPath = unescaped
			}
		}
	}
	if err != nil || len(data) == 0 {
		return "", nil, false
	}

	r.seq++
	mime := guessImageMime(zipPath)
	ext := extFromContentType(mime, zipPath)
	id := makeAssetID(r.seq, ext)
	r.pathToID[zipPath] = id
	r.assets[id] = Asset{
		ID:          id,
		ContentType: mime,
		Data:        data,
	}
	return id, data, true
}

func parseEPUB(filePath string, opts ParseOptions) (*ParsedBook, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open epub: %w", err)
	}
	defer zr.Close()

	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))] = f
	}

	containerData, err := readZipEntry(files, "META-INF/container.xml")
	if err != nil {
		return nil, fmt.Errorf("read container.xml: %w", err)
	}
	var container containerXML
	if err := xml.Unmarshal(containerData, &container); err != nil {
		return nil, fmt.Errorf("parse container.xml: %w", err)
	}
	if len(container.Rootfiles) == 0 || container.Rootfiles[0].FullPath == "" {
		return nil, fmt.Errorf("no rootfile in container.xml")
	}

	opfPath := path.Clean(strings.ReplaceAll(container.Rootfiles[0].FullPath, "\\", "/"))
	opfDir := path.Dir(opfPath)
	if opfDir == "." {
		opfDir = ""
	}

	opfData, err := readZipEntry(files, opfPath)
	if err != nil {
		return nil, fmt.Errorf("read opf: %w", err)
	}

	var opf opfPackage
	if err := xml.Unmarshal(opfData, &opf); err != nil {
		return nil, fmt.Errorf("parse opf: %w", err)
	}

	book := &ParsedBook{
		Format: "epub",
		Assets: make(map[string]Asset),
	}

	if len(opf.Metadata.Titles) > 0 {
		book.Title = strings.TrimSpace(opf.Metadata.Titles[0])
	}
	if book.Title == "" {
		book.Title = strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	}

	if len(opf.Metadata.Creators) > 0 {
		var authors []string
		for _, c := range opf.Metadata.Creators {
			c = strings.TrimSpace(c)
			if c != "" {
				authors = append(authors, c)
			}
		}
		book.Author = strings.Join(authors, ", ")
	}
	if book.Author == "" {
		book.Author = "Неизвестный автор"
	}
	for _, subj := range opf.Metadata.Subjects {
		s := strings.Join(strings.Fields(strings.TrimSpace(subj)), " ")
		if s != "" {
			book.Genres = append(book.Genres, s)
		}
	}
	if len(opf.Metadata.Languages) > 0 {
		book.Lang = strings.Join(strings.Fields(strings.TrimSpace(opf.Metadata.Languages[0])), " ")
	}
	if len(opf.Metadata.Descriptions) > 0 {
		book.Annotation = strings.Join(strings.Fields(stripXMLTagsSimple(opf.Metadata.Descriptions[0])), " ")
	}

	var coverID string
	for _, m := range opf.Metadata.Metas {
		switch strings.ToLower(m.Name) {
		case "cover":
			coverID = strings.TrimSpace(m.Content)
		case "calibre:series":
			if book.Series == "" {
				book.Series = strings.TrimSpace(m.Content)
			}
		case "calibre:series_index":
			if n := parseSeriesIndex(m.Content); n > 0 {
				book.SeriesIndex = n
			}
		case "fb2.book-info.sequence":
			if book.Series == "" {
				seqName, seqIdx := parseFB2SequenceMeta(m.Content)
				if seqName != "" {
					book.Series = seqName
					if seqIdx > 0 && book.SeriesIndex == 0 {
						book.SeriesIndex = seqIdx
					}
				}
			}
		}
		if strings.EqualFold(m.Property, "belongs-to-collection") && book.Series == "" {
			book.Series = strings.TrimSpace(m.Value)
		}
		if strings.EqualFold(m.Property, "group-position") && book.SeriesIndex == 0 {
			if n := parseSeriesIndex(m.Value); n > 0 {
				book.SeriesIndex = n
			}
		}
	}

	manifestByID := make(map[string]opfItem, len(opf.Manifest.Items))
	var navItem *opfItem
	var ncxItem *opfItem
	var coverItem *opfItem

	for i := range opf.Manifest.Items {
		it := &opf.Manifest.Items[i]
		manifestByID[it.ID] = *it
		for _, prop := range strings.Fields(strings.ToLower(it.Properties)) {
			if prop == "nav" && navItem == nil {
				navItem = it
			}
			if prop == "cover-image" && coverItem == nil {
				coverItem = it
			}
		}
		if it.MediaType == "application/x-dtbncx+xml" || (opf.Spine.Toc != "" && it.ID == opf.Spine.Toc) {
			ncxItem = it
		}
	}
	if coverItem == nil && coverID != "" {
		if it, ok := manifestByID[coverID]; ok {
			coverItem = &it
		}
	}
	if coverItem != nil {
		coverZipPath := resolveZipPath(opfDir, coverItem.Href)
		if cData, err := readZipEntry(files, coverZipPath); err == nil && len(cData) > 0 {
			book.CoverBytes = cData
			book.CoverExt = extFromContentType(coverItem.MediaType, coverItem.Href)
		}
	}

	reg := &epubAssetRegistry{
		bookID:   opts.BookID,
		assets:   book.Assets,
		pathToID: make(map[string]string),
		zipFiles: files,
	}

	spinePathToIdx := make(map[string]int)
	for _, ref := range opf.Spine.Itemrefs {
		it, ok := manifestByID[ref.IDRef]
		if !ok {
			continue
		}
		itemZipPath := resolveZipPath(opfDir, it.Href)
		rawXHTML, err := readZipEntry(files, itemZipPath)
		if err != nil {
			continue
		}
		firstChIdx := len(book.Chapters)
		spinePathToIdx[itemZipPath] = firstChIdx
		if unescaped, uErr := url.PathUnescape(itemZipPath); uErr == nil {
			spinePathToIdx[unescaped] = firstChIdx
		}

		splitChapters := extractEPUBChapters(rawXHTML, path.Dir(itemZipPath), reg, firstChIdx)
		book.Chapters = append(book.Chapters, splitChapters...)
	}

	// Parse TOC (EPUB2 NCX first, then EPUB3 nav, then fallback to chapters)
	if ncxItem != nil {
		ncxPath := resolveZipPath(opfDir, ncxItem.Href)
		if ncxData, err := readZipEntry(files, ncxPath); err == nil {
			var ncx ncxDoc
			if err := xml.Unmarshal(ncxData, &ncx); err == nil {
				book.TOC = flattenNCX(ncx.NavMap.Points, path.Dir(ncxPath), spinePathToIdx, 0)
			}
		}
	}
	if len(book.TOC) == 0 && navItem != nil {
		navPath := resolveZipPath(opfDir, navItem.Href)
		if navData, err := readZipEntry(files, navPath); err == nil {
			book.TOC = parseEPUB3Nav(navData, path.Dir(navPath), spinePathToIdx)
		}
	}
	if len(book.TOC) == 0 {
		for idx, ch := range book.Chapters {
			title := ch.Title
			if title == "" {
				title = fmt.Sprintf("Глава %d", idx+1)
			}
			book.TOC = append(book.TOC, models.TOCItem{
				ID:         fmt.Sprintf("ch-%d", idx),
				Title:      title,
				Level:      0,
				ChapterIdx: idx,
			})
		}
	}

	// Assign readable chapter titles from TOC where available
	tocTitleByChapter := make(map[int]string, len(book.TOC))
	for _, item := range book.TOC {
		if _, exists := tocTitleByChapter[item.ChapterIdx]; !exists {
			tocTitleByChapter[item.ChapterIdx] = item.Title
		}
	}
	for i := range book.Chapters {
		if t, ok := tocTitleByChapter[i]; ok && t != "" {
			book.Chapters[i].Title = t
		} else if book.Chapters[i].Title == "" {
			book.Chapters[i].Title = fmt.Sprintf("Глава %d", i+1)
		}
	}

	book.SectionsCount = len(book.Chapters)
	var exBuf strings.Builder
	for _, ch := range book.Chapters {
		t := strings.Join(strings.Fields(ch.PlainText), " ")
		if t == "" {
			continue
		}
		if exBuf.Len() > 0 {
			exBuf.WriteByte(' ')
		}
		exBuf.WriteString(t)
		if len([]rune(exBuf.String())) >= 800 {
			break
		}
	}
	exRunes := []rune(exBuf.String())
	if len(exRunes) > 800 {
		exRunes = exRunes[:800]
	}
	book.Excerpt = string(exRunes)

	return book, nil
}

func flattenNCX(points []ncxNavPoint, baseDir string, spineMap map[string]int, level int) []models.TOCItem {
	var out []models.TOCItem
	for _, p := range points {
		title := strings.TrimSpace(p.NavLabel.Text)
		src := strings.SplitN(p.Content.Src, "#", 2)[0]
		zipPath := resolveZipPath(baseDir, src)
		chIdx, ok := spineMap[zipPath]
		if !ok {
			if unescaped, err := url.PathUnescape(zipPath); err == nil {
				chIdx = spineMap[unescaped]
			}
		}
		if title != "" {
			out = append(out, models.TOCItem{
				ID:         fmt.Sprintf("ch-%d", chIdx),
				Title:      title,
				Level:      level,
				ChapterIdx: chIdx,
			})
		}
		if len(p.Children) > 0 {
			out = append(out, flattenNCX(p.Children, baseDir, spineMap, level+1)...)
		}
	}
	return out
}

func parseEPUB3Nav(navData []byte, baseDir string, spineMap map[string]int) []models.TOCItem {
	doc, err := xhtml.Parse(bytes.NewReader(normalizeXHTMLForHTML5(navData)))
	if err != nil {
		return nil
	}
	var out []models.TOCItem
	var walk func(n *xhtml.Node, level int)
	walk = func(n *xhtml.Node, level int) {
		if n.Type == xhtml.ElementNode && n.Data == "a" {
			var href string
			for _, a := range n.Attr {
				if a.Key == "href" {
					href = a.Val
					break
				}
			}
			title := strings.TrimSpace(nodeText(n))
			if href != "" && title != "" {
				src := strings.SplitN(href, "#", 2)[0]
				zipPath := resolveZipPath(baseDir, src)
				chIdx, ok := spineMap[zipPath]
				if !ok {
					if unescaped, err := url.PathUnescape(zipPath); err == nil {
						chIdx = spineMap[unescaped]
					}
				}
				out = append(out, models.TOCItem{
					ID:         fmt.Sprintf("ch-%d", chIdx),
					Title:      title,
					Level:      max(0, level),
					ChapterIdx: chIdx,
				})
			}
			return
		}
		nextLevel := level
		if n.Type == xhtml.ElementNode && (n.Data == "ol" || n.Data == "ul") {
			nextLevel = level + 1
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, nextLevel)
		}
	}
	walk(doc, -1)
	return out
}

func extractEPUBChapters(raw []byte, chapterDir string, reg *epubAssetRegistry, startIdx int) []Chapter {
	doc, err := xhtml.Parse(bytes.NewReader(normalizeXHTMLForHTML5(raw)))
	if err != nil {
		return nil
	}
	body := findElement(doc, "body")
	if body == nil {
		body = doc
	}
	sanitizeNode(body, chapterDir, reg, false)

	headingTitle := extractFirstHeading(body)
	topNodes := collectSplitBlocks(body)

	var chapters []Chapter
	var curHTML, curPlain strings.Builder
	blockCount := 0
	chunkIdx := 0

	flush := func() {
		if curHTML.Len() == 0 && len(chapters) > 0 {
			return
		}
		idx := startIdx + len(chapters)
		id := fmt.Sprintf("ch-%d", idx)
		title := headingTitle
		if chunkIdx > 0 && title != "" {
			title = fmt.Sprintf("%s (ч. %d)", title, chunkIdx+1)
		}
		rendered := strings.ReplaceAll(curHTML.String(), string(hyphen.SoftHyphenRune), hyphen.SoftHyphenEntity)
		wrapped := fmt.Sprintf(`<section class="epub-chapter" id="%s" data-chapter-idx="%d">%s</section>`, id, idx, rendered)
		chapters = append(chapters, Chapter{
			Index:     idx,
			ID:        id,
			Title:     title,
			HTML:      wrapped,
			PlainText: curPlain.String(),
		})
		curHTML.Reset()
		curPlain.Reset()
		blockCount = 0
		chunkIdx++
	}

	for _, node := range topNodes {
		var nodeBuf bytes.Buffer
		_ = xhtml.Render(&nodeBuf, node)
		fragHTML := nodeBuf.String()
		fragPlain := nodePlainText(node)

		if blockCount > 0 && curHTML.Len()+len(fragHTML) > MaxChapterHTMLBytes {
			flush()
		}
		curHTML.WriteString(fragHTML)
		curPlain.WriteString(fragPlain)
		if node.Type == xhtml.ElementNode || strings.TrimSpace(fragPlain) != "" {
			blockCount++
		}
	}
	if curHTML.Len() > 0 || len(chapters) == 0 {
		flush()
	}
	return chapters
}

// collectSplitBlocks flattens a single oversized wrapper container (like <body><div>...</div></body>)
// so large EPUB XHTML chapters can be split cleanly on block boundaries.
func collectSplitBlocks(body *xhtml.Node) []*xhtml.Node {
	var nodes []*xhtml.Node
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		nodes = append(nodes, c)
	}
	var nonEmpty []*xhtml.Node
	for _, n := range nodes {
		if n.Type == xhtml.ElementNode || strings.TrimSpace(n.Data) != "" {
			nonEmpty = append(nonEmpty, n)
		}
	}
	if len(nonEmpty) == 1 && nonEmpty[0].Type == xhtml.ElementNode {
		tag := strings.ToLower(nonEmpty[0].Data)
		if tag == "div" || tag == "section" || tag == "article" || tag == "main" || (tag == "span" && hasBlockChild(nonEmpty[0])) {
			var inner []*xhtml.Node
			for c := nonEmpty[0].FirstChild; c != nil; c = c.NextSibling {
				inner = append(inner, c)
			}
			if len(inner) > 1 {
				return inner
			}
		}
	}
	return nodes
}

var (
	reXMLProlog          = regexp.MustCompile(`(?s)^\s*<\?xml\b[^>]*\?>`)
	reSelfClosingRawText = regexp.MustCompile(`(?is)<(title|script|style|textarea|iframe|noscript|noembed|noframes)((?:\s+(?:[^"'<>]|"[^"]*"|'[^']*')*)?)\s*/>`)
)

// normalizeXHTMLForHTML5 converts XML self-closing rawtext tags (like <title/> in FB2EPUB)
// into explicit start/end tags so golang.org/x/net/html does not swallow <body> as raw text.
func normalizeXHTMLForHTML5(raw []byte) []byte {
	cleaned := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	cleaned = reXMLProlog.ReplaceAll(cleaned, nil)
	return reSelfClosingRawText.ReplaceAll(cleaned, []byte(`<$1$2></$1>`))
}

func hasBlockChild(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		switch strings.ToLower(c.Data) {
		case "div", "p", "section", "article", "blockquote", "table", "ul", "ol", "h1", "h2", "h3", "h4", "h5", "h6":
			return true
		}
	}
	return false
}

func parseFB2SequenceMeta(content string) (string, int) {
	parts := strings.Split(content, ";")
	name := strings.TrimSpace(parts[0])
	idx := 0
	for _, p := range parts[1:] {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(strings.ToLower(p), "number=") {
			if n := parseSeriesIndex(p[len("number="):]); n > 0 {
				idx = n
			}
		}
	}
	return name, idx
}

func sanitizeNode(n *xhtml.Node, chapterDir string, reg *epubAssetRegistry, inCode bool) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == xhtml.TextNode {
			clean := strings.ReplaceAll(c.Data, string(hyphen.SoftHyphenRune), "")
			if !inCode {
				c.Data = hyphen.HyphenateSoft(clean)
			} else {
				c.Data = clean
			}
			c = next
			continue
		}

		if c.Type == xhtml.ElementNode {
			tag := strings.ToLower(c.Data)
			if tag == "script" || tag == "style" || tag == "link" || tag == "iframe" || tag == "object" {
				n.RemoveChild(c)
				c = next
				continue
			}

			childInCode := inCode || tag == "code" || tag == "pre"
			filtered := c.Attr[:0]
			hasWidth, hasHeight := false, false
			var resolvedImgBytes []byte

			for _, a := range c.Attr {
				k := strings.ToLower(a.Key)
				if strings.HasPrefix(k, "on") {
					continue
				}
				if k == "href" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Val)), "javascript:") {
					continue
				}
				if k == "width" {
					hasWidth = true
				}
				if k == "height" {
					hasHeight = true
				}
				if (tag == "img" || tag == "image") && (k == "src" || k == "xlink:href" || k == "href") {
					val := strings.TrimSpace(a.Val)
					lowerVal := strings.ToLower(val)
					if !strings.HasPrefix(lowerVal, "data:") && !strings.HasPrefix(lowerVal, "http://") && !strings.HasPrefix(lowerVal, "https://") {
						imgPath := resolveZipPath(chapterDir, val)
						if assetID, imgData, ok := reg.register(imgPath); ok {
							a.Val = assetURL(reg.bookID, assetID)
							resolvedImgBytes = imgData
						}
					}
				}
				filtered = append(filtered, a)
			}
			if tag == "img" && len(resolvedImgBytes) > 0 && (!hasWidth || !hasHeight) {
				if w, h, ok := media.ImageDimensions(resolvedImgBytes); ok {
					if !hasWidth {
						filtered = append(filtered, xhtml.Attribute{Key: "width", Val: strconv.Itoa(w)})
					}
					if !hasHeight {
						filtered = append(filtered, xhtml.Attribute{Key: "height", Val: strconv.Itoa(h)})
					}
				}
				filtered = append(filtered, xhtml.Attribute{Key: "loading", Val: "lazy"})
			}
			c.Attr = filtered
			sanitizeNode(c, chapterDir, reg, childInCode)
		} else {
			sanitizeNode(c, chapterDir, reg, inCode)
		}
		c = next
	}
}

func extractFirstHeading(body *xhtml.Node) string {
	var found string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if found != "" {
			return
		}
		if n.Type == xhtml.ElementNode {
			switch strings.ToLower(n.Data) {
			case "h1", "h2", "h3", "h4":
				txt := strings.TrimSpace(joinWhitespace(nodePlainText(n)))
				if txt != "" {
					found = txt
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(body)
	return found
}

func nodePlainText(n *xhtml.Node) string {
	var sb strings.Builder
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur.Type == xhtml.TextNode {
			sb.WriteString(strings.ReplaceAll(cur.Data, string(hyphen.SoftHyphenRune), ""))
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sb.String()
}

func findElement(n *xhtml.Node, tag string) *xhtml.Node {
	if n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, tag) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findElement(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func nodeText(n *xhtml.Node) string {
	return nodePlainText(n)
}

func lookupZipEntry(files map[string]*zip.File, cleaned string) (*zip.File, bool) {
	if f, ok := files[cleaned]; ok {
		return f, true
	}
	candidates := []string{cleaned}
	if unescaped, err := url.PathUnescape(cleaned); err == nil && unescaped != cleaned {
		unescapedClean := path.Clean(strings.ReplaceAll(unescaped, "\\", "/"))
		if f, ok := files[unescapedClean]; ok {
			return f, true
		}
		candidates = append(candidates, unescapedClean)
	}
	for _, cand := range candidates {
		lowerCand := strings.ToLower(cand)
		for k, f := range files {
			if strings.ToLower(k) == lowerCand {
				return f, true
			}
		}
	}
	return nil, false
}

func readZipEntry(files map[string]*zip.File, target string) ([]byte, error) {
	cleaned := path.Clean(strings.ReplaceAll(target, "\\", "/"))
	f, ok := lookupZipEntry(files, cleaned)
	if !ok {
		return nil, fmt.Errorf("zip entry not found: %s", cleaned)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func resolveZipPath(baseDir, rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if baseDir == "" || baseDir == "." {
		return path.Clean(rel)
	}
	return path.Clean(path.Join(baseDir, rel))
}

func guessImageMime(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return "image/jpeg"
	}
}
