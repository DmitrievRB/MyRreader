package opds

// Feed represents a parsed Atom 1.0 / OPDS 1.2 catalog page.
type Feed struct {
	Title             string       `json:"title"`
	Subtitle          string       `json:"subtitle"`
	ID                string       `json:"id"`
	Updated           string       `json:"updated"`
	BaseURL           string       `json:"baseUrl"`
	SelfURL           string       `json:"selfUrl"`
	StartURL          string       `json:"startUrl"`
	UpURL             string       `json:"upUrl"`
	NextURL           string       `json:"nextUrl"`
	PrevURL           string       `json:"prevUrl"`
	FirstURL          string       `json:"firstUrl"`
	SearchURL         string       `json:"searchUrl"`
	OpenSearchDescURL string       `json:"openSearchDescUrl"`
	CanSearch         bool         `json:"canSearch"`
	TotalResults      int          `json:"totalResults"`
	ItemsPerPage      int          `json:"itemsPerPage"`
	StartIndex        int          `json:"startIndex"`
	Facets            []FacetGroup `json:"facets,omitempty"`
	Sections          []Entry      `json:"sections"`
	Books             []Entry      `json:"books"`
}

// Entry represents a navigation subsection or an acquirable book inside an OPDS feed.
type Entry struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Subtitle     string           `json:"subtitle,omitempty"`
	Summary      string           `json:"summary"`
	Updated      string           `json:"updated,omitempty"`
	Published    string           `json:"published,omitempty"`
	Authors      []string         `json:"authors,omitempty"`
	AuthorText   string           `json:"authorText"`
	Categories   []string         `json:"categories,omitempty"`
	Series       string           `json:"series,omitempty"`
	SeriesIndex  int              `json:"seriesIndex,omitempty"`
	Language     string           `json:"language,omitempty"`
	Publisher    string           `json:"publisher,omitempty"`
	Count        int              `json:"count,omitempty"`
	CoverURL     string           `json:"coverUrl,omitempty"`
	ThumbnailURL string           `json:"thumbnailUrl,omitempty"`
	NavigateURL  string           `json:"navigateUrl,omitempty"`
	Downloads    []DownloadOption `json:"downloads,omitempty"`
	Related      []RelatedLink    `json:"related,omitempty"`
}

// DownloadOption describes a downloadable book format link inside an OPDS entry.
type DownloadOption struct {
	URL       string `json:"url"`
	MimeType  string `json:"mimeType"`
	Format    string `json:"format"`
	Label     string `json:"label"`
	Length    int64  `json:"length"`
	Rel       string `json:"rel"`
	Supported bool   `json:"supported"`
}

// RelatedLink describes a navigable link attached to a book entry (e.g. author's other books or series).
type RelatedLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// FacetGroup groups OPDS facet filter links by opds:facetGroup.
type FacetGroup struct {
	Title string      `json:"title"`
	Items []FacetItem `json:"items"`
}

// FacetItem represents one selectable OPDS facet link.
type FacetItem struct {
	Title  string `json:"title"`
	URL    string `json:"url"`
	Active bool   `json:"active"`
	Count  int    `json:"count,omitempty"`
}

// Link is an intermediate representation of an Atom <link> element.
type Link struct {
	Rel        string
	Href       string
	Type       string
	Title      string
	Length     int64
	FacetGroup string
	Active     bool
	Count      int
}
