package reflection

import (
	"strings"
	"unicode"
)

var russianVowels = map[rune]bool{
	'а': true, 'е': true, 'и': true, 'о': true, 'у': true,
	'ы': true, 'э': true, 'ю': true, 'я': true,
}

var russianStopwords = map[string]struct{}{
	"и": {}, "в": {}, "во": {}, "не": {}, "что": {}, "он": {}, "на": {}, "я": {}, "с": {}, "со": {},
	"как": {}, "а": {}, "то": {}, "все": {}, "она": {}, "так": {}, "его": {}, "но": {}, "да": {}, "ты": {},
	"к": {}, "ко": {}, "у": {}, "же": {}, "вы": {}, "за": {}, "бы": {}, "по": {}, "только": {}, "ее": {},
	"мне": {}, "было": {}, "вот": {}, "от": {}, "меня": {}, "еще": {}, "нет": {}, "о": {}, "об": {}, "обо": {},
	"из": {}, "ему": {}, "теперь": {}, "когда": {}, "даже": {}, "ну": {}, "вдруг": {}, "ли": {}, "если": {},
	"уже": {}, "или": {}, "ни": {}, "быть": {}, "был": {}, "была": {}, "были": {}, "будет": {}, "будут": {},
	"него": {}, "до": {}, "вас": {}, "нибудь": {}, "опять": {}, "уж": {}, "вам": {}, "ведь": {}, "там": {},
	"потом": {}, "себя": {}, "ничего": {}, "ей": {}, "может": {}, "они": {}, "тут": {}, "где": {}, "есть": {},
	"надо": {}, "ней": {}, "для": {}, "мы": {}, "тебя": {}, "их": {}, "чем": {}, "сам": {}, "сама": {},
	"чтоб": {}, "чтобы": {}, "без": {}, "будто": {}, "чего": {}, "раз": {}, "тоже": {}, "себе": {}, "под": {},
	"ж": {}, "тогда": {}, "кто": {}, "этот": {}, "эта": {}, "это": {}, "эти": {}, "этого": {}, "этой": {},
	"этом": {}, "эту": {}, "того": {}, "тому": {}, "тем": {}, "том": {}, "тот": {}, "та": {}, "те": {},
	"потому": {}, "какой": {}, "какая": {}, "какое": {}, "какие": {}, "совсем": {}, "ним": {}, "здесь": {},
	"один": {}, "одна": {}, "одно": {}, "почти": {}, "мой": {}, "моя": {}, "мое": {}, "мои": {}, "нее": {},
	"сейчас": {}, "куда": {}, "зачем": {}, "всех": {}, "всем": {}, "всегда": {}, "никогда": {}, "можно": {},
	"при": {}, "наконец": {}, "два": {}, "две": {}, "три": {}, "другой": {}, "другая": {}, "другие": {},
	"хоть": {}, "хотя": {}, "после": {}, "над": {}, "больше": {}, "меньше": {}, "через": {}, "нас": {},
	"про": {}, "всего": {}, "них": {}, "много": {}, "мало": {}, "разве": {}, "впрочем": {}, "хорошо": {},
	"свой": {}, "своя": {}, "свое": {}, "свои": {}, "свою": {}, "своих": {}, "своим": {}, "своего": {},
	"своему": {}, "своем": {}, "перед": {}, "иногда": {}, "лучше": {}, "чуть": {}, "нельзя": {}, "такой": {},
	"такая": {}, "такое": {}, "такие": {}, "им": {}, "ими": {}, "более": {}, "менее": {}, "конечно": {},
	"всю": {}, "вся": {}, "весь": {}, "между": {}, "лишь": {}, "однако": {}, "также": {}, "который": {},
	"которая": {}, "которое": {}, "которые": {}, "которых": {}, "которой": {}, "которому": {}, "которым": {},
	"где-то": {}, "либо": {}, "именно": {}, "будем": {}, "этих": {}, "этим": {},
	"нам": {}, "вами": {}, "нами": {}, "кто-то": {}, "что-то": {}, "самый": {}, "самые": {},
	"самых": {}, "самая": {}, "самое": {}, "очень": {}, "просто": {}, "вокруг": {}, "рядом": {},
	"часто": {}, "нередко": {}, "обычно": {}, "порой": {}, "постоянно": {}, "ежедневно": {},
	"каждый": {}, "каждая": {}, "каждое": {}, "каждые": {}, "любой": {}, "любая": {}, "любое": {}, "любые": {},
	"the": {}, "and": {}, "for": {}, "that": {}, "this": {}, "with": {}, "from": {}, "are": {}, "was": {},
	"were": {}, "not": {}, "but": {}, "you": {}, "your": {}, "have": {}, "has": {}, "had": {}, "into": {},
}

var irregularMyaStems = map[string]string{
	"времен":  "врем",
	"имен":    "им",
	"знамен":  "знам",
	"племен":  "плем",
	"семен":   "сем",
	"бремен":  "брем",
	"пламен":  "плам",
	"стремен": "стрем",
	"темен":   "тем",
}

// NormalizeRussianText lowercases text and replaces 'ё'/'Ё' with 'е'.
func NormalizeRussianText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		if r == 'ё' {
			r = 'е'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// TokenizeWords splits normalized text into alphanumeric words of >= 2 runes, excluding stopwords.
func TokenizeWords(s string) []string {
	norm := NormalizeRussianText(s)
	tokens := make([]string, 0, 16)
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		w := cur.String()
		cur.Reset()
		if len([]rune(w)) < 2 {
			return
		}
		if _, stop := russianStopwords[w]; stop {
			return
		}
		tokens = append(tokens, w)
	}
	for _, r := range norm {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

// StemWord applies a Snowball/Porter-compatible Russian stemmer (plus basic English suffix trim).
func StemWord(raw string) string {
	word := NormalizeRussianText(strings.TrimSpace(raw))
	if word == "" {
		return ""
	}
	if !containsCyrillic(word) {
		return stemEnglishSimple(word)
	}
	if len([]rune(word)) <= 3 {
		return word
	}

	rvIdx, _, r2Idx := russianRegions(word)
	if rvIdx < 0 || rvIdx >= len(word) {
		return word
	}

	head := word[:rvIdx]
	rv := word[rvIdx:]

	// Step 1
	if next, ok := trimOneOfGroup(rv, []string{"вши", "вшись", "в"}, true); ok {
		rv = next
	} else if next, ok := trimOneOf(rv, []string{"ивши", "ившись", "ывши", "ывшись", "ив", "ыв"}); ok {
		rv = next
	} else {
		rv, _ = trimOneOf(rv, []string{"ся", "сь"})
		if next, ok := trimAdjectival(rv); ok {
			rv = next
		} else if next, ok := trimVerb(rv); ok {
			rv = next
		} else if next, ok := trimNoun(rv); ok {
			rv = next
		}
	}

	// Step 2: remove trailing "и" in RV
	rv = strings.TrimSuffix(rv, "и")

	word = head + rv

	// Step 3: derivational ("ость", "ост") inside R2
	if r2Idx >= 0 && r2Idx < len(word) {
		r2 := word[r2Idx:]
		if next, ok := trimOneOf(r2, []string{"ость", "ост"}); ok {
			word = word[:r2Idx] + next
		}
	}

	// Step 4: superlative + double "нн" / trailing "ь" inside RV
	if rvIdx < len(word) {
		rv = word[rvIdx:]
		if strings.HasSuffix(rv, "нн") {
			rv = strings.TrimSuffix(rv, "н")
		} else if next, ok := trimOneOf(rv, []string{"ейше", "ейш"}); ok {
			rv = strings.TrimSuffix(next, "н")
			if strings.HasSuffix(rv, "н") && strings.HasSuffix(next, "нн") {
				rv = strings.TrimSuffix(next, "н")
			}
		} else {
			rv = strings.TrimSuffix(rv, "ь")
		}
		word = word[:rvIdx] + rv
	}

	if canonical, ok := irregularMyaStems[word]; ok {
		word = canonical
	}
	return word
}

func containsCyrillic(s string) bool {
	for _, r := range s {
		if r >= 'а' && r <= 'я' {
			return true
		}
	}
	return false
}

func stemEnglishSimple(w string) string {
	for _, suf := range []string{"ational", "tional", "ization", "fulness", "ousness", "iveness", "ments", "ment", "ness", "ing", "ies", "ied", "ed", "es", "s"} {
		if len(w) > len(suf)+2 && strings.HasSuffix(w, suf) {
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}

func russianRegions(word string) (rv, r1, r2 int) {
	rv, r1, r2 = -1, -1, -1
	seenVowel := false
	seenR1Vowel := false
	seenR2Vowel := false

	for i, r := range word {
		isV := russianVowels[r]
		if rv < 0 && isV {
			rv = i + len(string(r))
		}
		if r1 < 0 {
			if seenVowel && !isV {
				r1 = i + len(string(r))
			} else if isV {
				seenVowel = true
			}
		} else if r2 < 0 {
			if seenR1Vowel && !isV {
				r2 = i + len(string(r))
			} else if isV {
				seenR1Vowel = true
			}
		}
		_ = seenR2Vowel
	}
	return rv, r1, r2
}

var (
	adjSuffixes = []string{
		"ее", "ие", "ые", "ое", "ими", "ыми", "ей", "ий", "ый", "ой",
		"ем", "им", "ым", "ом", "его", "ого", "ему", "ому", "их", "ых",
		"ую", "юю", "ая", "яя", "ою", "ею",
	}
	participleGroup1 = []string{"ем", "нн", "вш", "ющ", "щ"}
	participleGroup2 = []string{"ивш", "ывш", "ующ"}
	verbGroup1       = []string{
		"ла", "на", "ете", "йте", "ли", "й", "л", "ем", "н", "ло", "но", "ет", "ют", "ны", "ть", "ешь", "нно",
	}
	verbGroup2 = []string{
		"ила", "ыла", "ена", "ейте", "уйте", "ите", "или", "ыли", "ей", "уй", "ил", "ыл", "им", "ым",
		"ен", "ило", "ыло", "ено", "ят", "ует", "уют", "ит", "ыт", "ены", "ить", "ыть", "ишь", "ую", "ю",
	}
	nounSuffixes = []string{
		"иями", "ями", "ами", "ией", "иям", "ием", "иях", "ев", "ов", "ие", "ье", "еи", "ии", "ей", "ой",
		"ий", "ям", "ем", "ам", "ом", "ах", "ях", "ию", "ью", "ия", "ья", "а", "е", "и", "й", "о", "у",
		"ы", "ь", "ю", "я",
	}
)

func trimAdjectival(rv string) (string, bool) {
	base, ok := trimOneOf(rv, adjSuffixes)
	if !ok {
		return rv, false
	}
	if p, ok := trimOneOfGroup(base, participleGroup1, true); ok {
		return p, true
	}
	if p, ok := trimOneOf(base, participleGroup2); ok {
		return p, true
	}
	return base, true
}

func trimVerb(rv string) (string, bool) {
	if next, ok := trimOneOfGroup(rv, verbGroup1, true); ok {
		return next, true
	}
	return trimOneOf(rv, verbGroup2)
}

func trimNoun(rv string) (string, bool) {
	return trimOneOf(rv, nounSuffixes)
}

func trimOneOf(s string, suffixes []string) (string, bool) {
	for _, suf := range suffixes {
		if strings.HasSuffix(s, suf) {
			return strings.TrimSuffix(s, suf), true
		}
	}
	return s, false
}

func trimOneOfGroup(s string, suffixes []string, requireAYa bool) (string, bool) {
	for _, suf := range suffixes {
		if !strings.HasSuffix(s, suf) {
			continue
		}
		prefix := strings.TrimSuffix(s, suf)
		if !requireAYa {
			return prefix, true
		}
		if strings.HasSuffix(prefix, "а") || strings.HasSuffix(prefix, "я") {
			return prefix, true
		}
	}
	return s, false
}

// ExtractCharTrigrams returns padded character 3-grams for words >= 4 runes to capture typos and root variations.
func ExtractCharTrigrams(word string) []string {
	r := []rune(NormalizeRussianText(word))
	if len(r) < 4 {
		return nil
	}
	padded := make([]rune, 0, len(r)+2)
	padded = append(padded, '^')
	padded = append(padded, r...)
	padded = append(padded, '$')
	out := make([]string, 0, len(padded)-2)
	for i := 0; i <= len(padded)-3; i++ {
		out = append(out, string(padded[i:i+3]))
	}
	return out
}

// DamerauLevenshteinAtMostOne checks whether two rune slices differ by at most 1 edit
// (single substitution, insertion, deletion, or adjacent transposition).
func DamerauLevenshteinAtMostOne(a, b string) bool {
	if a == b {
		return true
	}
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	diff := la - lb
	if diff < -1 || diff > 1 {
		return false
	}
	if la == lb {
		mismatches := 0
		firstMismatch := -1
		for i := 0; i < la; i++ {
			if ra[i] != rb[i] {
				mismatches++
				if mismatches == 1 {
					firstMismatch = i
				} else if mismatches == 2 && i == firstMismatch+1 &&
					ra[firstMismatch] == rb[i] && ra[i] == rb[firstMismatch] {
					// adjacent transposition counts as 1 edit; ensure rest matches
					for j := i + 1; j < la; j++ {
						if ra[j] != rb[j] {
							return false
						}
					}
					return true
				} else {
					return false
				}
			}
		}
		return mismatches <= 1
	}

	// Ensure ra is the shorter slice (len(rb) == len(ra) + 1)
	if la > lb {
		ra, rb = rb, ra
		la, lb = lb, la
	}
	i, j := 0, 0
	skipped := false
	for i < la && j < lb {
		if ra[i] == rb[j] {
			i++
			j++
			continue
		}
		if skipped {
			return false
		}
		skipped = true
		j++
	}
	return true
}
