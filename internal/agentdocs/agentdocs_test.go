package agentdocs

import (
	"strings"
	"testing"
)

func TestSectionsSkipHeadingsInsideExamples(t *testing.T) {
	t.Parallel()
	doc := Parse("guide", "# Guide\n\nHelp.\n\n## First\n~~~md\n## Sample\n~~~\n### Detail\nMore.\n## Last\nEnd.")
	if got := strings.Join(doc.Outline(), ","); got != "First,Last" {
		t.Fatalf("outline: %q", got)
	}
	if part, ok := doc.Section("first"); !ok || part != "## First\n~~~md\n## Sample\n~~~\n### Detail\nMore.\n" {
		t.Fatalf("first section: %q", part)
	}
	if _, ok := doc.Section("Sample"); ok {
		t.Fatal("offered an example as a section")
	}
}

func TestEveryGuideSaysWhatItAnswers(t *testing.T) {
	t.Parallel()
	docs := All()
	if len(docs) == 0 {
		t.Fatal("no guides are embedded")
	}
	for _, doc := range docs {
		if doc.Title == "" || strings.HasPrefix(doc.Title, "#") {
			t.Errorf("%s: its first line is not a # heading: %q", doc.ID, doc.Title)
		}
		if doc.Summary == "" || strings.HasPrefix(doc.Summary, "#") || strings.Contains(doc.Summary, "\n") {
			t.Errorf("%s: no one-paragraph summary under its heading: %q", doc.ID, doc.Summary)
		}
		if found, ok := Find(doc.ID); !ok || found.Text != doc.Text {
			t.Errorf("%s: not found by its ID", doc.ID)
		}
	}
	if _, ok := Find("missing"); ok {
		t.Error("found a guide that is not embedded")
	}
}
