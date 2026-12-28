package db

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"MyRreader/internal/models"
)

func sanitizeMarkdownFilename(raw string, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = fallback
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		out = fallback
	}
	if len([]rune(out)) > 64 {
		runes := []rune(out)
		out = string(runes[:64])
	}
	return out + ".md"
}

func quoteStatusLabelRu(status string) string {
	switch status {
	case models.QuoteStatusInbox:
		return "Входящие"
	case models.QuoteStatusProcessed:
		return "Обработана"
	case models.QuoteStatusRepository:
		return "Выводы"
	case models.QuoteStatusArchive:
		return "Архив"
	default:
		return status
	}
}

func quoteMatchesFilters(q models.Quote, role, status string, bookID int64) bool {
	if q.Kind != models.QuoteKindQuote {
		return false
	}
	if role != "" && q.Role != role {
		return false
	}
	if status != "" && q.Status != status {
		return false
	}
	if bookID > 0 && q.BookID != bookID {
		return false
	}
	return true
}

func parseNoteTags(tagsJSON string) []string {
	if strings.TrimSpace(tagsJSON) == "" {
		return nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
		return nil
	}
	return tags
}

// BuildQuotesMarkdown exports a tag, meta-tag, or filtered quote selection to structured Markdown.
func (r *Repository) BuildQuotesMarkdown(req models.MarkdownExportRequest) (models.MarkdownExportResult, error) {
	scope := strings.TrimSpace(strings.ToLower(req.Scope))
	if scope == "" {
		if req.MetaTagID > 0 {
			scope = "metatag"
		} else if strings.TrimSpace(req.Tag) != "" {
			scope = "tag"
		} else {
			scope = "all"
		}
	}

	roleFilter := strings.TrimSpace(req.Role)
	statusFilter := strings.TrimSpace(req.Status)
	allTags, err := r.ListQuoteTags(false)
	if err != nil {
		return models.MarkdownExportResult{}, err
	}
	tagByNorm := make(map[string]models.QuoteTag, len(allTags))
	tagByID := make(map[int64]models.QuoteTag, len(allTags))
	for _, t := range allTags {
		tagByNorm[t.NormalizedName] = t
		tagByID[t.ID] = t
	}

	var title string
	var filename string
	var memberDisplayTags []string
	var anchorTag *models.QuoteTag
	targetNormSet := make(map[string]struct{})
	selectedQuotes := make([]models.Quote, 0)

	switch scope {
	case "tag":
		norm := models.NormalizeTagName(req.Tag)
		if norm == "" {
			return models.MarkdownExportResult{}, ErrEmptyTagName
		}
		targetNormSet[norm] = struct{}{}
		display := models.CleanTagDisplay(req.Tag)
		if t, ok := tagByNorm[norm]; ok {
			display = t.Name
			if t.IsAnchor {
				copyTag := t
				anchorTag = &copyTag
			}
		}
		title = fmt.Sprintf("Подборка по тегу #%s", display)
		filename = sanitizeMarkdownFilename("myreader-tag-"+norm, "myreader-tag")

		rawQuotes, err := r.ListQuotes(models.QuoteFilter{
			BookID: req.BookID,
			Kind:   models.QuoteKindQuote,
			Role:   roleFilter,
			Status: statusFilter,
			Tag:    norm,
		})
		if err != nil {
			return models.MarkdownExportResult{}, err
		}
		selectedQuotes = append(selectedQuotes, rawQuotes...)

	case "metatag":
		if req.MetaTagID <= 0 {
			return models.MarkdownExportResult{}, fmt.Errorf("metaTagId is required for metatag export")
		}
		metaTags, err := r.ListMetaTags()
		if err != nil {
			return models.MarkdownExportResult{}, err
		}
		var found *models.MetaTag
		for i := range metaTags {
			if metaTags[i].ID == req.MetaTagID {
				found = &metaTags[i]
				break
			}
		}
		if found == nil {
			return models.MarkdownExportResult{}, fmt.Errorf("meta-tag %d not found", req.MetaTagID)
		}
		targetNormSet[found.NormalizedName] = struct{}{}
		for _, tid := range found.MemberTagIDs {
			if t, ok := tagByID[tid]; ok {
				targetNormSet[t.NormalizedName] = struct{}{}
				memberDisplayTags = append(memberDisplayTags, "#"+t.Name)
			}
		}
		title = fmt.Sprintf("Подборка по метатегу «%s»", found.Name)
		filename = sanitizeMarkdownFilename("myreader-metatag-"+found.NormalizedName, "myreader-metatag")

		allQuotes, err := r.ListQuotes(models.QuoteFilter{
			BookID: req.BookID,
			Kind:   models.QuoteKindQuote,
			Role:   roleFilter,
			Status: statusFilter,
		})
		if err != nil {
			return models.MarkdownExportResult{}, err
		}
		for _, q := range allQuotes {
			matched := false
			for _, qt := range q.Tags {
				if _, ok := targetNormSet[qt.NormalizedName]; ok {
					matched = true
					break
				}
			}
			if matched {
				selectedQuotes = append(selectedQuotes, q)
			}
		}

	default:
		title = "Картотека цитат MyReader"
		if statusFilter != "" {
			title = fmt.Sprintf("Картотека: %s", quoteStatusLabelRu(statusFilter))
		}
		filename = sanitizeMarkdownFilename("myreader-quotes-"+statusFilter, "myreader-quotes")
		allQuotes, err := r.ListQuotes(models.QuoteFilter{
			BookID: req.BookID,
			Kind:   models.QuoteKindQuote,
			Role:   roleFilter,
			Status: statusFilter,
			Tag:    req.Tag,
		})
		if err != nil {
			return models.MarkdownExportResult{}, err
		}
		selectedQuotes = append(selectedQuotes, allQuotes...)
	}

	filtered := make([]models.Quote, 0, len(selectedQuotes))
	yellow := make([]models.Quote, 0)
	green := make([]models.Quote, 0)
	red := make([]models.Quote, 0)
	for _, q := range selectedQuotes {
		if !quoteMatchesFilters(q, roleFilter, statusFilter, req.BookID) {
			continue
		}
		filtered = append(filtered, q)
		switch q.Role {
		case models.QuoteRoleGreen:
			green = append(green, q)
		case models.QuoteRoleRed:
			red = append(red, q)
		default:
			yellow = append(yellow, q)
		}
	}

	allNotes, err := r.ListReflectionNotes("")
	if err != nil {
		return models.MarkdownExportResult{}, err
	}
	matchingNotes := make([]models.ReflectionNote, 0)
	for _, n := range allNotes {
		if len(targetNormSet) == 0 {
			matchingNotes = append(matchingNotes, n)
			continue
		}
		nTags := parseNoteTags(n.TagsJSON)
		for _, nt := range nTags {
			if _, ok := targetNormSet[models.NormalizeTagName(nt)]; ok {
				matchingNotes = append(matchingNotes, n)
				break
			}
		}
	}

	var md strings.Builder
	md.WriteString("# ")
	md.WriteString(title)
	md.WriteString("\n\n")
	md.WriteString(fmt.Sprintf("- **Экспортировано:** %s\n", time.Now().Format("2006-01-02 15:04")))
	md.WriteString(fmt.Sprintf("- **Цитат:** %d (🟡 %d · 🟢 %d · 🔴 %d)\n", len(filtered), len(yellow), len(green), len(red)))
	if len(memberDisplayTags) > 0 {
		md.WriteString(fmt.Sprintf("- **Включённые теги:** %s\n", strings.Join(memberDisplayTags, ", ")))
	}
	if statusFilter != "" {
		md.WriteString(fmt.Sprintf("- **Фильтр статуса:** %s\n", quoteStatusLabelRu(statusFilter)))
	}
	md.WriteString("\n")

	if anchorTag != nil {
		md.WriteString("## 🏷️ Тег-якорь в книге\n\n")
		if anchorTag.AnchorExcerpt != "" {
			md.WriteString(fmt.Sprintf("> «%s»\n\n", anchorTag.AnchorExcerpt))
		}
		md.WriteString(fmt.Sprintf("- Тег: `#%s` · Глава %d (смещение %d)\n\n", anchorTag.Name, anchorTag.AnchorChapterIdx+1, anchorTag.AnchorCharOffset))
	}

	writeRoleSection := func(heading string, items []models.Quote) {
		if len(items) == 0 {
			return
		}
		md.WriteString("## ")
		md.WriteString(heading)
		md.WriteString(fmt.Sprintf(" (%d)\n\n", len(items)))
		for _, q := range items {
			md.WriteString(fmt.Sprintf("> «%s»\n", strings.TrimSpace(q.Text)))
			if req.IncludeContext && (strings.TrimSpace(q.ContextBefore) != "" || strings.TrimSpace(q.ContextAfter) != "") {
				md.WriteString(">\n")
				if strings.TrimSpace(q.ContextBefore) != "" {
					md.WriteString(fmt.Sprintf("> *Контекст до:* %s\n", strings.TrimSpace(q.ContextBefore)))
				}
				if strings.TrimSpace(q.ContextAfter) != "" {
					md.WriteString(fmt.Sprintf("> *Контекст после:* %s\n", strings.TrimSpace(q.ContextAfter)))
				}
			}
			md.WriteString("\n")
			if strings.TrimSpace(q.Comment) != "" {
				md.WriteString(fmt.Sprintf("**Комментарий:** %s\n\n", strings.TrimSpace(q.Comment)))
			}
			bookDesc := strings.TrimSpace(q.BookTitle)
			if bookDesc == "" {
				bookDesc = strings.TrimSpace(q.BookFilename)
			}
			if bookDesc == "" {
				bookDesc = "Книга не привязана"
			}
			if strings.TrimSpace(q.BookAuthor) != "" {
				bookDesc = strings.TrimSpace(q.BookAuthor) + " — «" + bookDesc + "»"
			} else {
				bookDesc = "«" + bookDesc + "»"
			}
			tagLabels := make([]string, 0, len(q.Tags))
			for _, t := range q.Tags {
				tagLabels = append(tagLabels, "#"+t.Name)
			}
			md.WriteString(fmt.Sprintf("— *%s* · Глава %d · %.1f%% · %s", bookDesc, q.ChapterIdx+1, q.ProgressPct, quoteStatusLabelRu(q.Status)))
			if len(tagLabels) > 0 {
				md.WriteString(" · ")
				md.WriteString(strings.Join(tagLabels, " "))
			}
			md.WriteString("\n\n---\n\n")
		}
	}

	writeRoleSection("🟡 Цитаты и контекст", yellow)
	writeRoleSection("🟢 Факты и аргументы «За»", green)
	writeRoleSection("🔴 Спорные моменты / «Против»", red)

	if len(filtered) == 0 {
		md.WriteString("*По выбранным параметрам цитаты не найдены.*\n\n")
	}

	if len(matchingNotes) > 0 {
		md.WriteString(fmt.Sprintf("## 📜 Выводы и заметки (%d)\n\n", len(matchingNotes)))
		for _, n := range matchingNotes {
			md.WriteString(fmt.Sprintf("### %s (%s)\n\n", n.Title, quoteStatusLabelRu(n.Status)))
			if strings.TrimSpace(n.Body) != "" {
				md.WriteString(strings.TrimSpace(n.Body))
				md.WriteString("\n\n")
			}
			nTags := parseNoteTags(n.TagsJSON)
			if len(nTags) > 0 {
				prefixed := make([]string, 0, len(nTags))
				for _, t := range nTags {
					prefixed = append(prefixed, "#"+t)
				}
				md.WriteString("Теги: ")
				md.WriteString(strings.Join(prefixed, " "))
				md.WriteString("\n\n")
			}
		}
	}

	return models.MarkdownExportResult{
		Filename:   filename,
		Title:      title,
		Markdown:   strings.TrimRight(md.String(), "\n") + "\n",
		QuoteCount: len(filtered),
	}, nil
}
