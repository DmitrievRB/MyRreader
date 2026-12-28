package opds

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html/charset"
)

var (
	reHTMLBlockBreaks = regexp.MustCompile(`(?i)<\s*(br\s*/?|/p|/div|/li|/tr|/h[1-6])\s*>`)
	reHTMLTags        = regexp.MustCompile(`<[^>]+>`)
	reMultiNewlines   = regexp.MustCompile(`\n{3,}`)
	reMultiSpaces     = regexp.MustCompile(`[ \t]{2,}`)
	reSeriesLine      = regexp.MustCompile(`(?im)(?:серия|цикл)\s*:\s*([^#\n(]+?)(?:\s*(?:#|№|книга|том)\s*(\d+))?(?:\s*$|\s*\()`)
	reOpenSearchVar   = regexp.MustCompile(`\{[^}]+\}`)
)

// ParseFeed parses an Atom 1.0 / OPDS 1.2 XML document into a structured Feed.
func ParseFeed(data []byte, baseURL string) (*Feed, error) {
	cleaned := sanitizeXMLBytes(data)
	if len(bytes.TrimSpace(cleaned)) == 0 {
		return nil, fmt.Errorf("пустой ответ от OPDS-каталога")
	}

	dec := newXMLDecoder(cleaned)
	var root xml.StartElement
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("корневой элемент XML не найден")
			}
			return nil, formatXMLDecodeError(cleaned, err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			root = se
			break
		}
	}

	localRoot := strings.ToLower(root.Name.Local)
	if localRoot == "html" {
		return nil, fmt.Errorf("сервер вернул HTML-страницу вместо OPDS-каталога (возможно, сайт заблокирован или требует авторизацию в браузере)")
	}
	if localRoot != "feed" {
		return nil, fmt.Errorf("ожидался элемент <feed>, получен <%s>", root.Name.Local)
	}

	feed := &Feed{
		BaseURL:  strings.TrimSpace(baseURL),
		Sections: make([]Entry, 0),
		Books:    make([]Entry, 0),
	}

	// Capture xml:base on root if present
	for _, attr := range root.Attr {
		if strings.EqualFold(attr.Name.Local, "base") && attr.Value != "" {
			feed.BaseURL = ResolveURL(feed.BaseURL, attr.Value)
		}
	}

	facetIndex := make(map[string]int)

	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("ошибка чтения OPDS-ленты: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			if ee, isEnd := tok.(xml.EndElement); isEnd && strings.EqualFold(ee.Name.Local, root.Name.Local) {
				break
			}
			continue
		}

		switch strings.ToLower(se.Name.Local) {
		case "title":
			txt, err := readSimpleText(dec, se)
			if err == nil && feed.Title == "" {
				feed.Title = txt
			}
		case "subtitle":
			txt, err := readSimpleText(dec, se)
			if err == nil && feed.Subtitle == "" {
				feed.Subtitle = txt
			}
		case "id":
			txt, err := readSimpleText(dec, se)
			if err == nil {
				feed.ID = txt
			}
		case "updated":
			txt, err := readSimpleText(dec, se)
			if err == nil {
				feed.Updated = txt
			}
		case "totalresults":
			txt, err := readSimpleText(dec, se)
			if err == nil {
				feed.TotalResults, _ = strconv.Atoi(strings.TrimSpace(txt))
			}
		case "itemsperpage":
			txt, err := readSimpleText(dec, se)
			if err == nil {
				feed.ItemsPerPage, _ = strconv.Atoi(strings.TrimSpace(txt))
			}
		case "startindex":
			txt, err := readSimpleText(dec, se)
			if err == nil {
				feed.StartIndex, _ = strconv.Atoi(strings.TrimSpace(txt))
			}
		case "link":
			lnk := parseLinkElement(dec, se, feed.BaseURL)
			applyFeedLink(feed, lnk, facetIndex)
		case "entry":
			entry, err := parseEntryElement(dec, se, feed.BaseURL)
			if err != nil {
				return nil, err
			}
			classifyAndAppendEntry(feed, entry)
		default:
			if err := dec.Skip(); err != nil {
				return nil, err
			}
		}
	}

	if feed.SelfURL == "" {
		feed.SelfURL = feed.BaseURL
	}
	feed.CanSearch = feed.SearchURL != "" || feed.OpenSearchDescURL != ""
	return feed, nil
}

// ParseOpenSearch parses an OpenSearch Description XML (OSDX) document and returns the Atom/OPDS template URL.
func ParseOpenSearch(data []byte, baseURL string) (string, error) {
	cleaned := sanitizeXMLBytes(data)
	dec := newXMLDecoder(cleaned)

	type candidate struct {
		template string
		typ      string
		rel      string
	}
	var candidates []candidate

	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", fmt.Errorf("ошибка чтения OpenSearch XML: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if strings.EqualFold(se.Name.Local, "Url") {
			var tmpl, typ, rel string
			for _, a := range se.Attr {
				switch strings.ToLower(a.Name.Local) {
				case "template":
					tmpl = strings.TrimSpace(a.Value)
				case "type":
					typ = strings.ToLower(strings.TrimSpace(a.Value))
				case "rel":
					rel = strings.ToLower(strings.TrimSpace(a.Value))
				}
			}
			if tmpl != "" {
				candidates = append(candidates, candidate{
					template: ResolveURL(baseURL, tmpl),
					typ:      typ,
					rel:      rel,
				})
			}
			_ = dec.Skip()
		}
	}

	if len(candidates) == 0 {
		return "", fmt.Errorf("в OpenSearch-описании не найдено шаблона поиска")
	}

	// Prefer OPDS / Atom results template
	for _, c := range candidates {
		if strings.Contains(c.typ, "opds-catalog") && (c.rel == "" || c.rel == "results") {
			return c.template, nil
		}
	}
	for _, c := range candidates {
		if strings.Contains(c.typ, "atom+xml") && (c.rel == "" || c.rel == "results") {
			return c.template, nil
		}
	}
	return candidates[0].template, nil
}

// BuildSearchURL substitutes {searchTerms} in an OpenSearch URL template and strips optional placeholders.
func BuildSearchURL(templateURL, query string) (string, error) {
	trimmedTemplate := strings.TrimSpace(templateURL)
	if trimmedTemplate == "" {
		return "", fmt.Errorf("шаблон поиска не задан")
	}
	trimmedQuery := strings.TrimSpace(query)
	if trimmedQuery == "" {
		return "", fmt.Errorf("поисковый запрос не может быть пустым")
	}

	// Check if {searchTerms} is before '?' (path) or after '?' (query string).
	qMark := strings.IndexByte(trimmedTemplate, '?')
	placeholderIdx := strings.Index(trimmedTemplate, "{searchTerms")
	if placeholderIdx < 0 {
		// Fallback: template is a plain URL without OpenSearch tokens
		u, err := url.Parse(trimmedTemplate)
		if err != nil {
			return "", err
		}
		q := u.Query()
		q.Set("searchTerm", trimmedQuery)
		u.RawQuery = q.Encode()
		return u.String(), nil
	}

	var encodedTerm string
	if qMark < 0 || placeholderIdx < qMark {
		encodedTerm = url.PathEscape(trimmedQuery)
	} else {
		encodedTerm = url.QueryEscape(trimmedQuery)
	}

	result := strings.ReplaceAll(trimmedTemplate, "{searchTerms}", encodedTerm)
	result = strings.ReplaceAll(result, "{searchTerms?}", encodedTerm)

	// Handle remaining OpenSearch placeholders like {startPage?}, {count?}, etc.
	result = reOpenSearchVar.ReplaceAllStringFunc(result, func(tok string) string {
		inner := strings.TrimSuffix(strings.TrimPrefix(tok, "{"), "}")
		if strings.HasSuffix(inner, "?") {
			return ""
		}
		switch strings.ToLower(inner) {
		case "startpage", "startindex":
			return "1"
		case "count":
			return "20"
		case "inputencoding", "outputencoding":
			return "utf-8"
		default:
			return ""
		}
	})

	// Clean up empty query pairs introduced by removed optional placeholders (e.g. "&page=&" -> "&")
	if parsed, err := url.Parse(result); err == nil && parsed.RawQuery != "" {
		rawParts := strings.Split(parsed.RawQuery, "&")
		kept := make([]string, 0, len(rawParts))
		for _, part := range rawParts {
			if part == "" {
				continue
			}
			if eq := strings.IndexByte(part, '='); eq >= 0 && eq == len(part)-1 {
				continue
			}
			kept = append(kept, part)
		}
		parsed.RawQuery = strings.Join(kept, "&")
		result = parsed.String()
	}

	return result, nil
}

// ResolveURL resolves href against baseURL, preserving template placeholders like {searchTerms}.
// If baseURL uses https and the resolved URL downgrades to plain http on the same host (ignoring www.),
// the scheme is upgraded back to https (mirrors OpdsClient.upgradeSameHostHttpToHttps on Android).
func ResolveURL(baseURL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	var resolved string
	if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
		resolved = href
	} else if baseURL == "" {
		return href
	} else {
		base, err := url.Parse(baseURL)
		if err != nil {
			return href
		}
		// Preserve OpenSearch braces across url.ResolveReference
		const leftTok = "__OPDS_LBRACE__"
		const rightTok = "__OPDS_RBRACE__"
		safeHref := strings.ReplaceAll(strings.ReplaceAll(href, "{", leftTok), "}", rightTok)
		ref, err := url.Parse(safeHref)
		if err != nil {
			return href
		}
		resolved = base.ResolveReference(ref).String()
		resolved = strings.ReplaceAll(strings.ReplaceAll(resolved, leftTok, "{"), rightTok, "}")
	}
	return upgradeSameHostHTTPToHTTPS(baseURL, resolved)
}

func upgradeSameHostHTTPToHTTPS(baseURL, resolvedURL string) string {
	if baseURL == "" || !strings.HasPrefix(strings.ToLower(resolvedURL), "http://") {
		return resolvedURL
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || !strings.EqualFold(base.Scheme, "https") {
		return resolvedURL
	}
	target, err := url.Parse(resolvedURL)
	if err != nil || !strings.EqualFold(target.Scheme, "http") {
		return resolvedURL
	}
	baseHost := normalizeCredentialHost(base.Hostname())
	targetHost := normalizeCredentialHost(target.Hostname())
	if baseHost != "" && baseHost == targetHost {
		return "https://" + resolvedURL[len("http://"):]
	}
	return resolvedURL
}

func applyFeedLink(feed *Feed, lnk Link, facetIndex map[string]int) {
	if lnk.Href == "" {
		return
	}
	rels := splitRelTokens(lnk.Rel)
	for _, rel := range rels {
		switch rel {
		case "self":
			if feed.SelfURL == "" {
				feed.SelfURL = lnk.Href
			}
		case "start":
			if feed.StartURL == "" {
				feed.StartURL = lnk.Href
			}
		case "up":
			if feed.UpURL == "" {
				feed.UpURL = lnk.Href
			}
		case "next":
			if feed.NextURL == "" {
				feed.NextURL = lnk.Href
			}
		case "previous", "prev":
			if feed.PrevURL == "" {
				feed.PrevURL = lnk.Href
			}
		case "first":
			if feed.FirstURL == "" {
				feed.FirstURL = lnk.Href
			}
		case "search":
			// Some catalogs (e.g. Librusec) incorrectly label a direct URL template containing
			// {searchTerms} as application/opensearchdescription+xml. Check for the placeholder first.
			if strings.Contains(lnk.Href, "{searchTerms") {
				if feed.SearchURL == "" {
					feed.SearchURL = lnk.Href
				}
			} else if strings.Contains(lnk.Type, "opensearchdescription+xml") {
				if feed.OpenSearchDescURL == "" {
					feed.OpenSearchDescURL = lnk.Href
				}
			} else if feed.SearchURL == "" {
				feed.SearchURL = lnk.Href
			}
		case "http://opds-spec.org/facet":
			groupTitle := strings.TrimSpace(lnk.FacetGroup)
			if groupTitle == "" {
				groupTitle = "Фильтр"
			}
			idx, exists := facetIndex[groupTitle]
			if !exists {
				idx = len(feed.Facets)
				facetIndex[groupTitle] = idx
				feed.Facets = append(feed.Facets, FacetGroup{Title: groupTitle})
			}
			label := strings.TrimSpace(lnk.Title)
			if label == "" {
				label = "Вариант"
			}
			feed.Facets[idx].Items = append(feed.Facets[idx].Items, FacetItem{
				Title:  label,
				URL:    lnk.Href,
				Active: lnk.Active,
				Count:  lnk.Count,
			})
		}
	}
}

func parseEntryElement(dec *xml.Decoder, start xml.StartElement, baseURL string) (Entry, error) {
	var entry Entry
	var rawLinks []Link
	var summaryText, contentText string

	entryBase := baseURL
	for _, a := range start.Attr {
		if strings.EqualFold(a.Name.Local, "base") && a.Value != "" {
			entryBase = ResolveURL(baseURL, a.Value)
		}
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return entry, fmt.Errorf("ошибка чтения <entry>: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			if ee, isEnd := tok.(xml.EndElement); isEnd && strings.EqualFold(ee.Name.Local, start.Name.Local) {
				break
			}
			continue
		}

		local := strings.ToLower(se.Name.Local)
		switch local {
		case "id":
			if txt, err := readSimpleText(dec, se); err == nil {
				entry.ID = txt
			}
		case "title":
			if txt, err := readSimpleText(dec, se); err == nil && entry.Title == "" {
				entry.Title = txt
			}
		case "subtitle":
			if txt, err := readSimpleText(dec, se); err == nil && entry.Subtitle == "" {
				entry.Subtitle = txt
			}
		case "updated":
			if txt, err := readSimpleText(dec, se); err == nil {
				entry.Updated = txt
			}
		case "published", "issued":
			if txt, err := readSimpleText(dec, se); err == nil && entry.Published == "" {
				entry.Published = txt
			}
		case "language":
			if txt, err := readSimpleText(dec, se); err == nil && entry.Language == "" {
				entry.Language = txt
			}
		case "publisher":
			if txt, err := readSimpleText(dec, se); err == nil && entry.Publisher == "" {
				entry.Publisher = txt
			}
		case "series":
			if txt, err := readSimpleText(dec, se); err == nil && entry.Series == "" {
				entry.Series = txt
			}
		case "series_index":
			if txt, err := readSimpleText(dec, se); err == nil {
				if idx, convErr := strconv.Atoi(strings.TrimSpace(txt)); convErr == nil && idx > 0 {
					entry.SeriesIndex = idx
				}
			}
		case "author":
			if name, err := parseAuthorElement(dec, se); err == nil && name != "" {
				entry.Authors = append(entry.Authors, name)
			}
		case "creator":
			if txt, err := readSimpleText(dec, se); err == nil && txt != "" && len(entry.Authors) == 0 {
				entry.Authors = append(entry.Authors, txt)
			}
		case "count":
			if txt, err := readSimpleText(dec, se); err == nil {
				if cnt, convErr := strconv.Atoi(strings.TrimSpace(txt)); convErr == nil && cnt > 0 && entry.Count == 0 {
					entry.Count = cnt
				}
			}
		case "category":
			if cat := parseCategoryAttr(se); cat != "" {
				entry.Categories = append(entry.Categories, cat)
			}
			_ = dec.Skip()
		case "summary":
			if txt, err := readEntryTextBlock(dec, se); err == nil && txt != "" {
				summaryText = txt
			}
		case "content":
			if txt, err := readEntryTextBlock(dec, se); err == nil && txt != "" {
				contentText = txt
			}
		case "link":
			lnk := parseLinkElement(dec, se, entryBase)
			if lnk.Href != "" {
				rawLinks = append(rawLinks, lnk)
			}
		default:
			_ = dec.Skip()
		}
	}

	entry.AuthorText = strings.Join(entry.Authors, ", ")
	entry.Summary = chooseBestSummary(summaryText, contentText)

	var altCatalogURL string
	for _, lnk := range rawLinks {
		if lnk.Count > 0 && entry.Count == 0 {
			entry.Count = lnk.Count
		}

		rels := splitRelTokens(lnk.Rel)
		isCatalogType := isOPDSFeedMime(lnk.Type)

		if hasRelPrefix(rels, "http://opds-spec.org/acquisition") ||
			(hasExactRel(rels, "enclosure") && isEbookEnclosureLink(lnk)) {
			if hasExactRel(rels, "http://opds-spec.org/acquisition/buy") {
				continue
			}
			opt := classifyDownloadOption(lnk)
			appendUniqueDownload(&entry.Downloads, opt)
			continue
		}

		if hasExactRel(rels, "http://opds-spec.org/image") ||
			hasExactRel(rels, "http://opds-spec.org/cover") ||
			hasExactRel(rels, "x-stanza-cover-image") {
			if entry.CoverURL == "" {
				entry.CoverURL = lnk.Href
			}
			continue
		}

		if hasExactRel(rels, "http://opds-spec.org/image/thumbnail") ||
			hasExactRel(rels, "http://opds-spec.org/thumbnail") ||
			hasExactRel(rels, "x-stanza-cover-image-thumbnail") {
			if entry.ThumbnailURL == "" {
				entry.ThumbnailURL = lnk.Href
			}
			continue
		}

		if hasExactRel(rels, "subsection") || hasExactRel(rels, "http://opds-spec.org/subsection") {
			if entry.NavigateURL == "" {
				entry.NavigateURL = lnk.Href
			}
			continue
		}

		if hasExactRel(rels, "related") && isCatalogType {
			title := strings.TrimSpace(lnk.Title)
			if title == "" {
				title = "Связанный раздел"
			}
			entry.Related = append(entry.Related, RelatedLink{
				Title: title,
				URL:   lnk.Href,
			})
			if entry.Series == "" {
				if serName, serIdx := extractSeriesFromText(title); serName != "" {
					entry.Series = serName
					if serIdx > 0 {
						entry.SeriesIndex = serIdx
					}
				}
			}
			continue
		}

		if isCatalogType && (len(rels) == 0 || hasExactRel(rels, "alternate")) {
			if altCatalogURL == "" {
				altCatalogURL = lnk.Href
			}
		}
	}

	if entry.NavigateURL == "" && len(entry.Downloads) == 0 {
		entry.NavigateURL = altCatalogURL
	}

	if entry.CoverURL == "" && entry.ThumbnailURL != "" {
		entry.CoverURL = entry.ThumbnailURL
	}
	if entry.ThumbnailURL == "" && entry.CoverURL != "" {
		entry.ThumbnailURL = entry.CoverURL
	}

	if entry.Series == "" && entry.Summary != "" {
		if serName, serIdx := extractSeriesFromText(entry.Summary); serName != "" {
			entry.Series = serName
			if entry.SeriesIndex == 0 && serIdx > 0 {
				entry.SeriesIndex = serIdx
			}
		}
	}

	sortDownloadOptions(entry.Downloads)
	return entry, nil
}

func classifyAndAppendEntry(feed *Feed, entry Entry) {
	if len(entry.Downloads) > 0 {
		feed.Books = append(feed.Books, entry)
		return
	}
	if entry.NavigateURL != "" {
		feed.Sections = append(feed.Sections, entry)
		return
	}
	// Fallback: entries without explicit downloads or catalog links are still shown as sections if titled.
	if entry.Title != "" {
		feed.Sections = append(feed.Sections, entry)
	}
}

func parseLinkElement(dec *xml.Decoder, se xml.StartElement, baseURL string) Link {
	var lnk Link
	for _, a := range se.Attr {
		local := lastColonPart(strings.ToLower(a.Name.Local))
		switch local {
		case "rel":
			lnk.Rel = strings.ToLower(strings.TrimSpace(a.Value))
		case "href":
			lnk.Href = ResolveURL(baseURL, a.Value)
		case "type":
			lnk.Type = strings.ToLower(strings.TrimSpace(a.Value))
		case "title":
			lnk.Title = strings.TrimSpace(a.Value)
		case "length":
			lnk.Length, _ = strconv.ParseInt(strings.TrimSpace(a.Value), 10, 64)
		case "facetgroup":
			lnk.FacetGroup = strings.TrimSpace(a.Value)
		case "activefacet":
			lnk.Active = strings.EqualFold(strings.TrimSpace(a.Value), "true")
		case "count":
			lnk.Count, _ = strconv.Atoi(strings.TrimSpace(a.Value))
		}
	}

	// Inspect nested <opds:indirectAcquisition> if present inside <link>
	var indirectType string
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if strings.EqualFold(t.Name.Local, "indirectAcquisition") && indirectType == "" {
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, "type") {
						indirectType = strings.ToLower(strings.TrimSpace(a.Value))
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	if (lnk.Type == "" || strings.Contains(lnk.Type, "atom+xml") || strings.Contains(lnk.Type, "html")) && indirectType != "" {
		lnk.Type = indirectType
	}
	return lnk
}

func parseAuthorElement(dec *xml.Decoder, start xml.StartElement) (string, error) {
	var name string
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			if ee, isEnd := tok.(xml.EndElement); isEnd && strings.EqualFold(ee.Name.Local, start.Name.Local) {
				break
			}
			continue
		}
		if strings.EqualFold(se.Name.Local, "name") {
			if txt, err := readSimpleText(dec, se); err == nil && name == "" {
				name = txt
			}
		} else {
			_ = dec.Skip()
		}
	}
	return name, nil
}

func parseCategoryAttr(se xml.StartElement) string {
	var label, term string
	for _, a := range se.Attr {
		switch strings.ToLower(a.Name.Local) {
		case "label":
			label = strings.TrimSpace(a.Value)
		case "term":
			term = strings.TrimSpace(a.Value)
		}
	}
	if label != "" {
		return label
	}
	return term
}

func readSimpleText(dec *xml.Decoder, start xml.StartElement) (string, error) {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			b.Write(t)
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func readEntryTextBlock(dec *xml.Decoder, start xml.StartElement) (string, error) {
	typ := ""
	for _, a := range start.Attr {
		if strings.EqualFold(a.Name.Local, "type") {
			typ = strings.ToLower(strings.TrimSpace(a.Value))
		}
	}

	if typ == "xhtml" {
		type inner struct {
			XML string `xml:",innerxml"`
		}
		var box inner
		if err := dec.DecodeElement(&box, &start); err != nil {
			return "", err
		}
		return cleanHTMLText(box.XML), nil
	}

	raw, err := readSimpleText(dec, start)
	if err != nil {
		return "", err
	}
	if typ == "html" || strings.Contains(raw, "<") && strings.Contains(raw, ">") {
		return cleanHTMLText(raw), nil
	}
	return normalizePlainText(raw), nil
}

func cleanHTMLText(raw string) string {
	if raw == "" {
		return ""
	}
	s := reHTMLBlockBreaks.ReplaceAllString(raw, "\n")
	s = reHTMLTags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return normalizePlainText(s)
}

func normalizePlainText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(reMultiSpaces.ReplaceAllString(lines[i], " "))
	}
	joined := strings.TrimSpace(strings.Join(lines, "\n"))
	return reMultiNewlines.ReplaceAllString(joined, "\n\n")
}

func chooseBestSummary(summaryText, contentText string) string {
	if summaryText == "" {
		return contentText
	}
	if contentText == "" {
		return summaryText
	}
	if len(contentText) >= len(summaryText) {
		return contentText
	}
	return summaryText
}

func classifyDownloadOption(lnk Link) DownloadOption {
	mime := strings.ToLower(strings.TrimSpace(lnk.Type))
	if idx := strings.IndexByte(mime, ';'); idx >= 0 {
		mime = strings.TrimSpace(mime[:idx])
	}
	lowerHref := strings.ToLower(lnk.Href)
	lowerTitle := strings.ToLower(lnk.Title)

	format := ""
	label := ""
	supported := false

	switch {
	case strings.Contains(mime, "fb2+zip") || strings.Contains(mime, "fb2.zip") || strings.HasSuffix(lowerHref, ".fb2.zip"):
		format = "fb2.zip"
		label = "FB2.ZIP"
		supported = true
	case strings.Contains(mime, "epub") || strings.HasSuffix(lowerHref, ".epub") || strings.HasSuffix(lowerHref, "/epub"):
		format = "epub"
		label = "EPUB"
		supported = true
	case strings.Contains(mime, "fb2") || strings.Contains(mime, "fictionbook") ||
		strings.HasSuffix(lowerHref, ".fb2") || strings.HasSuffix(lowerHref, "/fb2"):
		format = "fb2"
		label = "FB2"
		supported = true
	case mime == "application/zip" || mime == "application/octet-stream" || mime == "":
		switch {
		case strings.Contains(lowerHref, "fb2.zip") || strings.Contains(lowerTitle, "fb2.zip"):
			format, label, supported = "fb2.zip", "FB2.ZIP", true
		case strings.Contains(lowerHref, "fb2") || strings.Contains(lowerTitle, "fb2"):
			format, label, supported = "fb2", "FB2", true
		case strings.Contains(lowerHref, "epub") || strings.Contains(lowerTitle, "epub"):
			format, label, supported = "epub", "EPUB", true
		}
	case strings.Contains(mime, "mobipocket") || strings.HasSuffix(lowerHref, ".mobi") || strings.HasSuffix(lowerHref, "/mobi"):
		format, label = "mobi", "MOBI"
	case strings.Contains(mime, "pdf") || strings.HasSuffix(lowerHref, ".pdf"):
		format, label = "pdf", "PDF"
	case strings.Contains(mime, "djvu"):
		format, label = "djvu", "DJVU"
	case strings.Contains(mime, "rtf"):
		format, label = "rtf", "RTF"
	case strings.Contains(mime, "msword") || strings.Contains(mime, "wordprocessingml"):
		format, label = "doc", "DOC"
	}

	if format == "" {
		if lnk.Title != "" {
			format = strings.ToLower(lnk.Title)
			label = strings.ToUpper(lnk.Title)
		} else {
			format = "file"
			label = "Файл"
		}
	}

	return DownloadOption{
		URL:       lnk.Href,
		MimeType:  mime,
		Format:    format,
		Label:     label,
		Length:    lnk.Length,
		Rel:       lnk.Rel,
		Supported: supported,
	}
}

func appendUniqueDownload(list *[]DownloadOption, opt DownloadOption) {
	for _, existing := range *list {
		if existing.URL == opt.URL && existing.Format == opt.Format {
			return
		}
	}
	*list = append(*list, opt)
}

func sortDownloadOptions(opts []DownloadOption) {
	rank := func(o DownloadOption) int {
		if !o.Supported {
			return 100
		}
		switch o.Format {
		case "fb2.zip":
			return 1
		case "epub":
			return 2
		case "fb2":
			return 3
		default:
			return 10
		}
	}
	sort.SliceStable(opts, func(i, j int) bool {
		return rank(opts[i]) < rank(opts[j])
	})
}

func extractSeriesFromText(text string) (string, int) {
	m := reSeriesLine.FindStringSubmatch(text)
	if len(m) < 2 {
		return "", 0
	}
	name := strings.TrimSpace(strings.Trim(m[1], "«»\"'.,;:-"))
	if name == "" {
		return "", 0
	}
	idx := 0
	if len(m) >= 3 && m[2] != "" {
		idx, _ = strconv.Atoi(m[2])
	}
	return name, idx
}

func isOPDSFeedMime(mime string) bool {
	if mime == "" {
		return false
	}
	return strings.Contains(mime, "application/atom+xml") || strings.Contains(mime, "opds-catalog")
}

func isEbookEnclosureLink(lnk Link) bool {
	opt := classifyDownloadOption(lnk)
	return opt.Supported || opt.Format == "mobi" || opt.Format == "pdf" || opt.Format == "djvu" || opt.Format == "rtf"
}

func splitRelTokens(rel string) []string {
	if rel == "" {
		return nil
	}
	return strings.Fields(strings.ToLower(rel))
}

func hasExactRel(rels []string, target string) bool {
	for _, r := range rels {
		if r == target {
			return true
		}
	}
	return false
}

func hasRelPrefix(rels []string, prefix string) bool {
	for _, r := range rels {
		if strings.HasPrefix(r, prefix) {
			return true
		}
	}
	return false
}

func lastColonPart(s string) string {
	if idx := strings.LastIndexByte(s, ':'); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

func newXMLDecoder(data []byte) *xml.Decoder {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = charset.NewReaderLabel
	dec.Entity = xml.HTMLEntity
	return dec
}

func sanitizeXMLBytes(data []byte) []byte {
	// Keep UTF-16 byte sequences intact
	if len(data) >= 2 && ((data[0] == 0xFF && data[1] == 0xFE) || (data[0] == 0xFE && data[1] == 0xFF)) {
		return data
	}
	needsClean := false
	for _, b := range data {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			needsClean = true
			break
		}
	}
	if !needsClean {
		return data
	}
	out := make([]byte, len(data))
	for i, b := range data {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			out[i] = ' '
		} else {
			out[i] = b
		}
	}
	return out
}

func formatXMLDecodeError(data []byte, err error) error {
	lower := strings.ToLower(string(bytes.TrimSpace(data[:minInt(len(data), 512)])))
	if strings.Contains(lower, "<html") || strings.Contains(lower, "<!doctype html") {
		return fmt.Errorf("сервер вернул HTML-страницу вместо OPDS-каталога (возможно, каталог заблокирован провайдером или требует вход в браузере)")
	}
	return fmt.Errorf("не удалось разобрать XML OPDS-каталога: %w", err)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
