package models

import (
	"sort"
	"strings"
)

const (
	// Layer statuses stored in book_layers.status.
	BookLayerStatusQueued     = "queued"
	BookLayerStatusGenerating = "generating"
	BookLayerStatusReady      = "ready"
	BookLayerStatusError      = "error"

	// Vocabulary statuses (honest 3-state model without artificial "learned").
	VocabStatusUntested = "untested"
	VocabStatusHintUsed = "hint_used"
	VocabStatusSilent   = "silent"

	// Append-only vocabulary event types stored in vocab_events.type.
	VocabEventExposure  = "exposure"
	VocabEventHintUsed  = "hint_used"
	VocabEventCheckPass = "check_pass"
	VocabEventCheckFail = "check_fail"
	VocabEventCheckSkip = "check_skip"

	// Layer entry kinds stored in .layer.json.
	LangEntryKindWord  = "word"
	LangEntryKindChunk = "chunk"

	// Density presets applied on the fly by PaginatorEngine.
	LangDensityLight = "light"
	LangDensityBase  = "base"
	LangDensityDense = "dense"

	// Word-check / TTS user profiles.
	LangProfileHearing = "hearing"
	LangProfileDeaf    = "deaf"

	// Projection & deduplication parameters (ADR-010, TZ v2.0).
	VocabExposureCycleTarget  = 8
	VocabQuietModeThreshold   = 4
	VocabExposureCooldownMs   = int64(24 * 60 * 60 * 1000) // 86_400_000 ms
	BookLayerSchemaVersion    = 1
	VocabPacketSchemaVersion  = 1
	LanguageMVPMaxStage       = 2
	DefaultCheckWindowChapter = 2
	WordCheckMinItems         = 3
	WordCheckMaxItems         = 5
)

// LanguageSettings stores user preferences for the English-in-Context subsystem.
type LanguageSettings struct {
	Enabled             bool   `json:"enabled"`
	DensityPreset       string `json:"densityPreset"`       // "light" | "base" | "dense"
	Profile             string `json:"profile"`             // "hearing" | "deaf"
	CheckWindowChapters int    `json:"checkWindowChapters"` // 1..3
	TtsVoiceURI         string `json:"ttsVoiceUri"`         // optional Web Speech API en-* voiceURI
}

// DefaultLanguageSettings returns sensible MVP defaults for English-in-Context.
func DefaultLanguageSettings() LanguageSettings {
	return LanguageSettings{
		Enabled:             true,
		DensityPreset:       LangDensityBase,
		Profile:             LangProfileHearing,
		CheckWindowChapters: DefaultCheckWindowChapter,
		TtsVoiceURI:         "",
	}
}

// NormalizeLanguageSettings validates and clamps subsystem settings to supported values.
func NormalizeLanguageSettings(cfg LanguageSettings) LanguageSettings {
	switch strings.ToLower(strings.TrimSpace(cfg.DensityPreset)) {
	case LangDensityLight:
		cfg.DensityPreset = LangDensityLight
	case LangDensityDense:
		cfg.DensityPreset = LangDensityDense
	default:
		cfg.DensityPreset = LangDensityBase
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Profile)) {
	case LangProfileDeaf:
		cfg.Profile = LangProfileDeaf
	default:
		cfg.Profile = LangProfileHearing
	}
	if cfg.CheckWindowChapters < 1 {
		cfg.CheckWindowChapters = DefaultCheckWindowChapter
	} else if cfg.CheckWindowChapters > 3 {
		cfg.CheckWindowChapters = 3
	}
	cfg.TtsVoiceURI = strings.TrimSpace(cfg.TtsVoiceURI)
	return cfg
}

// NormalizeVocabLemma returns the canonical lowercase trimmed lemma key.
func NormalizeVocabLemma(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// NormalizeFileHash returns a trimmed lowercase hex hash string.
func NormalizeFileHash(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// IsValidBookLayerStatus reports whether status is a valid book_layers.status value.
func IsValidBookLayerStatus(status string) bool {
	switch status {
	case BookLayerStatusQueued, BookLayerStatusGenerating, BookLayerStatusReady, BookLayerStatusError:
		return true
	default:
		return false
	}
}

// IsValidVocabStatus reports whether status is a valid vocab_words.status value.
func IsValidVocabStatus(status string) bool {
	switch status {
	case VocabStatusUntested, VocabStatusHintUsed, VocabStatusSilent:
		return true
	default:
		return false
	}
}

// IsValidVocabEventType reports whether eventType is a valid vocab_events.type value.
func IsValidVocabEventType(eventType string) bool {
	switch eventType {
	case VocabEventExposure, VocabEventHintUsed, VocabEventCheckPass, VocabEventCheckFail, VocabEventCheckSkip:
		return true
	default:
		return false
	}
}

// BookLayer represents metadata and lifecycle state of a book's sidecar language layer.
type BookLayer struct {
	ID              int64  `json:"id"`
	BookID          int64  `json:"bookId"` // 0 when orphan (NULL in SQLite)
	LayerID         string `json:"layerId"`
	SchemaVersion   int    `json:"schemaVersion"`
	Status          string `json:"status"`
	FileHash        string `json:"fileHash"`
	FileMD5         string `json:"fileMd5"`
	Filename        string `json:"filename"`
	Format          string `json:"format"`
	LocalPath       string `json:"localPath"`
	DriveFileID     string `json:"driveFileId"`
	GeneratorEngine string `json:"generatorEngine"`
	GeneratorModel  string `json:"generatorModel"`
	EntriesCount    int    `json:"entriesCount"`
	ErrorMessage    string `json:"errorMessage"`
	CreatedAt       int64  `json:"createdAt"`
	UpdatedAt       int64  `json:"updatedAt"`
}

// VocabWord represents the deterministic projected state of a lemma across all books.
type VocabWord struct {
	ID                int64  `json:"id"`
	EntityUUID        string `json:"entityUuid"`
	Lemma             string `json:"lemma"`
	DisplayText       string `json:"displayText"`
	Status            string `json:"status"`
	QuietMode         bool   `json:"quietMode"`
	ExposureCount     int    `json:"exposureCount"`
	CycleExposures    int    `json:"cycleExposures"`
	StreakWithoutHint int    `json:"streakWithoutHint"`
	HintCount         int    `json:"hintCount"`
	CheckPassCount    int    `json:"checkPassCount"`
	CheckFailCount    int    `json:"checkFailCount"`
	CheckSkipCount    int    `json:"checkSkipCount"`
	LastSeenAt        int64  `json:"lastSeenAt"`
	LastEventAt       int64  `json:"lastEventAt"`
	LastEventUUID     string `json:"lastEventUuid"`
	UpdatedAt         int64  `json:"updatedAt"`
}

// IsCycleComplete reports whether the current exposure cycle has reached VocabExposureCycleTarget (8).
func (w VocabWord) IsCycleComplete() bool {
	return w.CycleExposures >= VocabExposureCycleTarget
}

// VocabEvent represents an immutable append-only vocabulary learning event.
type VocabEvent struct {
	ID           int64  `json:"id"`
	EventUUID    string `json:"eventUuid"`
	EntityUUID   string `json:"entityUuid"`
	Lemma        string `json:"lemma"`
	BookFileHash string `json:"bookFileHash"`
	BookFileMD5  string `json:"bookFileMd5"`
	EntryID      string `json:"entryId"`
	Type         string `json:"type"`
	TimestampMs  int64  `json:"timestampMs"`
	DeviceID     string `json:"deviceId"`
	CreatedAt    int64  `json:"createdAt"`
}

// VocabSyncQueueItem represents an outgoing vocab event waiting to be uploaded to Drive.
type VocabSyncQueueItem struct {
	ID          int64  `json:"id"`
	EventUUID   string `json:"eventUuid"`
	PayloadJSON string `json:"payloadJson"`
	Attempts    int    `json:"attempts"`
	LastError   string `json:"lastError"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// VocabSyncEvent represents a single immutable event inside a Books/.myreader_vocab/vocab_<UUID>.json batch.
type VocabSyncEvent struct {
	EventUUID    string `json:"eventUuid"`
	EntityUUID   string `json:"entityUuid"`
	Lemma        string `json:"lemma"`
	BookFileHash string `json:"bookFileHash"`
	BookFileMD5  string `json:"bookFileMd5"`
	EntryID      string `json:"entryId"`
	Type         string `json:"type"`
	TimestampMs  int64  `json:"timestampMs"`
	DeviceID     string `json:"deviceId,omitempty"`
}

// VocabSyncPacket matches TZ v2.0 section 6.2: Books/.myreader_vocab/vocab_<UUID>.json.
type VocabSyncPacket struct {
	SchemaVersion int              `json:"schemaVersion"`
	PacketUUID    string           `json:"packetUuid"`
	DeviceID      string           `json:"deviceId"`
	CreatedAtMs   int64            `json:"createdAtMs"`
	Events        []VocabSyncEvent `json:"events"`
}

// RecordVocabEventInput holds parameters for recording a new vocabulary event.
type RecordVocabEventInput struct {
	EventUUID    string `json:"eventUuid"`
	EntityUUID   string `json:"entityUuid"`
	Lemma        string `json:"lemma"`
	DisplayText  string `json:"displayText"`
	BookFileHash string `json:"bookFileHash"`
	BookFileMD5  string `json:"bookFileMd5"`
	EntryID      string `json:"entryId"`
	Type         string `json:"type"`
	TimestampMs  int64  `json:"timestampMs"`
	DeviceID     string `json:"deviceId"`
}

// WordCheckItem describes a single silent-word prompt presented in the optional word-check modal.
type WordCheckItem struct {
	EntryID        string    `json:"entryId"`
	Lemma          string    `json:"lemma"`
	EntityUUID     string    `json:"entityUuid"`
	DisplayText    string    `json:"displayText"`
	TargetText     string    `json:"targetText"`
	SourceText     string    `json:"sourceText"`
	BookFileHash   string    `json:"bookFileHash"`
	BookFileMD5    string    `json:"bookFileMd5"`
	Ru             string    `json:"ru"`
	Hint           string    `json:"hint"`
	IPA            string    `json:"ipa"`
	Sentence       string    `json:"sentence"`
	FilledSentence string    `json:"filledSentence"`
	MaskedSentence string    `json:"maskedSentence"`
	Distractors    []string  `json:"distractors"`
	WordOptions    []string  `json:"wordOptions"`
	MeaningOptions []string  `json:"meaningOptions"`
	CorrectWord    string    `json:"correctWord"`
	CorrectMeaning string    `json:"correctMeaning"`
	Word           VocabWord `json:"word"`
}

// WordCheckBatch is returned for a completed reading window (1–3 chapters).
type WordCheckBatch struct {
	BookID       int64           `json:"bookId"`
	BookFileHash string          `json:"bookFileHash"`
	BookFileMD5  string          `json:"bookFileMd5"`
	Chapters     []int           `json:"chapters"`
	Items        []WordCheckItem `json:"items"`
}

// IsWordCheckEventType reports whether eventType is one of check_pass, check_fail, check_skip.
func IsWordCheckEventType(eventType string) bool {
	switch eventType {
	case VocabEventCheckPass, VocabEventCheckFail, VocabEventCheckSkip:
		return true
	default:
		return false
	}
}

// ProjectVocabWord computes a deterministic VocabWord projection from an append-only list
// of VocabEvent records.
//
// Rules (must stay in strict parity with Kotlin projectVocabWord):
//   - Deduplicate events with identical non-empty eventUuid and ignore invalid event types.
//   - Sort deterministically by (timestampMs ASC, eventUuid ASC).
//   - Deduplicate exposure events sharing non-empty (bookFileHash, entryId) within < 24h cooldown.
//   - exposure: increments exposureCount, cycleExposures, streakWithoutHint;
//     transitions untested -> silent; at streakWithoutHint >= 4 sets quietMode = true and status = silent.
//   - hint_used / check_fail: local rollback — sets status = hint_used, quietMode = false,
//     resets streakWithoutHint = 0 and cycleExposures = 0.
//   - check_pass: increments checkPassCount, sets quietMode = true, moves untested/hint_used -> silent.
//   - check_skip: increments checkSkipCount without changing status, quietMode, or cycle counters.
func ProjectVocabWord(lemma, fallbackEntityUUID string, events []VocabEvent) VocabWord {
	normLemma := NormalizeVocabLemma(lemma)
	seenUUIDs := make(map[string]struct{}, len(events))
	unique := make([]VocabEvent, 0, len(events))
	for _, ev := range events {
		if !IsValidVocabEventType(ev.Type) {
			continue
		}
		evUUID := strings.TrimSpace(ev.EventUUID)
		if evUUID != "" {
			if _, exists := seenUUIDs[evUUID]; exists {
				continue
			}
			seenUUIDs[evUUID] = struct{}{}
		}
		ev.EventUUID = evUUID
		ev.EntityUUID = strings.TrimSpace(ev.EntityUUID)
		ev.Lemma = NormalizeVocabLemma(ev.Lemma)
		ev.BookFileHash = NormalizeFileHash(ev.BookFileHash)
		ev.EntryID = strings.TrimSpace(ev.EntryID)
		unique = append(unique, ev)
	}

	sort.SliceStable(unique, func(i, j int) bool {
		if unique[i].TimestampMs != unique[j].TimestampMs {
			return unique[i].TimestampMs < unique[j].TimestampMs
		}
		return unique[i].EventUUID < unique[j].EventUUID
	})

	word := VocabWord{
		Lemma:  normLemma,
		Status: VocabStatusUntested,
	}

	resolvedEntityUUID := ""
	lastExposureByBookEntry := make(map[string]int64)

	for _, ev := range unique {
		if word.Lemma == "" && ev.Lemma != "" {
			word.Lemma = ev.Lemma
		}
		if resolvedEntityUUID == "" && ev.EntityUUID != "" {
			resolvedEntityUUID = ev.EntityUUID
		}

		switch ev.Type {
		case VocabEventExposure:
			if ev.BookFileHash != "" && ev.EntryID != "" {
				key := ev.BookFileHash + "\x00" + ev.EntryID
				if prevTs, ok := lastExposureByBookEntry[key]; ok && (ev.TimestampMs-prevTs) < VocabExposureCooldownMs {
					continue
				}
				lastExposureByBookEntry[key] = ev.TimestampMs
			}
			word.ExposureCount++
			word.CycleExposures++
			word.StreakWithoutHint++
			if word.Status == VocabStatusUntested {
				word.Status = VocabStatusSilent
			}
			if word.StreakWithoutHint >= VocabQuietModeThreshold {
				word.QuietMode = true
				word.Status = VocabStatusSilent
			}
			if ev.TimestampMs > word.LastSeenAt {
				word.LastSeenAt = ev.TimestampMs
			}

		case VocabEventHintUsed:
			word.HintCount++
			word.Status = VocabStatusHintUsed
			word.QuietMode = false
			word.StreakWithoutHint = 0
			word.CycleExposures = 0
			if ev.TimestampMs > word.LastSeenAt {
				word.LastSeenAt = ev.TimestampMs
			}

		case VocabEventCheckPass:
			word.CheckPassCount++
			word.QuietMode = true
			if word.Status == VocabStatusUntested || word.Status == VocabStatusHintUsed {
				word.Status = VocabStatusSilent
			}
			if ev.TimestampMs > word.LastSeenAt {
				word.LastSeenAt = ev.TimestampMs
			}

		case VocabEventCheckFail:
			word.CheckFailCount++
			word.Status = VocabStatusHintUsed
			word.QuietMode = false
			word.StreakWithoutHint = 0
			word.CycleExposures = 0
			if ev.TimestampMs > word.LastSeenAt {
				word.LastSeenAt = ev.TimestampMs
			}

		case VocabEventCheckSkip:
			word.CheckSkipCount++
		}

		word.LastEventAt = ev.TimestampMs
		word.LastEventUUID = ev.EventUUID
		word.UpdatedAt = ev.TimestampMs
	}

	if resolvedEntityUUID != "" {
		word.EntityUUID = resolvedEntityUUID
	} else {
		word.EntityUUID = strings.TrimSpace(fallbackEntityUUID)
	}
	return word
}
