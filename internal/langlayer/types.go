package langlayer

import "MyRreader/internal/models"

const (
	// SchemaVersion matches the English-in-Context schema (ADR-010).
	SchemaVersion = models.BookLayerSchemaVersion

	// EngineLMStudio is the only generator engine allowed in MVP (no blind dictionary fallback).
	EngineLMStudio = "lm-studio"

	// Density and anti-clustering invariants (TZ v2.0 section 2).
	DefaultMaxDensity      = 0.04
	MinDialogueWords       = 6
	MaxEntriesPerSentence  = 1
	MaxEntriesPerParagraph = 2
	MinLemmaSentenceGap    = 3

	// TextQuoteSelector window matching internal/bookcache and frontend/src/textAnchor.js.
	AnchorPrefixLen = 24
	AnchorLen       = 48
	AnchorSuffixLen = 24

	// LLM batching defaults.
	DefaultBatchSize               = 8
	DefaultMaxRetries              = 2
	DefaultConcurrency             = 3
	DefaultLangLayerTimeoutSeconds = 120
)

// LayerFile represents Books/.myreader_layers/<file_hash>.layer.json (schemaVersion: 1).
type LayerFile struct {
	SchemaVersion int                `json:"schemaVersion"`
	LayerID       string             `json:"layerId"`
	Book          LayerBookInfo      `json:"book"`
	Generator     LayerGeneratorInfo `json:"generator"`
	Entries       []LayerEntry       `json:"entries"`
}

// LayerBookInfo identifies the immutable source book file matched by the layer.
type LayerBookInfo struct {
	FileHash     string `json:"fileHash"`
	FileMD5      string `json:"fileMd5"`
	Filename     string `json:"filename"`
	Format       string `json:"format"`
	ChapterCount int    `json:"chapterCount"`
}

// LayerGeneratorInfo records the engine, model, and timestamp of generation.
type LayerGeneratorInfo struct {
	Engine        string `json:"engine"`
	Model         string `json:"model"`
	GeneratedAtMs int64  `json:"generatedAtMs"`
}

// LayerEntry is a single non-invasive substitution anchored to original cleanText code points.
type LayerEntry struct {
	EntryID     string                   `json:"entryId"`
	Stage       int                      `json:"stage"`
	Kind        string                   `json:"kind"`
	Priority    int                      `json:"priority"`
	AudioRef    *string                  `json:"audioRef"`
	ChapterIdx  int                      `json:"chapterIdx"`
	CharOffset  int                      `json:"charOffset"`
	LengthCp    int                      `json:"lengthCp"`
	SourceText  string                   `json:"sourceText"`
	TargetText  string                   `json:"targetText"`
	Lemma       string                   `json:"lemma"`
	TextAnchor  models.TextQuoteSelector `json:"textAnchor"`
	Gloss       LayerGloss               `json:"gloss"`
	CheckPrompt LayerCheckPrompt         `json:"checkPrompt"`
}

// LayerGloss holds contextual translation metadata shown in the popup/bottom-sheet.
type LayerGloss struct {
	Ru   string `json:"ru"`
	Hint string `json:"hint"`
	IPA  string `json:"ipa"`
}

// LayerCheckPrompt holds the optional word-check sentence and distractors.
type LayerCheckPrompt struct {
	Sentence    string   `json:"sentence"`
	Distractors []string `json:"distractors"`
}

// Candidate represents a deterministic prefiltered candidate passed to LM Studio by numeric ID.
type Candidate struct {
	ID             int     `json:"id"`
	ChapterIdx     int     `json:"chapterIdx"`
	ParagraphIdx   int     `json:"paragraphIdx"`
	SentenceIdx    int     `json:"sentenceIdx"`
	CharOffset     int     `json:"charOffset"`
	LengthCp       int     `json:"lengthCp"`
	WordCount      int     `json:"wordCount"`
	SourceText     string  `json:"sourceText"`
	NormalizedText string  `json:"normalizedText"`
	SuggestedStage int     `json:"suggestedStage"`
	SuggestedKind  string  `json:"suggestedKind"`
	FreqRank       int     `json:"freqRank"`
	RankScore      float64 `json:"rankScore"`
	SentenceText   string  `json:"sentenceText"`
}

// ChapterExtractResult contains extracted candidates and chapter word metrics.
type ChapterExtractResult struct {
	ChapterIdx int
	TotalWords int
	CleanRunes []rune
	Candidates []Candidate
}

// GenerateOptions configures layer generation against a local OpenAI-compatible LM Studio server.
type GenerateOptions struct {
	BaseURL           string
	Model             string
	TimeoutSeconds    int
	MaxRetries        int
	BatchSize         int
	MaxDensity        float64
	Concurrency       int
	AutoStartLMStudio    bool
	SkipVerificationPass bool
	OnProgress           func(doneBatches, totalBatches, accepted int)
	NowMs                func() int64
}

// GenerateResult summarizes the outcome of GenerateBookLayer or a RetryQueuedLayers entry.
type GenerateResult struct {
	BookID            int64             `json:"bookId"`
	Layer             *models.BookLayer `json:"layer"`
	Status            string            `json:"status"`
	Queued            bool              `json:"queued"`
	PreservedExisting bool              `json:"preservedExisting"`
	EntriesCount      int               `json:"entriesCount"`
	Message           string            `json:"message"`
}
