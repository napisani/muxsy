// Package agentdocs holds the guides muxsy ships for the agents that extend
// it. They are embedded, so a daemon serves the ones written for its build.
package agentdocs

import (
	"embed"
	"strings"
	"sync"
)

//go:embed *.md
var files embed.FS

// Doc is one guide. ID is its file's name without the extension, Title its
// first heading and Summary the paragraph under it, which says what the guide
// answers.
type Doc struct {
	ID      string
	Title   string
	Summary string
	Text    string
}

var all = sync.OnceValue(func() []Doc {
	entries, err := files.ReadDir(".")
	if err != nil {
		// PANICS: the embedded directory is fixed at build time.
		panic(err)
	}
	docs := make([]Doc, 0, len(entries))
	for _, entry := range entries {
		text, err := files.ReadFile(entry.Name())
		if err != nil {
			// PANICS: ReadDir just listed this embedded file.
			panic(err)
		}
		docs = append(docs, Parse(strings.TrimSuffix(entry.Name(), ".md"), string(text)))
	}
	return docs
})

// All is every guide, ordered by ID.
func All() []Doc { return all() }

// Outline lists the second-level headings that a reader can ask for.
func (d Doc) Outline() []string {
	var headings []string
	d.sections(func(title string, _ int) { headings = append(headings, title) })
	return headings
}

// Section returns a heading and its body, including any subheadings.
func (d Doc) Section(name string) (string, bool) {
	start, end := -1, len(d.Text)
	d.sections(func(title string, offset int) {
		if start >= 0 {
			end = min(offset, end)
		} else if strings.EqualFold(title, name) {
			start = offset
		}
	})
	if start < 0 {
		return "", false
	}
	return d.Text[start:end], true
}

func (d Doc) sections(visit func(string, int)) {
	offset := 0
	var fence string
	for line := range strings.SplitAfterSeq(d.Text, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case fence != "":
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
		case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
			fence = trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:1]))]
		case strings.HasPrefix(line, "## "):
			visit(strings.TrimSpace(line[3:]), offset)
		}
		offset += len(line)
	}
}

// Find is the guide named id.
func Find(id string) (Doc, bool) {
	for _, doc := range all() {
		if doc.ID == id {
			return doc, true
		}
	}
	return Doc{}, false
}

func Parse(id, text string) Doc {
	doc := Doc{ID: id, Text: text}
	heading, rest, _ := strings.Cut(text, "\n")
	doc.Title = strings.TrimSpace(strings.TrimPrefix(heading, "# "))
	summary, _, _ := strings.Cut(strings.TrimLeft(rest, "\n"), "\n\n")
	doc.Summary = strings.Join(strings.Fields(summary), " ")
	return doc
}
