package daemon

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/vcs"
)

func (s *Server) sessionChanges(ctx context.Context, params api.SessionChangesParams) (api.SessionChanges, error) {
	if s.deps.CheckoutChanges == nil {
		return api.SessionChanges{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon cannot read checkout changes"}
	}
	session, err := s.own(params.Session, "")
	if err != nil {
		return api.SessionChanges{}, err
	}
	dir := ""
	for _, window := range session.Windows {
		for _, pane := range window.Panes {
			if pane.ID == params.Pane && !pane.Dead {
				dir = pane.Dir
			}
		}
	}
	if dir == "" {
		return api.SessionChanges{}, invalidParams(errors.New("the session has no live pane with a known directory at that id"))
	}
	var pattern *regexp.Regexp
	if params.Contains != "" {
		query := params.Contains
		if len(query) > 512 {
			return api.SessionChanges{}, invalidParams(errors.New("content search is limited to 512 bytes"))
		}
		if !strings.ContainsFunc(query, unicode.IsUpper) {
			query = "(?i)" + query
		}
		pattern, err = regexp.Compile(query)
		if err != nil {
			return api.SessionChanges{}, invalidParams(errors.New("invalid content search regular expression"))
		}
	}
	changes, err := s.deps.CheckoutChanges(ctx, dir, vcs.DiffQuery{Path: params.Path, Contains: pattern})
	if err != nil {
		return api.SessionChanges{}, err
	}
	files := make([]api.ChangedFile, 0, len(changes.Files))
	for _, file := range changes.Files {
		files = append(files, api.ChangedFile{Path: file.Path, Status: file.Status, Patch: file.Patch, Problem: file.Problem, Deferred: file.Deferred})
	}
	return api.SessionChanges{Root: changes.Root, Files: files, Unsearched: changes.Unsearched}, nil
}
