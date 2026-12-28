package langlayer

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
)

// Embedded English General American IPA dictionary derived from the
// CMU Pronouncing Dictionary (cmudict, BSD-2-Clause License,
// https://github.com/cmusphinx/cmudict).
//
// Format: gzip-compressed sorted TSV ("word\t/ipa/\n").
//
//go:embed en_ipa.tsv.gz
var rawEnglishIPAGz []byte

var (
	ipaDictOnce sync.Once
	ipaDict     map[string]string
)

func loadIPADict() map[string]string {
	ipaDictOnce.Do(func() {
		m := make(map[string]string, 130000)
		if len(rawEnglishIPAGz) == 0 {
			ipaDict = m
			return
		}
		gr, err := gzip.NewReader(bytes.NewReader(rawEnglishIPAGz))
		if err != nil {
			ipaDict = m
			return
		}
		defer gr.Close()

		scanner := bufio.NewScanner(gr)
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			tab := strings.IndexByte(line, '\t')
			if tab <= 0 || tab+1 >= len(line) {
				continue
			}
			word := line[:tab]
			ipa := line[tab+1:]
			if _, exists := m[word]; !exists {
				m[word] = ipa
			}
		}
		ipaDict = m
	})
	return ipaDict
}

// IPADictSize returns the number of English entries in the embedded offline IPA dictionary.
func IPADictSize() int {
	return len(loadIPADict())
}

func lookupSingleWordIPA(word string) (string, bool) {
	dict := loadIPADict()
	w := strings.ToLower(strings.TrimSpace(word))
	w = strings.ReplaceAll(w, "’", "'")
	w = strings.Trim(w, `"'.,!?;:()[]`)
	if w == "" {
		return "", false
	}
	if ipa, ok := dict[w]; ok {
		return ipa, true
	}
	if strings.ContainsRune(w, '\'') {
		if ipa, ok := dict[strings.ReplaceAll(w, "'", "")]; ok {
			return ipa, true
		}
	}
	// Light fallback for common inflected forms missing directly in CMUdict.
	for _, suf := range []string{"'s", "es", "s", "ed", "ing"} {
		if strings.HasSuffix(w, suf) && len(w) > len(suf)+2 {
			base := w[:len(w)-len(suf)]
			if ipa, ok := dict[base]; ok {
				return ipa, true
			}
		}
	}
	return "", false
}

// LookupEnglishIPA returns a dictionary-exact General American IPA string (e.g. "/hændz/")
// for a single English word or a 2-word collocation.
func LookupEnglishIPA(targetText string) (string, bool) {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(targetText)))
	if len(words) == 0 {
		return "", false
	}
	if len(words) == 1 {
		return lookupSingleWordIPA(words[0])
	}
	parts := make([]string, 0, len(words))
	for _, w := range words {
		ipa, ok := lookupSingleWordIPA(w)
		if !ok {
			return "", false
		}
		inner := strings.TrimSpace(strings.Trim(ipa, "/[]"))
		if inner == "" {
			return "", false
		}
		parts = append(parts, inner)
	}
	return "/" + strings.Join(parts, " ") + "/", true
}

// ResolveEnglishIPA prefers the embedded CMUdict offline IPA dictionary over LLM output,
// falling back to sanitizeEnglishIPA only when a word is absent from the dictionary.
func ResolveEnglishIPA(rawIPA, targetText string) string {
	if ipa, ok := LookupEnglishIPA(targetText); ok {
		return ipa
	}
	return sanitizeEnglishIPA(rawIPA, targetText)
}
