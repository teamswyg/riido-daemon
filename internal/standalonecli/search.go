package standalonecli

import (
	"context"
	"encoding/json"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) Search(ctx context.Context, q userapi.WorkSearchRequest) (*userapi.WorkSearchPage, error) {
	return s.reader.Search(ctx, q)
}

func (s *Service) ExactWorkKey(ctx context.Context, q userapi.WorkReferenceRequest) (userapi.ResolvedWorkReference, error) {
	return s.reader.ResolveWorkReference(ctx, q)
}

func (s *Service) WorkOptions(ctx context.Context, q userapi.WorkOptionsRequest) (*userapi.WorkOptionsPage, error) {
	return s.reader.WorkOptions(ctx, q)
}

func (s *Service) TeamWorkList(ctx context.Context, q userapi.TeamWorkListRequest) (*userapi.TeamWorkListPage, error) {
	return s.reader.TeamWorkList(ctx, q)
}

func (s *Service) Inspect(ctx context.Context, q userapi.InspectRequest) (json.RawMessage, error) {
	return s.reader.Inspect(ctx, q)
}
