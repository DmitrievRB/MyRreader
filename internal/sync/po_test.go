package sync

import (
	"bytes"
	"testing"

	"MyRreader/internal/models"
)

func TestParseAndFormatPo_RealMoonSample(t *testing.T) {
	realSample := []byte("1789829259906*8@0#15099:42.7%")
	pos, err := ParsePo(realSample)
	if err != nil {
		t.Fatalf("ParsePo(real) failed: %v", err)
	}
	if pos.TimestampMs != 1789829259906 || pos.Chapter != 8 || pos.SplitIndex != 0 || pos.CharOffset != 15099 || pos.Percent != 42.7 {
		t.Fatalf("unexpected parsed PoPosition: %+v", pos)
	}

	formatted := FormatPo(pos)
	if !bytes.Equal(formatted, realSample) {
		t.Fatalf("roundtrip mismatch: got %q, want %q", string(formatted), string(realSample))
	}
}

func TestParsePo_EdgeCases(t *testing.T) {
	// UTF-8 BOM + whitespace + comma decimal
	pos, err := ParsePo([]byte("\xEF\xBB\xBF 1789829259906*0@1#250:12,5%\r\n"))
	if err != nil {
		t.Fatalf("ParsePo(BOM/comma) failed: %v", err)
	}
	if pos.Chapter != 0 || pos.SplitIndex != 1 || pos.CharOffset != 250 || pos.Percent != 12.5 {
		t.Fatalf("unexpected parsed edge PoPosition: %+v", pos)
	}

	for _, bad := range []string{"", "invalid", "123*1@0", "-1*1@0#10:5%", "123*1@0#10:abc%"} {
		if _, err := ParsePo([]byte(bad)); err == nil {
			t.Errorf("expected ParsePo(%q) to fail", bad)
		}
	}
}

func TestPoFilenames(t *testing.T) {
	if got := PoFilenameForBook("09 Закон джунглей. Книга 9.fb2.zip"); got != "09 Закон джунглей. Книга 9.fb2.zip.po" {
		t.Fatalf("unexpected PoFilenameForBook: %q", got)
	}
	if got := BookFilenameFromPo("09 Закон джунглей. Книга 9.fb2.zip.po"); got != "09 Закон джунглей. Книга 9.fb2.zip" {
		t.Fatalf("unexpected BookFilenameFromPo: %q", got)
	}
	if got := BookFilenameFromPo("notes.txt"); got != "" {
		t.Fatalf("expected empty BookFilenameFromPo for non-.po, got %q", got)
	}
}

func TestResolvePoPosition_ChapterVsPercentFallback(t *testing.T) {
	chapters := []models.ChapterSummary{
		{Index: 0, StartChar: 0, CharLength: 1000},
		{Index: 1, StartChar: 1000, CharLength: 1000},
		{Index: 2, StartChar: 2000, CharLength: 1000},
		{Index: 3, StartChar: 3000, CharLength: 1000},
	}
	total := 4000

	// 1. Within 3% tolerance -> trusts chapter_idx + char_offset
	res1 := ResolvePoPosition(PoPosition{Chapter: 1, CharOffset: 500, Percent: 38.0}, chapters, total)
	if res1.UsedPercentFallback || res1.ChapterIdx != 1 || res1.CharOffset != 500 {
		t.Fatalf("expected chapter_idx match within 3%%, got %+v", res1)
	}

	// 2. Divergence > 3% (chapter 0 offset 100 = 2.5%, but Moon percent = 65.0%) -> fallback to percent
	res2 := ResolvePoPosition(PoPosition{Chapter: 0, CharOffset: 100, Percent: 65.0}, chapters, total)
	if !res2.UsedPercentFallback {
		t.Fatalf("expected percent fallback when divergence > 3%%, got %+v", res2)
	}
	// 65% of 4000 = 2600 -> chapter 2, offset 600
	if res2.ChapterIdx != 2 || res2.CharOffset != 600 || res2.ProgressPercent != 65.0 {
		t.Fatalf("unexpected percent fallback target: %+v", res2)
	}

	// 3. Out-of-range chapter -> fallback to percent
	res3 := ResolvePoPosition(PoPosition{Chapter: 99, CharOffset: 10, Percent: 80.0}, chapters, total)
	if !res3.UsedPercentFallback || res3.ChapterIdx != 3 || res3.CharOffset != 200 {
		t.Fatalf("expected fallback for out-of-range chapter, got %+v", res3)
	}
}
