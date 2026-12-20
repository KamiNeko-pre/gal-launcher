package extensions

const (
	KindBookmark = "bookmark"
	KindMetadata = "metadata"
	KindCover    = "cover"

	ParserJSON = "json"
	ParserHTML = "html"
)

// CustomBookmark defines a browser search shortcut supporting {title}, {originalTitle}, and {developer}.
type CustomBookmark struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URLTemplate string `json:"urlTemplate"`
	BuiltIn     bool   `json:"builtIn,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

// ResolvedBookmarkURL represents a site search URL template inferred from an arbitrary page or search URL.
type ResolvedBookmarkURL struct {
	Name        string `json:"name"`
	URLTemplate string `json:"urlTemplate"`
	SourceKind  string `json:"sourceKind"` // template | query_param | search_path | known_site | schema_org | opensearch | html_form
	Note        string `json:"note,omitempty"`
}

// ManifestFields maps extension parser selectors to metadata candidate fields.
type ManifestFields struct {
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	ID            string `json:"id,omitempty"`
	CoverURL      string `json:"coverUrl,omitempty"`
	Description   string `json:"description,omitempty"`
	Developer     string `json:"developer,omitempty"`
	ReleaseDate   string `json:"releaseDate,omitempty"`
}

// Manifest describes a declarative JSON Extension Manifest v1 stored at <userDataDir>/extensions/<safeId>.json.
type Manifest struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	Kind          string            `json:"kind"` // bookmark | metadata | cover
	Domains       []string          `json:"domains"`
	Enabled       bool              `json:"enabled"`
	SearchURL     string            `json:"searchUrl"`
	Method        string            `json:"method,omitempty"`
	BodyTemplate  string            `json:"bodyTemplate,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Parser        string            `json:"parser"` // json | html
	ItemsSelector string            `json:"itemsSelector"`
	Fields        ManifestFields    `json:"fields"`
}

// Summary exposes non-secret extension metadata and declared domain allowlist to the UI.
type Summary struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Kind      string   `json:"kind"`
	Domains   []string `json:"domains"`
	Enabled   bool     `json:"enabled"`
	SearchURL string   `json:"searchUrl"`
	Parser    string   `json:"parser"`
}

// Overview combines search bookmarks and installed declarative extensions.
type Overview struct {
	Bookmarks  []CustomBookmark `json:"bookmarks"`
	Extensions []Summary        `json:"extensions"`
}

func (m Manifest) ToSummary() Summary {
	domains := make([]string, len(m.Domains))
	copy(domains, m.Domains)
	return Summary{
		ID:        m.ID,
		Name:      m.Name,
		Version:   m.Version,
		Kind:      m.Kind,
		Domains:   domains,
		Enabled:   m.Enabled,
		SearchURL: m.SearchURL,
		Parser:    m.Parser,
	}
}
