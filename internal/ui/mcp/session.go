package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/present"
)

// addSessionTools registers the session tools, as muxsy session's commands.
func addSessionTools(defs *[]toolRegistration, t tools) {
	addTool(defs, api.MethodSessionList, &sdk.Tool{Name: "session_list", Description: "List the terminal sessions on every host muxsy links, most recently used first: each one's name (host/name for another host's), short id, stored category, alert and facets (host, repo, category, state, kind and labels). Includes configured categories and warnings; unknown names are preserved in Uncategorized. agent_list lists the agents in them."}, t.sessionList)
	addTool(defs, api.MethodSessionRemove, &sdk.Tool{Name: "session_kill", Description: "Remove a session by name or short id (host/name for another host's), as the picker does: its removal hooks may refuse, and the reason is the error."}, t.sessionKill)
	addTool(defs, api.MethodSessionSet, &sdk.Tool{Name: "session_set", Description: "Set a session's category, alert, remove-blocked text or a label; an empty value clears it. A label's value is key=value, or key= to remove that key. Use a name from session_list.categories, not the fallback tab. Edit init.lua to define new names. A remove-blocked text stops the session's removal."}, t.sessionSet)
}

type SessionListIn struct {
	All bool `json:"all,omitempty" jsonschema:"include sessions hidden by session.listing hooks"`
}

// Sessions is what session_list returns.
type Sessions struct {
	Sessions   []Session `json:"sessions"`
	Categories []string  `json:"categories"`
	Warnings   []string  `json:"warnings,omitempty"`
}

// Session is one listed session.
type Session struct {
	Name     string `json:"name" jsonschema:"host/name for another host's"`
	ID       string `json:"id" jsonschema:"its short id"`
	Category string `json:"category,omitempty"`
	Alert    string `json:"alert,omitempty"`
	// Facets are the values it is filtered and grouped by, its agents' too.
	Facets          present.FacetValues `json:"facets,omitempty"`
	Hidden          bool                `json:"hidden,omitempty"`
	UnknownCategory bool                `json:"unknown_category,omitempty"`
}

func (t tools) sessionList(ctx context.Context, _ *sdk.CallToolRequest, in SessionListIn) (*sdk.CallToolResult, Sessions, error) {
	return call(ctx, t, func(client *apiclient.Client) (Sessions, error) {
		list, err := client.ListSessions(ctx)
		if err != nil {
			return Sessions{}, err
		}
		listed := Sessions{Sessions: []Session{}, Categories: list.Categories, Warnings: list.Warnings}
		sessions := list.Visible()
		if in.All {
			sessions = list.All
		}
		present.ByRecency(sessions)
		facets, agents := present.NewFacets(list.Facets), present.IndexAgents(list.Agents)
		for _, session := range sessions {
			listed.Sessions = append(listed.Sessions, Session{
				Name: present.Qualified(session.Host, session.Name), ID: present.Qualified(session.Host, session.ShortID),
				Category: session.Category, Alert: session.Alert, Hidden: session.Hidden,
				Facets:          present.SessionFacets(session, agents),
				UnknownCategory: facets.Unlisted(session.Facets, api.FacetCategory),
			})
		}
		return listed, nil
	})
}

// KillIn is session_kill's input.
type KillIn struct {
	Session string `json:"session"`
}

// Killed is what session_kill reports.
type Killed struct {
	Warnings []string `json:"warnings,omitempty"`
}

func (t tools) sessionKill(ctx context.Context, _ *sdk.CallToolRequest, in KillIn) (*sdk.CallToolResult, Killed, error) {
	return call(ctx, t, func(client *apiclient.Client) (Killed, error) {
		removed, err := client.RemoveNamed(ctx, in.Session, t.caller)
		return Killed{Warnings: removed.Warnings}, err
	})
}

// SetIn is session_set's input.
type SetIn struct {
	Session string `json:"session"`
	Setting string `json:"setting" jsonschema:"category, alert, remove-blocked or label"`
	Value   string `json:"value"`
}

func (t tools) sessionSet(ctx context.Context, _ *sdk.CallToolRequest, in SetIn) (*sdk.CallToolResult, Empty, error) {
	return call(ctx, t, func(client *apiclient.Client) (Empty, error) {
		return Empty{}, client.SetSession(ctx, api.SessionSetParams{Session: in.Session, Setting: in.Setting, Value: in.Value})
	})
}
