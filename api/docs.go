package api

// MethodDocsList and MethodDocsRead serve the guides a daemon ships for the
// agents that extend muxsy (6.0).
const (
	MethodDocsList = "docs.list"
	MethodDocsRead = "docs.read"
)

// DocEntry names one guide: what it is called and what it answers.
type DocEntry struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	// Bytes is the size of its text, so a reader can budget for it.
	Bytes    int      `json:"bytes"`
	Sections []string `json:"sections,omitempty"`
}

type Docs struct {
	Docs []DocEntry `json:"docs"`
}

type DocsReadParams struct {
	Section      string `json:"section,omitempty" jsonschema:"One heading from the guide's sections in docs_list. Omit to read the whole guide."`
	Declarations bool   `json:"declarations,omitempty" jsonschema:"For sdk only: request the complete TypeScript declaration file instead of the shorter reference."`
	Doc          string `json:"doc" jsonschema:"an id from docs_list, such as widgets"`
}

// Doc is a guide or one section of it, as Markdown.
type Doc struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}
