package hyphen

// Note: 'ё' is normalized to 'е' during trie lookup in hyphen.go.
var (
	ruVowels     = []rune{'а', 'е', 'и', 'о', 'у', 'ы', 'э', 'ю', 'я'}
	ruConsonants = []rune{'б', 'в', 'г', 'д', 'ж', 'з', 'к', 'л', 'м', 'н', 'п', 'р', 'с', 'т', 'ф', 'х', 'ц', 'ч', 'ш', 'щ'}
	ruSonorants  = map[rune]bool{'р': true, 'л': true, 'м': true, 'н': true}
	ruLiquidNext = map[rune]bool{'р': true, 'л': true, 'в': true}
)

// buildRussianPatterns constructs weighted Knuth-Liang patterns encoding Russian
// syllabification, doubled consonants, sonorant clusters, signs (ь/ъ/й), and prefixes.
func buildRussianPatterns() []string {
	// Preallocate comfortably (~2500 patterns)
	pats := make([]string, 0, 2600)

	// 1. Never break before ь, ъ, й, or before a consonant bound to ь/ъ; allow break after them.
	pats = append(pats, "6ь5", "6ъ5", "6й5")
	for _, c := range ruConsonants {
		pats = append(pats, "4"+string(c)+"6ь5", "4"+string(c)+"6ъ5")
	}

	// 2. Break between two adjacent vowels (e.g., на-ука, по-эт, те-атр).
	for _, v1 := range ruVowels {
		for _, v2 := range ruVowels {
			pats = append(pats, string(v1)+"1"+string(v2))
		}
	}

	// 3. Open syllable rule before single consonant followed by vowel: V 3 C 2 V (мо-ло-ко, во-да).
	for _, v := range ruVowels {
		for _, c := range ruConsonants {
			pats = append(pats, string(v)+"3"+string(c)+"2")
		}
	}

	// 4. Consonant clusters after a vowel: V C1 C2.
	for _, v := range ruVowels {
		for _, c1 := range ruConsonants {
			for _, c2 := range ruConsonants {
				if c1 == c2 {
					// Doubled consonants handled globally below with 4C5C.
					continue
				}
				if ruSonorants[c1] {
					// Keep sonorant with preceding vowel: кар-та, пал-ка, бан-ка, лам-па.
					pats = append(pats, string(v)+"4"+string(c1)+"5"+string(c2))
				} else {
					// General two-consonant split: ок-но, кош-ка, вет-ка, сес-тра.
					pats = append(pats, string(v)+"4"+string(c1)+"3"+string(c2))
				}
			}
		}
	}

	// 5. Doubled consonants always split between the pair: 4 C 5 C (ван-на, про-грам-ма).
	for _, c := range ruConsonants {
		pats = append(pats, "4"+string(c)+"5"+string(c))
	}

	// 6. Multi-consonant suffix/root clusters common in Russian: -ств-, -ск-, -шн-, -чн-.
	pats = append(pats,
		"4с5тв", "4н5ст", "4в5ст", "4р5ст", "4л5ст",
		"4р5дц", "4л5нц", "4н5тс", "4д5ст", "4т5ст",
		"4ч5к", "4ш5к", "4т5к", "4н5к", "4р5к", "4л5к", "4м5к",
		"4с5к", "4н5н", "4ч5н", "4ш5н",
	)

	// 7. Common Russian prefixes before consonant clusters (higher priority 5 beats 4).
	consonantPrefixes := []string{
		".под", ".над", ".пред", ".раз", ".рас", ".без", ".бес",
		".воз", ".вос", ".из", ".ис", ".об", ".от",
		".сверх", ".контр", ".транс", ".меж", ".супер", ".гипер", ".анти", ".пост",
	}
	for _, pref := range consonantPrefixes {
		for _, c := range ruConsonants {
			pats = append(pats, pref+"5"+string(c))
		}
	}

	// Vowel-ending prefixes before onset consonant clusters (e.g. при-крыть, про-стран-ство, пе-ре-строй-ка).
	vowelPrefixes := []string{".при", ".про", ".пре", ".пере"}
	for _, pref := range vowelPrefixes {
		for _, c1 := range ruConsonants {
			if ruSonorants[c1] {
				continue
			}
			for _, c2 := range ruConsonants {
				if ruLiquidNext[c2] || (c1 == 'с' && (c2 == 'т' || c2 == 'к' || c2 == 'п' || c2 == 'м' || c2 == 'н' || c2 == 'л')) {
					pats = append(pats, pref+"5"+string(c1)+string(c2))
				}
			}
		}
	}

	return pats
}
