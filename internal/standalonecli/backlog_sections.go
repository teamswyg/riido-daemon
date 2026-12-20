package standalonecli

import (
	"context"
	"encoding/json"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) BacklogSections(ctx context.Context, team string) ([]userapi.BacklogSection, error) {
	return s.reader.BacklogSections(ctx, team)
}

func (s *Service) BacklogList(ctx context.Context, team, section string, page userapi.ActivityPagination) (*userapi.BacklogPage, error) {
	return s.reader.BacklogList(ctx, team, section, page)
}

func (s *Service) SectionPage(ctx context.Context, team string, o userapi.SectionFilter) (json.RawMessage, error) {
	return s.reader.SectionPage(ctx, team, o)
}
