package apiclient

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/napisani/muxsy/api"
)

// mirrored is the projection of a list the fixture and web/api/mirror.test.ts
// both compute.
type mirrored struct {
	Rows       []string `json:"rows"`
	Agents     []string `json:"agents"`
	HostStates []string `json:"host_states"`
	Categories []string `json:"categories"`
}

// The web page folds the same events into its mirror (web/api/mirror.test.ts),
// so the two clients cannot drift apart.
func TestTheMirrorFoldsTheSharedFixtureAsTheWebPageDoes(t *testing.T) {
	var fixture struct {
		List   api.SessionList `json:"list"`
		Seq    uint64          `json:"seq"`
		Events []api.Event     `json:"events"`
		Want   mirrored        `json:"want"`
	}
	data, err := os.ReadFile("testdata/mirror.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	mirror := NewMirror(fixture.List, fixture.Seq)
	for _, event := range fixture.Events {
		mirror.Apply(event)
	}
	list := mirror.List()
	got := mirrored{Rows: []string{}, Agents: []string{}, HostStates: []string{}, Categories: list.Categories}
	for _, row := range list.All {
		got.Rows = append(got.Rows, fmt.Sprintf("%s/%s:%s:%s:%d", row.Host, row.ShortID, row.Name, row.Category, row.Freshness))
	}
	for _, agent := range list.Agents {
		got.Agents = append(got.Agents, agent.ID)
	}
	for _, state := range list.HostStates {
		got.HostStates = append(got.HostStates, fmt.Sprintf("%s:%d", state.Name, state.Freshness))
	}
	if !reflect.DeepEqual(got, fixture.Want) {
		t.Fatalf("got %+v, want %+v", got, fixture.Want)
	}
}
