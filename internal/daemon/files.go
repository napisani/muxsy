package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/vcs"
)

func (s *Server) fileCheckout(ctx context.Context, p api.FileTarget, expected string) (vcs.FileCheckout, string, error) {
	if s.deps.Files == nil {
		return nil, "", &api.Error{Code: api.CodeUnsupported, Message: "worktree files are unavailable"}
	}
	scope, dir, err := s.changesPane(p.Session, p.Pane)
	if err != nil {
		return nil, "", err
	}
	root, err := s.deps.Files.OpenFiles(ctx, dir)
	if err != nil {
		return nil, "", err
	}
	key := fmt.Sprintf("%q", []string{string(s.deps.Self), string(scope.instance), scope.session, scope.short, scope.pane, root.Identity()})
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	if expected != "" && expected != digest {
		root.Close()
		return nil, "", invalidParams(errors.New("the pane changed checkouts; refresh Files"))
	}
	return root, digest, nil
}

func (s *Server) sessionFiles(ctx context.Context, p api.SessionFilesParams) (api.SessionFiles, error) {
	s.filePagesOnce.Do(func() { s.filePages = make(chan struct{}, 6) })
	select {
	case s.filePages <- struct{}{}:
		defer func() { <-s.filePages }()
	case <-ctx.Done():
		return api.SessionFiles{}, ctx.Err()
	}
	root, key, err := s.fileCheckout(ctx, p.FileTarget, p.Expected)
	if err != nil {
		return api.SessionFiles{}, err
	}
	defer root.Close()
	kinds := vcs.FileKinds(p.Kinds)
	paged := p.Directory != nil || p.Find != nil
	if !kinds.Valid() || kinds != nil && !paged || p.CountKinds && (paged || p.Offset != 0) {
		return api.SessionFiles{}, invalidParams(errors.New("invalid file kind filter"))
	}
	if paged || p.CountKinds {
		if p.Offset < 0 || p.Find != nil && (len(*p.Find) > 512 || p.Directory != nil) {
			return api.SessionFiles{}, invalidParams(errors.New("invalid file page"))
		}
		q := vcs.FileQuery{Find: p.Find, Offset: p.Offset, Kinds: kinds, CountKinds: p.CountKinds}
		if p.Directory != nil {
			q.Directory = *p.Directory
		}
		page, err := root.Page(ctx, q)
		if err != nil {
			return api.SessionFiles{}, err
		}
		return wireFiles(key, page), nil
	}
	paths, err := root.Paths(ctx, "")
	if err != nil {
		return api.SessionFiles{}, err
	}
	return wireFiles(key, vcs.FilePage{Paths: paths}), nil
}

func (s *Server) checkedRoot(ctx context.Context, p api.FileTarget, checkout string) (vcs.FileCheckout, error) {
	if checkout == "" {
		return nil, invalidParams(errors.New("missing checkout; refresh Files"))
	}
	root, _, err := s.fileCheckout(ctx, p, checkout)
	return root, err
}

func (s *Server) sessionFile(ctx context.Context, p api.SessionFileParams) (api.SessionFile, error) {
	if p.Path == "" {
		return api.SessionFile{}, invalidParams(errors.New("choose a file"))
	}
	root, err := s.checkedRoot(ctx, p.FileTarget, p.Checkout)
	if err != nil {
		return api.SessionFile{}, err
	}
	defer root.Close()
	paths, err := root.Paths(ctx, p.Path)
	if err != nil {
		return api.SessionFile{}, err
	}
	if len(paths) != 1 || paths[0] != p.Path {
		return api.SessionFile{}, invalidParams(errors.New("file unavailable in this worktree"))
	}
	text, err := root.Text(p.Path)
	if err != nil {
		return api.SessionFile{}, err
	}
	return api.SessionFile{Text: string(text.Data), Fingerprint: fmt.Sprintf("%x", sha256.Sum256(text.Data))}, nil
}

const (
	searchBytes = 256 << 20
	searchHits  = 500
)

type searchRegistry struct {
	mu      sync.Mutex
	active  int
	cancels map[string]context.CancelFunc
	stopped map[string]time.Time
}

func (r *searchRegistry) begin(ctx context.Context, id string) (context.Context, func(), error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if until, ok := r.stopped[id]; ok {
		delete(r.stopped, id)
		if time.Now().Before(until) {
			return nil, nil, context.Canceled
		}
	}
	if r.active >= 3 {
		return nil, nil, errors.New("too many worktree searches; try again shortly")
	}
	if len(id) > 128 || r.cancels[id] != nil {
		return nil, nil, invalidParams(errors.New("invalid or duplicate search id"))
	}
	ctx, cancel := context.WithCancel(ctx)
	r.active++
	if id != "" {
		if r.cancels == nil {
			r.cancels = make(map[string]context.CancelFunc)
		}
		r.cancels[id] = cancel
	}
	return ctx, func() {
		cancel()
		r.mu.Lock()
		defer r.mu.Unlock()
		r.active--
		delete(r.cancels, id)
	}, nil
}

func (s *Server) cancelSearch(_ context.Context, p api.SessionCancelSearchParams) (struct{}, error) {
	r := &s.fileSearches
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.SearchID == "" || len(p.SearchID) > 128 {
		return struct{}{}, invalidParams(errors.New("invalid search id"))
	}
	if cancel := r.cancels[p.SearchID]; cancel != nil {
		cancel()
		return struct{}{}, nil
	}
	// Concurrent RPC dispatch can deliver Stop before the search registers.
	if r.stopped == nil {
		r.stopped = make(map[string]time.Time)
	}
	now := time.Now()
	for id, until := range r.stopped {
		if !now.Before(until) {
			delete(r.stopped, id)
		}
	}
	if len(r.stopped) >= 256 {
		return struct{}{}, errors.New("too many pending search cancellations")
	}
	r.stopped[p.SearchID] = now.Add(15 * time.Second)
	return struct{}{}, nil
}

var searchComplete = errors.New("worktree search limit reached")

type searchMatch struct {
	path string
	line int
	text string
}

type searchResult struct {
	matches   []searchMatch
	skipped   int
	truncated bool
}

type fileScan struct {
	path  string
	bytes int
	hits  searchResult
}

func scanBatch(ctx context.Context, root vcs.FileCheckout, q vcs.FileSearch, batch []fileScan, workers int) error {
	var wg sync.WaitGroup
	for i := range min(workers, len(batch)) {
		wg.Go(func() {
			for j := i; j < len(batch) && ctx.Err() == nil; j += workers {
				item := &batch[j]
				read, err := root.Text(item.path)
				item.bytes = read.BytesRead
				if err != nil {
					item.hits.skipped++
					continue
				}
				if searchLines(ctx, q, &item.hits, item.path, read.Data) != nil {
					return
				}
			}
		})
	}
	wg.Wait()
	return ctx.Err()
}

func (s *Server) sessionSearch(ctx context.Context, p api.SessionSearchParams) (api.SessionSearch, error) {
	kinds := vcs.FileKinds(p.Kinds)
	if !kinds.Valid() {
		return api.SessionSearch{}, invalidParams(errors.New("invalid file kind filter"))
	}
	q, err := vcs.NewFileSearch(p.Query, p.Include, p.Exclude, p.Regex, p.CaseSensitive)
	if err != nil {
		return api.SessionSearch{}, invalidParams(err)
	}
	ctx, done, err := s.fileSearches.begin(ctx, p.SearchID)
	if err != nil {
		return api.SessionSearch{}, err
	}
	defer done()
	root, err := s.checkedRoot(ctx, p.FileTarget, p.Checkout)
	if err != nil {
		return api.SessionSearch{}, err
	}
	defer root.Close()
	var result searchResult
	if kinds != nil && len(kinds) == 0 {
		return wireSearch(result), nil
	}
	budget := searchBytes
	// Keep the read-ahead bounded and merge in Git order, not completion order.
	workers := min(6, runtime.GOMAXPROCS(0))
	batch := make([]fileScan, 0, workers*3)
	flush := func() error {
		if err := scanBatch(ctx, root, q, batch, workers); err != nil {
			return err
		}
		for _, item := range batch {
			if item.bytes > budget {
				result.truncated = true
				return searchComplete
			}
			budget -= item.bytes
			result.skipped += item.hits.skipped
			remaining := searchHits - len(result.matches)
			result.matches = append(result.matches, item.hits.matches[:min(remaining, len(item.hits.matches))]...)
			if item.hits.truncated || len(item.hits.matches) > remaining {
				result.truncated = true
				return searchComplete
			}
		}
		batch = batch[:0]
		return nil
	}
	err = root.Walk(ctx, "", func(path string) error {
		if !q.Includes(path) || !kinds.Includes(path) {
			return nil
		}
		if budget <= 0 {
			result.truncated = true
			return searchComplete
		}
		batch = append(batch, fileScan{path: path})
		// Taper down to one read as we approach the byte limit.
		if len(batch) == cap(batch) || len(batch) >= budget/vcs.MaxSourceBytes {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	if err != nil && !errors.Is(err, searchComplete) {
		return api.SessionSearch{}, err
	}
	return wireSearch(result), nil
}

func searchLines(ctx context.Context, q vcs.FileSearch, result *searchResult, path string, data []byte) error {
	for number := 1; len(data) > 0; number++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		data = rest
		line = bytes.TrimSuffix(line, []byte("\r"))
		at := q.Pattern.FindIndex(line)
		if at == nil {
			continue
		}
		if len(result.matches) >= searchHits {
			result.truncated = true
			break
		}
		start := max(0, at[0]-80)
		preview := strings.ToValidUTF8(string(line[start:min(len(line), start+320)]), "…")
		result.matches = append(result.matches, searchMatch{path: path, line: number, text: preview})
	}
	return nil
}
