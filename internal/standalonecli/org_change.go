package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

func (s *Service) OrganizationChange(ctx context.Context, i userapi.OrganizationInput, interactive bool) (*userapi.OrganizationChange, error) {
	origin, err := s.confirmationOrigin()
	if err != nil {
		return nil, err
	}
	a, err := userapi.PrepareOrganizationChange(ctx, s.reader.Endpoint, s.manager, i)
	if err != nil {
		return nil, err
	}
	a.ApprovalURL = origin + "/oauth/cli/organization?request=" + a.RequestID
	if interactive && s.openBrowser != nil {
		// Always return the same URL so a failed browser launch can be resumed.
		_ = s.openDecision(ctx, a.ApprovalURL)
	}
	return a, nil
}

func (s *Service) OrganizationStatus(ctx context.Context, id string) (*userapi.OrganizationChange, error) {
	return s.reader.OrganizationStatus(ctx, id)
}

// OpenOrganizationDecision opens only the URL of a freshly prepared proposal.
func (s *Service) OpenOrganizationDecision(ctx context.Context, change *userapi.OrganizationChange) {
	origin, err := s.confirmationOrigin()
	if err == nil && change != nil && userapi.ValidOrgRequestID(change.RequestID) && change.ApprovalURL == origin+"/oauth/cli/organization?request="+change.RequestID && s.openBrowser != nil {
		_ = s.openDecision(ctx, change.ApprovalURL)
	}
}
