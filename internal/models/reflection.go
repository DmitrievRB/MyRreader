package models

const (
	ReflectionStateSleeping = "sleeping"
	ReflectionStateCalling  = "calling"

	ReflectionThresholdDays = 7
	ReflectionThresholdMs   = int64(ReflectionThresholdDays) * 24 * 60 * 60 * 1000
	DefaultLMStudioURL      = "http://127.0.0.1:1234/v1"
)

// ReflectionLLMSettings configures the optional model-agnostic OpenAI-compatible LM Studio endpoint.
type ReflectionLLMSettings struct {
	Enabled        bool   `json:"enabled"`
	BaseURL        string `json:"baseUrl"`
	Model          string `json:"model"`
	TimeoutSeconds int    `json:"timeoutSeconds"`
}

// DefaultReflectionLLMSettings returns safe defaults for local LM Studio enrichment.
func DefaultReflectionLLMSettings() ReflectionLLMSettings {
	return ReflectionLLMSettings{
		Enabled:        true,
		BaseURL:        DefaultLMStudioURL,
		Model:          "",
		TimeoutSeconds: 25,
	}
}

// LLMProbeResult describes the reachability and discovered models of an OpenAI-compatible /v1 server.
type LLMProbeResult struct {
	Available     bool     `json:"available"`
	BaseURL       string   `json:"baseUrl"`
	Models        []string `json:"models"`
	SelectedModel string   `json:"selectedModel"`
	Error         string   `json:"error"`
}

// ReflectionButtonState represents the "Осмыслить" button lifecycle (< 7 days sleeping vs >= 7 days calling).
type ReflectionButtonState struct {
	State          string  `json:"state"` // "sleeping" | "calling"
	TotalQuotes    int     `json:"totalQuotes"`
	NewQuotesCount int     `json:"newQuotesCount"`
	LastRunID      int64   `json:"lastRunId"`
	LastRunAtMs    int64   `json:"lastRunAtMs"`
	DaysSinceRun   float64 `json:"daysSinceRun"`
	ThresholdDays  int     `json:"thresholdDays"`
	Label          string  `json:"label"`
	Hint           string  `json:"hint"`
}

// ReflectionClusterView is the hydrated semantic cluster returned to the UI and persisted in summary JSON.
type ReflectionClusterView struct {
	ID               int64    `json:"id"`
	RunID            int64    `json:"runId"`
	Title            string   `json:"title"`
	Representative   string   `json:"representative"`
	RepresentativeID int64    `json:"representativeId"`
	Keywords         []string `json:"keywords"`
	QuoteIDs         []int64  `json:"quoteIds"`
	TagNames         []string `json:"tagNames"`
	IsCrossCutting   bool     `json:"isCrossCutting"`
	LowDataNotice    string   `json:"lowDataNotice"`
	ConfidenceScore  float64  `json:"confidenceScore"`
	Insight          string   `json:"insight"`
}

// SingletonCandidate represents a standalone quote that did not merge into a multi-quote cluster.
type SingletonCandidate struct {
	QuoteID       int64    `json:"quoteId"`
	Text          string   `json:"text"`
	Role          string   `json:"role"`
	Tags          []string `json:"tags"`
	Keywords      []string `json:"keywords"`
	LowDataNotice string   `json:"lowDataNotice"`
}

// MetaTagProposal suggests creating or expanding an umbrella meta-tag from co-occurring private tags.
type MetaTagProposal struct {
	SuggestedName       string   `json:"suggestedName"`
	MemberTagIDs        []int64  `json:"memberTagIds"`
	MemberTagNames      []string `json:"memberTagNames"`
	CoOccurrenceCount   int      `json:"coOccurrenceCount"`
	Confidence          float64  `json:"confidence"`
	Rationale           string   `json:"rationale"`
	ActionType          string   `json:"actionType"` // "create" | "expand" | "grouped"
	ExistingMetaTagID   int64    `json:"existingMetaTagId"`
	ExistingMetaTagName string   `json:"existingMetaTagName"`
}

// SemanticMatrixRow holds role distribution and skew/low-data diagnostics for a tag or meta-tag.
type SemanticMatrixRow struct {
	Key           string   `json:"key"`        // "tag:<norm>" or "metatag:<id>"
	Kind          string   `json:"kind"`       // "tag" | "metatag"
	Label         string   `json:"label"`      // "#дружба" or "🌐 ..."
	Normalized    string   `json:"normalized"` // tag normalized_name
	MetaTagID     int64    `json:"metaTagId"`
	MemberTags    []string `json:"memberTags"`
	Total         int      `json:"total"`
	YellowCount   int      `json:"yellowCount"`
	GreenCount    int      `json:"greenCount"`
	RedCount      int      `json:"redCount"`
	EmptyRoles    []string `json:"emptyRoles"`
	HasSkew       bool     `json:"hasSkew"`
	SkewSeverity  string   `json:"skewSeverity"` // "" | "low_data" | "warning" | "balanced"
	LowData       bool     `json:"lowData"`
	LowDataNotice string   `json:"lowDataNotice"`
	AlertMessage  string   `json:"alertMessage"`
}

// CrossCuttingAxis represents a recurring motif bridging two or more distinct tag buckets.
type CrossCuttingAxis struct {
	Title          string   `json:"title"`
	Keywords       []string `json:"keywords"`
	BucketLabels   []string `json:"bucketLabels"`
	QuoteIDs       []int64  `json:"quoteIds"`
	Representative string   `json:"representative"`
	Description    string   `json:"description"`
	Confidence     float64  `json:"confidence"`
}

// ReflectionSummary stores the full analytical payload of a single reflection run.
type ReflectionSummary struct {
	Overview         string                  `json:"overview"`
	QuotesScanned    int                     `json:"quotesScanned"`
	TagsScanned      int                     `json:"tagsScanned"`
	HasEnoughData    bool                    `json:"hasEnoughData"`
	LowDataNotice    string                  `json:"lowDataNotice"`
	LLMStatus        string                  `json:"llmStatus"` // "used" | "fallback" | "disabled"
	LLMMessage       string                  `json:"llmMessage"`
	LLMModel         string                  `json:"llmModel"`
	Clusters         []ReflectionClusterView `json:"clusters"`
	Singletons       []SingletonCandidate    `json:"singletons"`
	MetaTagProposals []MetaTagProposal       `json:"metaTagProposals"`
	MatrixRows       []SemanticMatrixRow     `json:"matrixRows"`
	CrossCuttingAxes []CrossCuttingAxis      `json:"crossCuttingAxes"`
}

// ReflectionRunDetail pairs a persisted ReflectionRun with its live editable clusters and parsed summary.
type ReflectionRunDetail struct {
	Run      ReflectionRun           `json:"run"`
	Clusters []ReflectionClusterView `json:"clusters"`
	Summary  ReflectionSummary       `json:"summary"`
}

// ReflectionWorkspaceData is the aggregate state returned to the Cardfile Reflection UI.
type ReflectionWorkspaceData struct {
	ButtonState ReflectionButtonState `json:"buttonState"`
	LLMSettings ReflectionLLMSettings `json:"llmSettings"`
	LatestRun   *ReflectionRunDetail  `json:"latestRun"`
	History     []ReflectionRun       `json:"history"`
}

// ReflectionProgressEvent streams non-blocking progress updates to the frontend.
type ReflectionProgressEvent struct {
	Visible  bool   `json:"visible"`
	Phase    string `json:"phase"` // "collecting" | "analyzing" | "llm" | "saving" | "done" | "error"
	Progress int    `json:"progress"`
	Message  string `json:"message"`
}
