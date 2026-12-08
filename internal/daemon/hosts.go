package daemon

import (
	"context"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
)

func (s *Server) createSession(ctx context.Context, params api.SessionCreateParams) (api.Created, error) {
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.Created{}, invalidParams(err)
	}
	created, err := s.deps.Lifecycle.Create(ctx, lifecycle.CreateRequest{Name: params.Name, Dir: dir, Unique: params.Unique})
	return wireCreated(created), err
}
