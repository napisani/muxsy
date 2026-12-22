package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/vcs"
)

type testSource struct{ files vcs.FileCheckout }

func (f testSource) OpenFiles(_ context.Context, dir string) (vcs.FileCheckout, error) {
	if dir != "/checkout" {
		return nil, errors.New("missing checkout")
	}
	return f.files, nil
}

type testFiles struct{}

func (f testFiles) Walk(ctx context.Context, scope string, visit func(string) error) error {
	paths, err := f.Paths(ctx, scope)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := visit(path); err != nil {
			return err
		}
	}
	return nil
}

func (testFiles) Page(context.Context, vcs.FileQuery) (vcs.FilePage, error) {
	return vcs.FilePage{Directories: []string{"src"}, Paths: []string{"other.txt"}}, nil
}

func (testFiles) Identity() string { return "checkout" }
func (testFiles) Close() error     { return nil }

func (testFiles) Paths(_ context.Context, exact string) ([]string, error) {
	paths := []string{"src/lib/a.go", "src/main.go", "src/main_test.go", "other.txt"}
	if exact != "" {
		if slices.Contains(paths, exact) {
			return []string{exact}, nil
		}
		return []string{}, nil
	}
	return paths, nil
}

func (testFiles) Text(path string) (vcs.FileText, error) {
	data := []byte("not it\r\nNeedle.\r\n")
	return vcs.FileText{Data: data, BytesRead: len(data)}, nil
}

func TestFileSearchOnOwningHost(t *testing.T) {
	here, owner, _, _ := linked(api.Current)
	panes := []snapshot.Pane{{ID: "%1", Dir: "/checkout"}}
	owner.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{{ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: panes}}}}}
	owner.deps.Files = testSource{testFiles{}}
	p := api.FileTarget{Host: "supermicro", Session: "s1", Pane: "%1"}
	result, err := call(here, api.MethodSessionFiles, api.SessionFilesParams{FileTarget: p})
	files, ok := result.(api.SessionFiles)
	if err != nil || !ok || files.Checkout == "" {
		t.Fatalf("list: %+v %v", result, err)
	}
	read := api.SessionFileParams{FileTarget: p, Checkout: files.Checkout, Path: "src/main.go"}
	if _, err := call(here, api.MethodSessionFile, read); err != nil {
		t.Fatal(err)
	}
	search := api.SessionSearchParams{FileTarget: p, Checkout: files.Checkout, Query: "^need.e", Regex: true, Include: "src/**/*.go", Exclude: "*_test.go"}
	result, err = call(here, api.MethodSessionSearch, search)
	got, ok := result.(api.SessionSearch)
	if err != nil || !ok || len(got.Matches) != 2 || got.Matches[0].Line != 2 || got.Matches[0].Text != "Needle." {
		t.Fatalf("search: %+v %v", result, err)
	}
	search.Exclude = ""
	search.Kinds = []string{"Tests"}
	result, err = call(here, api.MethodSessionSearch, search)
	tests, ok := result.(api.SessionSearch)
	if err != nil || !ok || len(tests.Matches) != 1 || tests.Matches[0].Path != "src/main_test.go" {
		t.Fatalf("filtered search: %+v %v", result, err)
	}
	search.Kinds = []string{}
	result, err = call(here, api.MethodSessionSearch, search)
	none, ok := result.(api.SessionSearch)
	if err != nil || !ok || len(none.Matches) != 0 {
		t.Fatalf("no kinds: %+v %v", result, err)
	}
	search.Kinds = nil
	dir := ""
	page := api.SessionFilesParams{FileTarget: p, Directory: &dir, Expected: files.Checkout}
	listing, err := call(here, api.MethodSessionFiles, page)
	top, ok := listing.(api.SessionFiles)
	if err != nil || !ok || !slices.Equal(top.Directories, []string{"src"}) {
		t.Fatalf("page: %+v %v", listing, err)
	}
	panes[0].Dir = "/elsewhere"
	if _, err := call(here, api.MethodSessionFiles, page); err == nil {
		t.Fatal("listed a directory from another checkout")
	}
	if _, err := call(here, api.MethodSessionFile, read); err == nil {
		t.Fatal("read from another checkout")
	}
	if _, err := call(here, api.MethodSessionSearch, search); err == nil {
		t.Fatal("searched another checkout")
	}
}

type blockingWalk struct {
	testFiles
	started chan struct{}
}

func (f blockingWalk) Walk(ctx context.Context, _ string, _ func(string) error) error {
	close(f.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestCancelSearchReachesOwningHost(t *testing.T) {
	here, owner, _, _ := linked(api.Current)
	pane := snapshot.Pane{ID: "%1", Dir: "/checkout"}
	owner.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{{ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{pane}}}}}}
	files := blockingWalk{started: make(chan struct{})}
	owner.deps.Files = testSource{files}
	p := api.FileTarget{Host: "supermicro", Session: "s1", Pane: "%1"}
	_, key, err := owner.fileCheckout(t.Context(), p, "")
	if err != nil {
		t.Fatal(err)
	}
	search := api.SessionSearchParams{FileTarget: p, SearchID: "test-search", Checkout: key, Query: "needle"}
	done := make(chan error, 1)
	go func() {
		_, err := owner.sessionSearch(t.Context(), search)
		done <- err
	}()
	select {
	case <-files.started:
	case err := <-done:
		t.Fatalf("early exit: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("search did not start")
	}
	stop := api.SessionCancelSearchParams{Host: p.Host, SearchID: search.SearchID}
	if _, err := call(here, api.MethodSessionCancelSearch, stop); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("search: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("search still running")
	}
	if owner.fileSearches.active != 0 || len(owner.fileSearches.cancels) != 0 {
		t.Fatal("search retained a slot after cancellation")
	}
}

type batchFiles struct {
	testFiles
	read     atomic.Int32
	contents []byte
}

func (f *batchFiles) Walk(ctx context.Context, _ string, visit func(string) error) error {
	for i := range 2000 {
		if err := visit(fmt.Sprint(i)); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (f *batchFiles) Text(path string) (vcs.FileText, error) {
	f.read.Add(1)
	if f.contents != nil {
		return vcs.FileText{BytesRead: len(f.contents)}, errors.New("binary file")
	}
	return vcs.FileText{Data: []byte(path), BytesRead: len(path)}, nil
}

func TestParallelSearchPreservesOrderAndStopsTheWalk(t *testing.T) {
	_, owner, _, _ := linked(api.Current)
	pane := snapshot.Pane{ID: "%1", Dir: "/checkout"}
	owner.deps.Snapshots = fakeSnapshots{All: []snapshot.Session{{ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: []snapshot.Pane{pane}}}}}}
	files := &batchFiles{}
	owner.deps.Files = testSource{files}
	p := api.FileTarget{Session: "s1", Pane: pane.ID}
	_, key, err := owner.fileCheckout(t.Context(), p, "")
	if err != nil {
		t.Fatal(err)
	}
	search := api.SessionSearchParams{FileTarget: p, Checkout: key, Query: "^", Regex: true}
	result, err := owner.sessionSearch(t.Context(), search)
	if err != nil || !result.Truncated || len(result.Matches) != searchHits || files.read.Load() >= 2000 {
		t.Fatalf("hits=%d reads=%d truncated=%v err=%v", len(result.Matches), files.read.Load(), result.Truncated, err)
	}
	for i, match := range result.Matches {
		if match.Path != fmt.Sprint(i) {
			t.Fatalf("hit %d: %+v", i, match)
		}
	}
	files.read.Store(0)
	files.contents = make([]byte, vcs.MaxSourceBytes)
	search.Query = "not present"
	search.CaseSensitive = true
	result, err = owner.sessionSearch(t.Context(), search)
	if err != nil || !result.Truncated || len(result.Matches) != 0 || result.Skipped != searchBytes/vcs.MaxSourceBytes || files.read.Load() != searchBytes/vcs.MaxSourceBytes {
		t.Fatalf("byte limit: %+v reads=%d err=%v", result, files.read.Load(), err)
	}
}

func TestSearchBoundsAndLiteralMatching(t *testing.T) {
	q, err := vcs.NewFileSearch("a.b", "", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	var result searchResult
	data := []byte("A.b\naab\n" + strings.Repeat("a.b\n", searchHits+1))
	if err := searchLines(t.Context(), q, &result, "test", data); err != nil {
		t.Fatal(err)
	}
	if !result.truncated || len(result.matches) != searchHits || result.matches[0].line != 3 {
		t.Fatalf("search returned %d matches", len(result.matches))
	}
	if _, err := vcs.NewFileSearch("[", "", "", true, false); err == nil {
		t.Fatal("accepted invalid regex")
	}
}

func TestStopCanOvertakeSearch(t *testing.T) {
	var s Server
	if _, err := s.cancelSearch(t.Context(), api.SessionCancelSearchParams{SearchID: "pending"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.fileSearches.begin(t.Context(), "pending"); !errors.Is(err, context.Canceled) {
		t.Fatalf("early stop: %v", err)
	}
	if s.fileSearches.active != 0 || len(s.fileSearches.stopped) != 0 {
		t.Fatal("retained a stopped search")
	}
}
