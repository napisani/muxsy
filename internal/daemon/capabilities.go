package daemon

import (
	"context"
	"net/http"

	"github.com/napisani/muxsy/api"
)

func permitsNetworkMethod(ctx context.Context, method string) bool {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return true
	}
	switch method {
	case api.MethodClientRegister, api.MethodClientSwitch, api.MethodSessionCheckout, api.MethodSessionCache:
		return false
	}
	return true
}

type mcpCaller struct{}

func (s *Server) serveMCP(w http.ResponseWriter, r *http.Request) {
	s.serveRPC(w, r.WithContext(context.WithValue(r.Context(), mcpCaller{}, true)))
}

func (s *Server) permitsMCP(ctx context.Context, method string) bool {
	if ctx.Value(mcpCaller{}) == nil {
		return true
	}
	mode := api.MCPControl
	if s.deps.Capabilities != nil {
		mode = s.deps.Capabilities.MCP
	}
	return mode.Allows(method)
}

func (s *Server) feedbackCapabilities(enabled bool) *api.Capabilities {
	if s.deps.Capabilities == nil {
		return nil
	}
	policy := *s.deps.Capabilities
	policy.FeedbackCollection = enabled
	return &policy
}

func (s *Server) canSend() bool {
	return s.deps.Capabilities == nil || s.deps.Capabilities.AgentSend
}

func (s *Server) canLaunch() bool {
	return s.deps.Capabilities == nil || s.deps.Capabilities.AgentLaunch
}
