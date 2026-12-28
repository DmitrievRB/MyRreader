package sync

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"MyRreader/internal/models"
)

const PercentDivergenceThreshold = 3.0

// PoPosition represents a parsed Moon+ Reader .po reading position file.
// Real format verified against Moon+ Reader: "<timestamp_ms>*<chapter>@<split>#<char_offset>:<percent>%"
// Example: "1789829259906*8@0#15099:42.7%"
type PoPosition struct {
	TimestampMs int64   `json:"timestampMs"`
	Chapter     int     `json:"chapter"`
	SplitIndex  int     `json:"splitIndex"`
	CharOffset  int     `json:"charOffset"`
	Percent     float64 `json:"percent"`
	Raw         string  `json:"raw"`
}

// ResolvedPosition is the result of mapping a Moon+ Reader .po position onto MyRreader chapters
// using chapter_idx + >3% progress_percent sanity fallback (ADR-003).
type ResolvedPosition struct {
	ChapterIdx          int     `json:"chapterIdx"`
	CharOffset          int     `json:"charOffset"`
	ProgressPercent     float64 `json:"progressPercent"`
	UsedPercentFallback bool    `json:"usedPercentFallback"`
	DivergencePercent   float64 `json:"divergencePercent"`
}

// ParsePo parses a Moon+ Reader .po payload.
func ParsePo(data []byte) (PoPosition, error) {
	cleaned := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	raw := strings.TrimSpace(string(cleaned))
	if raw == "" {
		return PoPosition{}, errors.New("пустой .po файл")
	}

	starIdx := strings.IndexByte(raw, '*')
	atIdx := strings.IndexByte(raw, '@')
	hashIdx := strings.IndexByte(raw, '#')
	colonIdx := strings.IndexByte(raw, ':')

	if starIdx <= 0 || atIdx <= starIdx+1 || hashIdx <= atIdx+1 || colonIdx <= hashIdx+1 {
		return PoPosition{}, fmt.Errorf("некорректный формат .po: %q", raw)
	}

	tsStr := strings.TrimSpace(raw[:starIdx])
	chapStr := strings.TrimSpace(raw[starIdx+1 : atIdx])
	splitStr := strings.TrimSpace(raw[atIdx+1 : hashIdx])
	offStr := strings.TrimSpace(raw[hashIdx+1 : colonIdx])
	rest := strings.TrimSpace(raw[colonIdx+1:])

	if pctIdx := strings.IndexByte(rest, '%'); pctIdx >= 0 {
		rest = rest[:pctIdx]
	}
	rest = strings.ReplaceAll(strings.TrimSpace(rest), ",", ".")

	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || ts < 0 {
		return PoPosition{}, fmt.Errorf("некорректный timestamp в .po: %q", tsStr)
	}
	chap, err := strconv.Atoi(chapStr)
	if err != nil || chap < 0 {
		return PoPosition{}, fmt.Errorf("некорректный chapter в .po: %q", chapStr)
	}
	splitIdx, err := strconv.Atoi(splitStr)
	if err != nil || splitIdx < 0 {
		return PoPosition{}, fmt.Errorf("некорректный splitIndex в .po: %q", splitStr)
	}
	charOff, err := strconv.Atoi(offStr)
	if err != nil || charOff < 0 {
		return PoPosition{}, fmt.Errorf("некорректный charOffset в .po: %q", offStr)
	}
	pct, err := strconv.ParseFloat(rest, 64)
	if err != nil || math.IsNaN(pct) || math.IsInf(pct, 0) {
		return PoPosition{}, fmt.Errorf("некорректный процент в .po: %q", rest)
	}
	pct = clampFloat(pct, 0, 100)

	return PoPosition{
		TimestampMs: ts,
		Chapter:     chap,
		SplitIndex:  splitIdx,
		CharOffset:  charOff,
		Percent:     pct,
		Raw:         raw,
	}, nil
}

// FormatPo serializes a PoPosition into Moon+ Reader's exact .po format without trailing newline.
func FormatPo(pos PoPosition) []byte {
	pct := clampFloat(pos.Percent, 0, 100)
	chap := pos.Chapter
	if chap < 0 {
		chap = 0
	}
	splitIdx := pos.SplitIndex
	if splitIdx < 0 {
		splitIdx = 0
	}
	off := pos.CharOffset
	if off < 0 {
		off = 0
	}
	return []byte(fmt.Sprintf("%d*%d@%d#%d:%.1f%%", pos.TimestampMs, chap, splitIdx, off, pct))
}

// PoFilenameForBook returns Moon+ Reader's .po filename for a given book filename.
func PoFilenameForBook(bookFilename string) string {
	base := strings.TrimSpace(filepath.Base(bookFilename))
	if base == "" || base == "." {
		return ""
	}
	return base + ".po"
}

// BookFilenameFromPo extracts the book filename from a .po filename.
func BookFilenameFromPo(poName string) string {
	base := strings.TrimSpace(filepath.Base(poName))
	if len(base) <= 3 || !strings.EqualFold(filepath.Ext(base), ".po") {
		return ""
	}
	return base[:len(base)-3]
}

// ResolvePoPosition maps a Moon+ Reader PoPosition onto MyRreader chapters.
// Per ADR-003: tries chapter_idx + char_offset first; if progress_percent diverges by > 3%
// or chapter_idx is out of range, falls back to progress_percent across totalChars.
func ResolvePoPosition(po PoPosition, chapters []models.ChapterSummary, totalChars int) ResolvedPosition {
	pct := clampFloat(po.Percent, 0, 100)
	if len(chapters) == 0 {
		return ResolvedPosition{
			ChapterIdx:      maxInt(0, po.Chapter),
			CharOffset:      maxInt(0, po.CharOffset),
			ProgressPercent: pct,
		}
	}

	if totalChars <= 0 {
		last := chapters[len(chapters)-1]
		totalChars = last.StartChar + last.CharLength
	}

	if po.Chapter >= 0 && po.Chapter < len(chapters) {
		ch := chapters[po.Chapter]
		localOff := clampInt(po.CharOffset, 0, ch.CharLength)
		if totalChars <= 0 {
			return ResolvedPosition{
				ChapterIdx:      po.Chapter,
				CharOffset:      localOff,
				ProgressPercent: pct,
			}
		}

		candPct := float64(ch.StartChar+localOff) / float64(totalChars) * 100.0
		diff := math.Abs(candPct - pct)
		if diff <= PercentDivergenceThreshold {
			resolvedPct := pct
			if resolvedPct <= 0 && candPct > 0 {
				resolvedPct = candPct
			}
			return ResolvedPosition{
				ChapterIdx:          po.Chapter,
				CharOffset:          localOff,
				ProgressPercent:     resolvedPct,
				UsedPercentFallback: false,
				DivergencePercent:   diff,
			}
		}

		// Divergence > 3%: priority goes to progress_percent (ADR-003).
		byPct := resolveByPercent(pct, chapters, totalChars)
		byPct.UsedPercentFallback = true
		byPct.DivergencePercent = diff
		return byPct
	}

	byPct := resolveByPercent(pct, chapters, totalChars)
	byPct.UsedPercentFallback = true
	byPct.DivergencePercent = 100.0
	return byPct
}

func resolveByPercent(pct float64, chapters []models.ChapterSummary, totalChars int) ResolvedPosition {
	if len(chapters) == 0 {
		return ResolvedPosition{ProgressPercent: pct}
	}
	if totalChars <= 0 {
		return ResolvedPosition{ChapterIdx: 0, CharOffset: 0, ProgressPercent: pct}
	}

	targetGlobal := int(math.Round(clampFloat(pct, 0, 100) / 100.0 * float64(totalChars)))
	targetGlobal = clampInt(targetGlobal, 0, totalChars)

	for _, ch := range chapters {
		endChar := ch.StartChar + ch.CharLength
		if targetGlobal <= endChar || ch.Index == len(chapters)-1 {
			localOff := clampInt(targetGlobal-ch.StartChar, 0, ch.CharLength)
			return ResolvedPosition{
				ChapterIdx:      ch.Index,
				CharOffset:      localOff,
				ProgressPercent: pct,
			}
		}
	}

	last := chapters[len(chapters)-1]
	return ResolvedPosition{
		ChapterIdx:      last.Index,
		CharOffset:      last.CharLength,
		ProgressPercent: pct,
	}
}

func clampFloat(v, minVal, maxVal float64) float64 {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func clampInt(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
