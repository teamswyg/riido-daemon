package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

type IntegrationStatus struct {
	WorkspaceID string `json:"workspaceId"`
	Provider    string `json:"provider"`
	Status      string `json:"status"`
	SettingsURL string `json:"settingsUrl"`
	Opened      bool   `json:"opened"`
}

func (s *Service) Integration(ctx context.Context, workspace, provider string, open bool) (IntegrationStatus, error) {
	var result IntegrationStatus
	if !userapi.ValidThreadReadID(workspace) || !userapi.ValidIntegration(provider) {
		return result, userapi.ErrInvalidRequest
	}
	origin, err := s.confirmationOrigin()
	if err != nil {
		return result, err
	}
	status, err := s.reader.IntegrationStatus(ctx, workspace, provider)
	if err != nil {
		return result, err
	}
	// Provider consent and revocation stay in the authenticated settings flow.
	// Only our own settings URL is returned, never an external OAuth redirect.
	result = IntegrationStatus{WorkspaceID: workspace, Provider: provider, Status: status, SettingsURL: origin + "/" + workspace + "/settings/workspace/integrations/" + provider}
	if open && s.openBrowser != nil {
		result.Opened = s.openBrowser(ctx, result.SettingsURL) == nil
	}
	return result, nil
}
