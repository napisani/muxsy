package api

// Facet defines one built-in facet: a key that each Session or agent has
// values for, in its row's Facets (4.2). A key in Facets that no definition
// names is a label. Clients build filters, groups and tabs from these alone.
type Facet struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	// Values are the known values, in the order to show them. Other values
	// follow them, alphabetically.
	Values []string `json:"values,omitempty"`
	// Default is the value a row's empty string stands for. A row without the
	// key has no value.
	Default string `json:"default,omitempty"`
	// Other, when set, closes the facet: a value not in Values counts as Other,
	// which follows them.
	Other string `json:"other,omitempty"`
	// None titles the rows without a value.
	None string `json:"none,omitempty"`
	// Names titles the values that are not their own title.
	Names map[string]string `json:"names,omitempty"`
}

// The built-in facets' keys, which no label may take.
const (
	FacetHost     = "host"
	FacetRepo     = "repo"
	FacetCategory = "category"
	FacetState    = "state"
	FacetKind     = "kind"
	FacetOnlyHere = "only-here"
)
