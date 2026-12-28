package models

// Book represents a book record in SQLite, including fields for future
// Moon+ Reader synchronization via Google Drive API.
type Book struct {
	ID                int64    `json:"id"`
	Title             string   `json:"title"`
	Author            string   `json:"author"`
	Series            string   `json:"series"`
	SeriesIndex       int      `json:"seriesIndex"`
	Format            string   `json:"format"`
	FilePath          string   `json:"filePath"`
	FileHash          string   `json:"fileHash"`
	FileMD5           string   `json:"fileMd5"`
	CoverURL          string   `json:"coverUrl"`
	DriveFileID       string   `json:"driveFileId"` // deprecated: legacy gdrive_legacy ID; new sync state uses remote_state
	PoFileID          string   `json:"poFileId"`    // deprecated: legacy gdrive_legacy ID; new sync state uses remote_state
	PoSplitIdx        int      `json:"poSplitIdx"`
	Filename          string   `json:"filename"`
	SyncTimestampMs   int64    `json:"syncTimestampMs"`
	ChapterIdx        int      `json:"chapterIdx"`
	CharOffset        int      `json:"charOffset"`
	TextAnchor        string   `json:"textAnchor"`
	ProgressPercent   float64  `json:"progressPercent"`
	AddedAt           int64    `json:"addedAt"`
	LastOpenedAt      int64    `json:"lastOpenedAt"`
	CatalogTitle      string   `json:"catalogTitle"`
	CatalogGenres     []string `json:"catalogGenres"`
	SequenceName      string   `json:"sequenceName"`
	SequenceNum       string   `json:"sequenceNum"`
	CatalogSequence   string   `json:"catalogSequence"`
	DescriptionRu     string   `json:"descriptionRu"`
	TagsRu            []string `json:"tagsRu"`
	SettingToneRu     []string `json:"settingToneRu"`
	CodeCheck         string   `json:"codeCheck"`
	Sverka            string   `json:"sverka"`
	IsMetaNormalized  bool     `json:"isMetaNormalized"`
	IsCatalogEnriched bool     `json:"isCatalogEnriched"`
}

// TextQuoteSelector stores a resilient W3C-style text quote anchor inside a chapter.
type TextQuoteSelector struct {
	Prefix string `json:"prefix"`
	Anchor string `json:"anchor"`
	Suffix string `json:"suffix"`
}

// ReadingHistoryEntry represents a historical reading checkpoint for rollback.
type ReadingHistoryEntry struct {
	ID              int64   `json:"id"`
	BookID          int64   `json:"bookId"`
	ChapterIdx      int     `json:"chapterIdx"`
	CharOffset      int     `json:"charOffset"`
	TextAnchor      string  `json:"textAnchor"`
	ProgressPercent float64 `json:"progressPercent"`
	Source          string  `json:"source"`
	RecordedAt      int64   `json:"recordedAt"`
}

// Preset stores a user-defined appearance preset slot.
type Preset struct {
	ID           int64  `json:"id"`
	Slot         int    `json:"slot"`
	Name         string `json:"name"`
	SettingsJSON string `json:"settingsJson"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// TOCItem represents a single table-of-contents entry.
type TOCItem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Level      int    `json:"level"`
	ChapterIdx int    `json:"chapterIdx"`
}

// ChapterSummary provides lightweight metadata for a chapter in a book manifest.
type ChapterSummary struct {
	Index      int     `json:"index"`
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	CharLength int     `json:"charLength"`
	StartChar  int     `json:"startChar"`
	StartPct   float64 `json:"startPct"`
	EndPct     float64 `json:"endPct"`
}

// ChapterContent holds the rendered HTML and bounds for a single chapter.
type ChapterContent struct {
	BookID     int64   `json:"bookId"`
	Index      int     `json:"index"`
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	HTML       string  `json:"html"`
	CharLength int     `json:"charLength"`
	StartChar  int     `json:"startChar"`
	TotalChars int     `json:"totalChars"`
	StartPct   float64 `json:"startPct"`
	EndPct     float64 `json:"endPct"`
}

// BookManifest is returned when opening a book, without transferring all chapters at once.
type BookManifest struct {
	Book       Book             `json:"book"`
	TOC        []TOCItem        `json:"toc"`
	Chapters   []ChapterSummary `json:"chapters"`
	TotalChars int              `json:"totalChars"`
}

// AppearanceSettings stores user-configurable reader appearance.
type AppearanceSettings struct {
	BackgroundColor string  `json:"backgroundColor"`
	TextColor       string  `json:"textColor"`
	BackgroundImage string  `json:"backgroundImage"`
	FontFamily      string  `json:"fontFamily"`
	FontSize        int     `json:"fontSize"`
	LineHeight      float64 `json:"lineHeight"`
	ColumnWidth     int     `json:"columnWidth"`
	ReadingMode     string  `json:"readingMode"`  // "spread" | "desk" | "ribbon" (legacy "scroll" -> "ribbon")
	ReadingRuler    bool    `json:"readingRuler"` // Reading Ruler overlay in ribbon mode
}

// DefaultAppearanceSettings returns comfortable initial reader defaults.
func DefaultAppearanceSettings() AppearanceSettings {
	return AppearanceSettings{
		BackgroundColor: "#FBF8F1",
		TextColor:       "#24211E",
		BackgroundImage: "",
		FontFamily:      "Georgia, serif",
		FontSize:        18,
		LineHeight:      1.65,
		ColumnWidth:     720,
		ReadingMode:     "scroll",
		ReadingRuler:    false,
	}
}

const (
	DefaultWindowWidth  = 1200
	DefaultWindowHeight = 800
	MinWindowWidth      = 800
	MinWindowHeight     = 600
)

// WindowState stores persisted desktop window geometry, position, and normal/maximised state.
type WindowState struct {
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	X           int  `json:"x"`
	Y           int  `json:"y"`
	HasPosition bool `json:"hasPosition"`
	Maximised   bool `json:"maximised"`
}

// DefaultWindowState returns initial window dimensions centered by the OS.
func DefaultWindowState() WindowState {
	return WindowState{
		Width:  DefaultWindowWidth,
		Height: DefaultWindowHeight,
	}
}

// Bookmark stores a user-created reading bookmark with hybrid text anchor.
type Bookmark struct {
	ID              int64   `json:"id"`
	SyncID          string  `json:"syncId"`
	BookID          int64   `json:"bookId"`
	ChapterIdx      int     `json:"chapterIdx"`
	CharOffset      int     `json:"charOffset"`
	TextAnchor      string  `json:"textAnchor"`
	Excerpt         string  `json:"excerpt"`
	Note            string  `json:"note"`
	ProgressPercent float64 `json:"progressPercent"`
	CreatedAt       int64   `json:"createdAt"`
	UpdatedAt       int64   `json:"updatedAt"`
}

// SearchMatch represents a single full-text search hit inside a book.
type SearchMatch struct {
	ChapterIdx   int    `json:"chapterIdx"`
	ChapterTitle string `json:"chapterTitle"`
	CharOffset   int    `json:"charOffset"`
	TextAnchor   string `json:"textAnchor"`
	Snippet      string `json:"snippet"`
	MatchText    string `json:"matchText"`
}

// FootnoteContent holds a parsed FB2 footnote/endnote body for inline popovers.
type FootnoteContent struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	HTML  string `json:"html"`
	Text  string `json:"text"`
}

// FontInfo describes a custom font file discovered in data/fonts/.
type FontInfo struct {
	Name     string `json:"name"`
	Family   string `json:"family"`
	FileName string `json:"fileName"`
	URL      string `json:"url"`
	Format   string `json:"format"`
}

// SyncEvent represents a single persisted sync log entry for UI diagnostics.
type SyncEvent struct {
	ID        int64  `json:"id"`
	Level     string `json:"level"`     // "info" | "warn" | "error"
	Kind      string `json:"kind"`      // "library" | "position" | "download" | "upload" | "queue" | "backup" | "sync"
	BookTitle string `json:"bookTitle"` // optional
	Message   string `json:"message"`
	CreatedAt int64  `json:"createdAt"`
}

// SyncQueueItem represents a pending offline sync operation.
type SyncQueueItem struct {
	ID          int64  `json:"id"`
	Action      string `json:"action"` // "push_po" | "upload_book"
	BookID      int64  `json:"bookId"`
	PayloadJSON string `json:"payloadJson"`
	Attempts    int    `json:"attempts"`
	LastError   string `json:"lastError"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// RemoteStateEntry stores per-transport remote metadata and provider IDs in SQLite v9.
type RemoteStateEntry struct {
	TransportID string `json:"transportId"`
	Path        string `json:"path"`
	ETag        string `json:"etag"`
	MD5         string `json:"md5"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	ModTime     int64  `json:"modTime"`
	ProviderID  string `json:"providerId"`
	SyncedAt    int64  `json:"syncedAt"`
}

// RemoteBook represents a book stored in remote sync storage that has not yet been downloaded locally.
type RemoteBook struct {
	DriveFileID   string  `json:"driveFileId"`
	Name          string  `json:"name"`
	Size          int64   `json:"size"`
	MD5Checksum   string  `json:"md5Checksum"`
	ModifiedMs    int64   `json:"modifiedMs"`
	PoFileID      string  `json:"poFileId"`
	PoTimestampMs int64   `json:"poTimestampMs"`
	PoPercent     float64 `json:"poPercent"`
	UpdatedAt     int64   `json:"updatedAt"`
}

// SyncPreferences controls automatic synchronization and library download behavior.
type SyncPreferences struct {
	AutoSyncOnStartup    bool   `json:"autoSyncOnStartup"`
	AutoSyncOnBookOpen   bool   `json:"autoSyncOnBookOpen"`
	AutoSyncOnBookClose  bool   `json:"autoSyncOnBookClose"`
	AutoDownloadMode     string `json:"autoDownloadMode"` // "po_only" | "all" | "manual"
	AutoUploadLocalBooks bool   `json:"autoUploadLocalBooks"`
}

// DefaultSyncPreferences returns safe, ergonomic defaults for Google Drive sync.
func DefaultSyncPreferences() SyncPreferences {
	return SyncPreferences{
		AutoSyncOnStartup:    true,
		AutoSyncOnBookOpen:   true,
		AutoSyncOnBookClose:  true,
		AutoDownloadMode:     "po_only",
		AutoUploadLocalBooks: true,
	}
}

// SyncProgressEvent is emitted to the frontend to drive the archivist sync animation.
type SyncProgressEvent struct {
	Visible  bool   `json:"visible"`
	Phase    string `json:"phase"` // "library" | "positions" | "done" | "error"
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Progress int    `json:"progress"`
}

// BookPositionUpdatedEvent is emitted when background SyncBookOnOpen pulls a newer reading position.
type BookPositionUpdatedEvent struct {
	BookID          int64   `json:"bookId"`
	ChapterIdx      int     `json:"chapterIdx"`
	CharOffset      int     `json:"charOffset"`
	ProgressPercent float64 `json:"progressPercent"`
	TextAnchor      string  `json:"textAnchor"`
	SyncTimestampMs int64   `json:"syncTimestampMs"`
}

// SyncSummary summarizes the outcome of a full two-phase sync run.
type SyncSummary struct {
	Downloaded      int      `json:"downloaded"`
	Uploaded        int      `json:"uploaded"`
	Linked          int      `json:"linked"`
	PositionsPulled int      `json:"positionsPulled"`
	PositionsPushed int      `json:"positionsPushed"`
	QuotesPulled    int      `json:"quotesPulled"`
	QuotesPushed    int      `json:"quotesPushed"`
	LayersPulled    int      `json:"layersPulled"`
	LayersPushed    int      `json:"layersPushed"`
	VocabPulled     int      `json:"vocabPulled"`
	VocabPushed     int      `json:"vocabPushed"`
	QueueFlushed    int      `json:"queueFlushed"`
	QueueRemaining  int      `json:"queueRemaining"`
	RemoteOnlyCount int      `json:"remoteOnlyCount"`
	Errors          []string `json:"errors,omitempty"`
	FinishedAtMs    int64    `json:"finishedAtMs"`
}

// OPDSCatalog stores a configured OPDS 1.2 catalog source (built-in or user-defined).
type OPDSCatalog struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	IsBuiltin  bool   `json:"isBuiltin"`
	BuiltinKey string `json:"builtinKey"`
	SortOrder  int    `json:"sortOrder"`
	LastUsedAt int64  `json:"lastUsedAt"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// DefaultOPDSCatalogs returns the initial built-in OPDS sources seeded in schema v5.
func DefaultOPDSCatalogs() []OPDSCatalog {
	return []OPDSCatalog{
		{
			Name:       "Флибуста (OPDS)",
			URL:        "https://flibusta.is/opds",
			IsBuiltin:  true,
			BuiltinKey: "flibusta",
			SortOrder:  1,
		},
		{
			Name:       "Либрусек (OPDS)",
			URL:        "http://lib.rus.ec/opds",
			IsBuiltin:  true,
			BuiltinKey: "librusec",
			SortOrder:  2,
		},
	}
}
