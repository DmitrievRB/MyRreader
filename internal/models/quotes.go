package models

import (
	"strings"
	"unicode"
)

const (
	QuoteKindQuote     = "quote"
	QuoteKindTagAnchor = "tag_anchor"
	QuoteKindBookmark  = "bookmark"

	QuoteRoleYellow = "yellow"
	QuoteRoleGreen  = "green"
	QuoteRoleRed    = "red"

	QuoteStatusInbox      = "inbox"
	QuoteStatusProcessed  = "processed"
	QuoteStatusRepository = "repository"
	QuoteStatusArchive    = "archive"

	QuoteSyncPending = "pending"
	QuoteSyncSynced  = "synced"
	QuoteSyncDeleted = "deleted"
)

// CleanTagDisplay trims whitespace, strips leading '#' characters, and collapses repeated whitespace.
func CleanTagDisplay(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimLeft(s, "#")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// NormalizeTagName produces the canonical lowercase key for tag matching and uniqueness.
func NormalizeTagName(raw string) string {
	cleaned := CleanTagDisplay(raw)
	if cleaned == "" {
		return ""
	}
	return strings.ToLower(cleaned)
}

// IsValidQuoteKind reports whether kind is one of the allowed quote entity kinds.
func IsValidQuoteKind(kind string) bool {
	switch kind {
	case QuoteKindQuote, QuoteKindTagAnchor, QuoteKindBookmark:
		return true
	default:
		return false
	}
}

// IsValidQuoteRole reports whether role is a semantic color role for a quote.
func IsValidQuoteRole(role string) bool {
	switch role {
	case QuoteRoleYellow, QuoteRoleGreen, QuoteRoleRed:
		return true
	default:
		return false
	}
}

// IsValidQuoteStatus reports whether status is one of the allowed workflow states.
func IsValidQuoteStatus(status string) bool {
	switch status {
	case QuoteStatusInbox, QuoteStatusProcessed, QuoteStatusRepository, QuoteStatusArchive:
		return true
	default:
		return false
	}
}

// Quote represents a saved quote, tag anchor, or bookmark in Layer 1.
type Quote struct {
	ID             int64      `json:"id"`
	UUID           string     `json:"uuid"`
	BookID         int64      `json:"bookId"`
	BookFileMD5    string     `json:"bookFileMd5"`
	BookFilename   string     `json:"bookFilename"`
	BookTitle      string     `json:"bookTitle"`
	BookAuthor     string     `json:"bookAuthor"`
	Kind           string     `json:"kind"`
	Role           string     `json:"role"`
	Text           string     `json:"text"`
	ContextBefore  string     `json:"contextBefore"`
	ContextAfter   string     `json:"contextAfter"`
	Comment        string     `json:"comment"`
	ChapterIdx     int        `json:"chapterIdx"`
	CharOffset     int        `json:"charOffset"`
	TextAnchorJSON string     `json:"textAnchorJson"`
	ProgressPct    float64    `json:"progressPercent"`
	Status         string     `json:"status"`
	SyncStatus     string     `json:"syncStatus"`
	DeviceID       string     `json:"deviceId"`
	CreatedAt      int64      `json:"createdAt"`
	UpdatedAt      int64      `json:"updatedAt"`
	DeletedAt      int64      `json:"deletedAt"`
	Tags           []QuoteTag `json:"tags"`
}

// QuoteTag represents a normalized tag or tag-anchor in Layer 1.
type QuoteTag struct {
	ID                   int64  `json:"id"`
	UUID                 string `json:"uuid"`
	Name                 string `json:"name"`
	NormalizedName       string `json:"normalizedName"`
	IsAnchor             bool   `json:"isAnchor"`
	AnchorBookID         int64  `json:"anchorBookId"`
	AnchorBookMD5        string `json:"anchorBookMd5"`
	AnchorChapterIdx     int    `json:"anchorChapterIdx"`
	AnchorCharOffset     int    `json:"anchorCharOffset"`
	AnchorTextAnchorJSON string `json:"anchorTextAnchorJson"`
	AnchorExcerpt        string `json:"anchorExcerpt"`
	SyncStatus           string `json:"syncStatus"`
	CreatedAt            int64  `json:"createdAt"`
	UpdatedAt            int64  `json:"updatedAt"`
	DeletedAt            int64  `json:"deletedAt"`
	QuoteCount           int    `json:"quoteCount"`
}

// QuoteSyncQueueItem represents an outgoing quote/tag sync task.
type QuoteSyncQueueItem struct {
	ID          int64  `json:"id"`
	EntityType  string `json:"entityType"` // "quote" | "tag"
	EntityUUID  string `json:"entityUuid"`
	Action      string `json:"action"` // "upsert" | "delete"
	PayloadJSON string `json:"payloadJson"`
	Attempts    int    `json:"attempts"`
	LastError   string `json:"lastError"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// QuoteFilter filters quotes queried from the repository.
type QuoteFilter struct {
	BookID         int64  `json:"bookId"`
	BookFileMD5    string `json:"bookFileMd5"`
	Kind           string `json:"kind"`
	Role           string `json:"role"`
	Status         string `json:"status"`
	Tag            string `json:"tag"`
	IncludeDeleted bool   `json:"includeDeleted"`
}

// CreateQuoteInput contains parameters to create a new quote or bookmark.
type CreateQuoteInput struct {
	UUID           string   `json:"uuid"`
	BookID         int64    `json:"bookId"`
	BookFileMD5    string   `json:"bookFileMd5"`
	BookFilename   string   `json:"bookFilename"`
	BookTitle      string   `json:"bookTitle"`
	BookAuthor     string   `json:"bookAuthor"`
	Kind           string   `json:"kind"`
	Role           string   `json:"role"`
	Text           string   `json:"text"`
	ContextBefore  string   `json:"contextBefore"`
	ContextAfter   string   `json:"contextAfter"`
	Comment        string   `json:"comment"`
	ChapterIdx     int      `json:"chapterIdx"`
	CharOffset     int      `json:"charOffset"`
	TextAnchorJSON string   `json:"textAnchorJson"`
	ProgressPct    float64  `json:"progressPercent"`
	Status         string   `json:"status"`
	DeviceID       string   `json:"deviceId"`
	Tags           []string `json:"tags"`
}

// UpdateQuoteInput contains parameters to update an existing quote's role, comment, status, or tags.
type UpdateQuoteInput struct {
	ID      int64    `json:"id"`
	Role    string   `json:"role"`
	Comment string   `json:"comment"`
	Status  string   `json:"status"`
	Tags    []string `json:"tags"`
}

// CreateTagAnchorInput contains parameters to create or promote a tag anchor.
type CreateTagAnchorInput struct {
	UUID                 string `json:"uuid"`
	Name                 string `json:"name"`
	AnchorBookID         int64  `json:"anchorBookId"`
	AnchorBookMD5        string `json:"anchorBookMd5"`
	AnchorChapterIdx     int    `json:"anchorChapterIdx"`
	AnchorCharOffset     int    `json:"anchorCharOffset"`
	AnchorTextAnchorJSON string `json:"anchorTextAnchorJson"`
	AnchorExcerpt        string `json:"anchorExcerpt"`
}

// MetaTag represents a Layer 2 umbrella tag grouping private quote tags (PC only).
type MetaTag struct {
	ID             int64   `json:"id"`
	UUID           string  `json:"uuid"`
	Name           string  `json:"name"`
	NormalizedName string  `json:"normalizedName"`
	Source         string  `json:"source"` // "auto" | "manual" | "llm"
	MemberTagIDs   []int64 `json:"memberTagIds"`
	CreatedAt      int64   `json:"createdAt"`
	UpdatedAt      int64   `json:"updatedAt"`
}

// ReflectionRun records a single execution of the Layer 2 reflection engine (PC only).
type ReflectionRun struct {
	ID            int64  `json:"id"`
	TriggerMode   string `json:"triggerMode"` // "manual" | "auto_prompt"
	Status        string `json:"status"`      // "running" | "completed" | "failed"
	QuotesScanned int    `json:"quotesScanned"`
	ClustersFound int    `json:"clustersFound"`
	UsedLLM       bool   `json:"usedLlm"`
	LLMModel      string `json:"llmModel"`
	SummaryJSON   string `json:"summaryJson"`
	ErrorText     string `json:"errorText"`
	StartedAt     int64  `json:"startedAt"`
	FinishedAt    int64  `json:"finishedAt"`
}

// ReflectionCluster stores a semantic cluster discovered during a reflection run (PC only).
type ReflectionCluster struct {
	ID              int64   `json:"id"`
	RunID           int64   `json:"runId"`
	Title           string  `json:"title"`
	Representative  string  `json:"representative"`
	KeywordsJSON    string  `json:"keywordsJson"`
	QuoteIDsJSON    string  `json:"quoteIdsJson"`
	IsCrossCutting  bool    `json:"isCrossCutting"`
	LowDataNotice   string  `json:"lowDataNotice"`
	ConfidenceScore float64 `json:"confidenceScore"`
}

// ReflectionNote stores a user synthesis note produced from a cluster or tag (PC only).
type ReflectionNote struct {
	ID        int64  `json:"id"`
	UUID      string `json:"uuid"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Status    string `json:"status"` // "repository" | "archive"
	TagsJSON  string `json:"tagsJson"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// BookmarkItem represents a bookmark enriched with book metadata (including orphan synced bookmarks).
type BookmarkItem struct {
	ID              int64   `json:"id"`
	SyncID          string  `json:"syncId"`
	BookID          int64   `json:"bookId"`
	BookTitle       string  `json:"bookTitle"`
	BookAuthor      string  `json:"bookAuthor"`
	BookFilename    string  `json:"bookFilename"`
	BookFileMD5     string  `json:"bookFileMd5"`
	ChapterIdx      int     `json:"chapterIdx"`
	CharOffset      int     `json:"charOffset"`
	TextAnchor      string  `json:"textAnchor"`
	Excerpt         string  `json:"excerpt"`
	Note            string  `json:"note"`
	ProgressPercent float64 `json:"progressPercent"`
	CreatedAt       int64   `json:"createdAt"`
	UpdatedAt       int64   `json:"updatedAt"`
	IsOrphan        bool    `json:"isOrphan"`
	OrphanQuoteID   int64   `json:"orphanQuoteId"`
}

// SaveReflectionNoteInput creates or updates a Layer 2 reflection synthesis note.
type SaveReflectionNoteInput struct {
	ID     int64    `json:"id"`
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Status string   `json:"status"` // "repository" | "archive"
	Tags   []string `json:"tags"`
}

// SaveMetaTagInput creates or updates a Layer 2 umbrella meta-tag and its member tag IDs.
type SaveMetaTagInput struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Source       string  `json:"source"`
	MemberTagIDs []int64 `json:"memberTagIds"`
}

// MarkdownExportRequest defines scope and options for Markdown cardfile export.
type MarkdownExportRequest struct {
	Scope          string `json:"scope"` // "tag" | "metatag" | "all"
	Tag            string `json:"tag"`
	MetaTagID      int64  `json:"metaTagId"`
	Status         string `json:"status"`
	Role           string `json:"role"`
	BookID         int64  `json:"bookId"`
	IncludeContext bool   `json:"includeContext"`
}

// MarkdownExportResult holds generated Markdown text and suggested filename.
type MarkdownExportResult struct {
	Filename   string `json:"filename"`
	Title      string `json:"title"`
	Markdown   string `json:"markdown"`
	QuoteCount int    `json:"quoteCount"`
}

// QuoteFixtureSeed describes the structured Stage 8 test collection in testdata/quotes_fixture/quotes_seed.json.
type QuoteFixtureSeed struct {
	BookTitle   string              `json:"bookTitle"`
	BookAuthor  string              `json:"bookAuthor"`
	BookFile    string              `json:"bookFile"`
	Quotes      []QuoteSeedItem     `json:"quotes"`
	TagAnchors  []TagAnchorSeedItem `json:"tagAnchors"`
	Bookmarks   []BookmarkSeedItem  `json:"bookmarks"`
}

// QuoteSeedItem represents a seeded quote inside QuoteFixtureSeed.
type QuoteSeedItem struct {
	UUID          string   `json:"uuid"`
	Kind          string   `json:"kind"`
	Role          string   `json:"role"`
	Text          string   `json:"text"`
	ContextBefore string   `json:"contextBefore"`
	ContextAfter  string   `json:"contextAfter"`
	Comment       string   `json:"comment"`
	ChapterIdx    int      `json:"chapterIdx"`
	CharOffset    int      `json:"charOffset"`
	ProgressPct   float64  `json:"progressPercent"`
	Status        string   `json:"status"`
	Tags          []string `json:"tags"`
}

// TagAnchorSeedItem represents a seeded tag-anchor inside QuoteFixtureSeed.
type TagAnchorSeedItem struct {
	UUID          string `json:"uuid"`
	Name          string `json:"name"`
	ChapterIdx    int    `json:"chapterIdx"`
	CharOffset    int    `json:"charOffset"`
	AnchorExcerpt string `json:"anchorExcerpt"`
}

// BookmarkSeedItem represents a seeded bookmark inside QuoteFixtureSeed.
type BookmarkSeedItem struct {
	UUID        string  `json:"uuid"`
	ChapterIdx  int     `json:"chapterIdx"`
	CharOffset  int     `json:"charOffset"`
	Excerpt     string  `json:"excerpt"`
	Note        string  `json:"note"`
	ProgressPct float64 `json:"progressPercent"`
}

// QuoteSyncPacket represents an event packet exchanged via Google Drive Books/.myreader_quotes/.
type QuoteSyncPacket struct {
	SchemaVersion int              `json:"schemaVersion"`
	EntityType    string           `json:"entityType"` // "quote" | "tag"
	EntityUUID    string           `json:"entityUuid"`
	Action        string           `json:"action"` // "upsert" | "delete"
	DeviceID      string           `json:"deviceId"`
	TimestampMs   int64            `json:"timestampMs"`
	Quote         *QuoteSyncBody   `json:"quote,omitempty"`
	Tag           *TagSyncBody     `json:"tag,omitempty"`
}

// QuoteSyncBody carries quote fields inside a QuoteSyncPacket.
type QuoteSyncBody struct {
	BookFileMD5    string   `json:"bookFileMd5"`
	BookFilename   string   `json:"bookFilename"`
	BookTitle      string   `json:"bookTitle"`
	BookAuthor     string   `json:"bookAuthor"`
	Kind           string   `json:"kind"`
	Role           string   `json:"role"`
	Text           string   `json:"text"`
	ContextBefore  string   `json:"contextBefore"`
	ContextAfter   string   `json:"contextAfter"`
	Comment        string   `json:"comment"`
	ChapterIdx     int      `json:"chapterIdx"`
	CharOffset     int      `json:"charOffset"`
	TextAnchorJSON string   `json:"textAnchorJson"`
	ProgressPct    float64  `json:"progressPercent"`
	Status         string   `json:"status"`
	Tags           []string `json:"tags"`
	CreatedAt      int64    `json:"createdAt"`
	UpdatedAt      int64    `json:"updatedAt"`
	DeletedAt      int64    `json:"deletedAt"`
}

// TagSyncBody carries tag-anchor fields inside a QuoteSyncPacket.
type TagSyncBody struct {
	Name                 string `json:"name"`
	NormalizedName       string `json:"normalizedName"`
	IsAnchor             bool   `json:"isAnchor"`
	AnchorBookMD5        string `json:"anchorBookMd5"`
	AnchorChapterIdx     int    `json:"anchorChapterIdx"`
	AnchorCharOffset     int    `json:"anchorCharOffset"`
	AnchorTextAnchorJSON string `json:"anchorTextAnchorJson"`
	AnchorExcerpt        string `json:"anchorExcerpt"`
	CreatedAt            int64  `json:"createdAt"`
	UpdatedAt            int64  `json:"updatedAt"`
	DeletedAt            int64  `json:"deletedAt"`
}
