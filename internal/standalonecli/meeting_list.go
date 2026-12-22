package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) Meetings(ctx context.Context, id, teamID string, workspace ...string) (*userapi.MeetingList, error) {
	return readWorkReference(ctx, s, id, teamID, workspace, true, func(r userapi.Reader, id, team string) (*userapi.MeetingList, error) {
		return r.Meetings(ctx, id, team)
	})
}

func (s *Service) TeamMeetings(ctx context.Context, q userapi.TeamMeetingRequest) (userapi.TeamMeetingPage, error) {
	return s.reader.TeamMeetings(ctx, q)
}

func (s *Service) MeetingLinks(ctx context.Context, q userapi.MeetingLinksRequest, detail ...bool) (userapi.MeetingLinksPage, error) {
	return s.reader.MeetingLinks(ctx, q, detail...)
}

func (s *Service) MeetingTemplates(ctx context.Context, q userapi.MeetingTemplatesRequest) (userapi.MeetingTemplatesPage, error) {
	return s.reader.MeetingTemplates(ctx, q)
}

func (s *Service) MeetingCards(ctx context.Context, q userapi.MeetingPageRequest) (userapi.MeetingCardsPage, error) {
	return s.reader.MeetingCards(ctx, q)
}
