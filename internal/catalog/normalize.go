package catalog

import (
	"regexp"
	"strings"
)

var (
	reBadTitleChars = regexp.MustCompile(`[\$<>|/\*\?]`)
	reMultiSpace    = regexp.MustCompile(`\s+`)
	reLeadingZeros  = regexp.MustCompile(`^0+(\d+)$`)
)

var fb2GenreRuMap = map[string]string{
	"boyar_anime":        "бояръ-аниме",
	"boyar-anime":        "бояръ-аниме",
	"popadancy":          "попаданцы",
	"popadanc":           "попаданцы",
	"network_literature": "сетевая литература",
	"sf":                 "научная фантастика",
	"sf_etc":             "фантастика",
	"sf_fantasy":         "фэнтези",
	"sf_heroic":          "героическая фантастика",
	"sf_action":          "боевая фантастика",
	"sf_space":           "космическая фантастика",
	"sf_litrpg":          "ЛитРПГ",
	"litrpg":             "ЛитРПГ",
	"realrpg":            "РеалРПГ",
	"sf_cyberpunk":       "киберпанк",
	"sf_postapocalyptic": "постапокалипсис",
	"sf_social":          "социальная фантастика",
	"sf_history":         "альтернативная история",
	"sf_mystic":          "мистика",
	"sf_horror":          "ужасы",
	"sf_humor":           "юмористическая фантастика",
	"sf_detective":       "фантастический детектив",
	"sf_epic":            "эпическая фантастика",
	"fairy_tale":         "сказка",
	"detective":          "детектив",
	"det_action":         "боевик",
	"det_classic":        "классический детектив",
	"det_crime":          "криминальный детектив",
	"det_espionage":      "шпионский детектив",
	"det_hard":           "крутой детектив",
	"det_history":        "исторический детектив",
	"det_irony":          "иронический детектив",
	"det_maniac":         "маньяки",
	"det_police":         "полицейский детектив",
	"det_political":      "политический детектив",
	"thriller":           "триллер",
	"adventure":          "приключения",
	"adv_animal":         "о животных",
	"adv_geo":            "путешествия и география",
	"adv_history":        "исторические приключения",
	"adv_indian":         "вестерн",
	"adv_maritime":       "морские приключения",
	"adv_western":        "вестерн",
	"love":               "любовный роман",
	"love_contemporary":  "современный любовный роман",
	"love_detective":     "остросюжетный любовный роман",
	"love_erotica":       "эротика",
	"love_history":       "исторический любовный роман",
	"love_sf":            "любовная фантастика",
	"love_short":         "короткий любовный роман",
	"prose":              "проза",
	"prose_classic":      "классическая проза",
	"prose_contemporary": "современная проза",
	"prose_counter":      "контркультура",
	"prose_history":      "историческая проза",
	"prose_military":     "военная проза",
	"prose_rus_classic":  "русская классика",
	"prose_su_classics":  "советская классика",
	"humor":              "юмор",
	"humor_anecdote":     "анекдоты",
	"humor_fantasy":      "юмористическое фэнтези",
	"humor_prose":        "юмористическая проза",
	"humor_verse":        "юмористические стихи",
	"poetry":             "поэзия",
	"dramaturgy":         "драматургия",
	"antique":            "античная литература",
	"antique_ant":        "античная литература",
	"antique_east":       "древневосточная литература",
	"antique_european":   "европейская старинная литература",
	"antique_myths":      "мифы и легенды",
	"antique_russian":    "древнерусская литература",
	"child_adv":          "детские приключения",
	"child_det":          "детские остросюжетные",
	"child_education":    "детская образовательная литература",
	"child_prose":        "детская проза",
	"child_sf":           "детская фантастика",
	"child_tale":         "сказки",
	"child_verse":        "детские стихи",
	"children":           "детская литература",
	"sci_biology":        "биология",
	"sci_chem":           "химия",
	"sci_culture":        "культурология",
	"sci_history":        "история",
	"sci_juris":          "юриспруденция",
	"sci_linguistic":     "языкознание",
	"sci_math":           "математика",
	"sci_medicine":       "медицина",
	"sci_philosophy":     "философия",
	"sci_phys":           "физика",
	"sci_politics":       "политика",
	"sci_psychology":     "психология",
	"sci_religion":       "религиоведение",
	"sci_tech":           "технические науки",
	"science":            "научная литература",
	"comp_db":            "базы данных",
	"comp_hard":          "компьютерное железо",
	"comp_osnet":         "ОС и сети",
	"comp_programming":   "программирование",
	"comp_soft":          "программы",
	"comp_www":           "интернет",
	"computers":          "околокомпьютерная литература",
	"ref_dict":           "словари",
	"ref_encyc":          "энциклопедии",
	"ref_guide":          "руководства",
	"ref_ref":            "справочники",
	"reference":          "справочная литература",
	"nonf_biography":     "биографии и мемуары",
	"nonf_criticism":     "критика",
	"nonf_publicism":     "публицистика",
	"nonfiction":         "документальная литература",
	"religion":           "религия",
	"religion_esoterics": "эзотерика",
	"religion_rel":       "религия",
	"religion_self":      "самосовершенствование",
	"home":               "домоводство",
	"home_cooking":       "кулинария",
	"home_crafts":        "хобби и ремёсла",
	"home_diy":           "сделай сам",
	"home_entertain":     "развлечения",
	"home_garden":        "сад и огород",
	"home_health":        "здоровье",
	"home_pets":          "домашние животные",
	"home_sex":           "эротика и секс",
	"home_sport":         "спорт",
}

// TranslateGenreRu converts standard FB2 Latin genre codes into readable Russian labels.
func TranslateGenreRu(raw string) string {
	gt := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if gt == "" {
		return ""
	}
	normKey := strings.ToLower(strings.ReplaceAll(gt, "-", "_"))
	if ru, ok := fb2GenreRuMap[normKey]; ok {
		return ru
	}
	if ru, ok := fb2GenreRuMap[strings.ToLower(gt)]; ok {
		return ru
	}
	return gt
}

// CleanTitle removes invalid filename/catalog characters and collapses whitespace.
func CleanTitle(rawTitle string) string {
	cleaned := reBadTitleChars.ReplaceAllString(rawTitle, "")
	cleaned = reMultiSpace.ReplaceAllString(cleaned, " ")
	return strings.TrimSpace(cleaned)
}

// DeduplicateGenres translates FB2 genre codes to Russian, trims items and removes duplicates preserving order.
func DeduplicateGenres(rawGenres []string) []string {
	out := make([]string, 0, len(rawGenres))
	seen := make(map[string]struct{}, len(rawGenres))
	for _, g := range rawGenres {
		gt := TranslateGenreRu(g)
		if gt == "" {
			continue
		}
		key := strings.ToLower(gt)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, gt)
	}
	return out
}

// NormalizeSequence strips leading zeros from sequence numbers and formats display string.
func NormalizeSequence(seqName, rawNum string) (cleanNum string, display string) {
	name := strings.Join(strings.Fields(strings.TrimSpace(seqName)), " ")
	num := strings.TrimSpace(rawNum)
	if name != "" && reLeadingZeros.MatchString(num) {
		num = reLeadingZeros.ReplaceAllString(num, "$1")
	}
	if name == "" {
		return num, ""
	}
	if num != "" {
		return num, name + " (#" + num + ")"
	}
	return "", name
}
