package hyphen

import (
	"strings"
	"testing"
)

func TestRussianHyphenation_Words(t *testing.T) {
	h := Russian()
	cases := []struct {
		word string
		want string
	}{
		{"молоко", "мо-ло-ко"},
		{"окно", "ок-но"},
		{"кошка", "кош-ка"},
		{"подъезд", "подъ-езд"},
		{"большой", "боль-шой"},
		{"майор", "май-ор"},
		{"программа", "про-грам-ма"},
		{"встреча", "встре-ча"},
		{"искусство", "ис-кус-ство"},
		{"перестройка", "пе-ре-строй-ка"},
		{"подводный", "под-вод-ный"},
		{"прикрыть", "при-крыть"},
		{"прекрасный", "пре-крас-ный"},
		{"ёлка", "ёл-ка"},
		{"Ёлка", "Ёл-ка"},
		{"принцип", "прин-цип"},
		{"карта", "кар-та"},
		{"чувство", "чув-ство"},
		{"семья", "семья"},
		{"вьюга", "вью-га"},
		{"моя", "моя"},
		{"дом", "дом"},
		{"мир", "мир"},
		{"СССР", "СССР"},
	}

	for _, tc := range cases {
		got := h.HyphenateWord(tc.word, "-")
		if got != tc.want {
			t.Errorf("HyphenateWord(%q) = %q, want %q", tc.word, got, tc.want)
		}
	}
}

func TestRussianHyphenation_TextPreservesPunctuationAndLatin(t *testing.T) {
	input := "Привет, world! Из-за тёмно-синего окна слышен шёпот (123)."
	got := Russian().HyphenateText(input, "&shy;")

	if !strings.Contains(got, "При&shy;вет, world!") {
		t.Errorf("unexpected result: %q", got)
	}
	if !strings.Contains(got, "тём&shy;но-си&shy;не&shy;го") {
		t.Errorf("expected compound hyphenated word to break parts properly, got: %q", got)
	}
	if !strings.Contains(got, "(123).") {
		t.Errorf("expected digits and punctuation preserved, got: %q", got)
	}
	// Strip marker must reconstruct exact input
	if strings.ReplaceAll(got, "&shy;", "") != input {
		t.Errorf("stripping &shy; did not match original text")
	}
}
