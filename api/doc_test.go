package api

import (
	"os"
	"strings"
	"testing"
)

// docs/api.md is what a new client is written from, so it names every
// method and event this package declares.
func TestTheProtocolDocumentNamesEveryMethodAndEvent(t *testing.T) {
	doc, err := os.ReadFile("../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	names := append([]string{MethodEvent, EventSessionAdded, EventSessionChanged, EventSessionRemoved, EventListChanged, EventHostChanged, EventHostRemoved, EventAutomationChanged}, Methods...)
	for _, name := range names {
		if !strings.Contains(string(doc), "`"+name+"`") {
			t.Errorf("docs/api.md does not name %s", name)
		}
	}
	if !strings.Contains(string(doc), "`"+Current.String()+"`") {
		t.Errorf("docs/api.md does not give the current protocol, %s", Current)
	}
}

func TestTheWebClientSpeaksTheCurrentProtocol(t *testing.T) {
	contracts, err := os.ReadFile("../web/api/contracts.ts")
	if err != nil {
		t.Fatal(err)
	}
	if want := `export const PROTOCOL = "` + Current.String() + `";`; !strings.Contains(string(contracts), want) {
		t.Errorf("web/api/contracts.ts does not have %s", want)
	}
}
