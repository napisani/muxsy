package daemon

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agentdocs"
	"github.com/napisani/muxsy/internal/webui"
)

func (s *Server) guides() ([]agentdocs.Doc, error) {
	docs := slices.Clone(agentdocs.All())
	if guide := webui.SDKGuide(); guide != "" {
		docs = append(docs, agentdocs.Parse("sdk", guide))
	}
	if s.deps.ManagePlugins == nil {
		return docs, nil
	}
	status, err := s.deps.ManagePlugins(api.PluginParams{})
	if err != nil {
		return nil, err
	}
	for _, entry := range status.Plugins {
		if entry.Disabled || entry.Active == "" {
			continue
		}
		guides := webui.PluginGuides(s.deps.PluginSource, entry.ID)
		for _, id := range slices.Sorted(maps.Keys(guides)) {
			docs = append(docs, agentdocs.Doc{ID: id, Title: id, Summary: "Documentation from the installed plugin " + entry.ID, Text: guides[id]})
		}
	}
	return docs, nil
}

func (s *Server) listDocs(_ context.Context, _ struct{}) (api.Docs, error) {
	docs, err := s.guides()
	return wireDocs(docs), err
}

func (s *Server) readDoc(_ context.Context, p api.DocsReadParams) (api.Doc, error) {
	if p.Declarations {
		if p.Section != "" {
			return api.Doc{}, invalidParams(fmt.Errorf("request a section or declarations, not both"))
		}
		if p.Doc != "sdk" {
			return api.Doc{}, invalidParams(fmt.Errorf("only sdk supplies declarations"))
		}
		body, err := webui.SDKDeclarations()
		return api.Doc{ID: "sdk", Title: "@muxsy/sdk", Text: body}, err
	}
	docs, err := s.guides()
	if err != nil {
		return api.Doc{}, err
	}
	ids := make([]string, 0, len(docs))
	for _, doc := range docs {
		if doc.ID == p.Doc {
			if p.Section != "" {
				part, ok := doc.Section(p.Section)
				if !ok {
					return api.Doc{}, invalidParams(fmt.Errorf("no section %q in %s; see docs_list for the headings", p.Section, p.Doc))
				}
				doc.Text = part
			}
			return wireDoc(doc), nil
		}
		ids = append(ids, doc.ID)
	}
	return api.Doc{}, invalidParams(fmt.Errorf("no doc named %q; this muxsy has %s", p.Doc, strings.Join(ids, ", ")))
}
