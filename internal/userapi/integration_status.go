package userapi

import "context"

func ValidIntegration(provider string) bool {
	switch provider {
	case "github", "figma", "slack", "google-calendar":
		return true
	default:
		return false
	}
}

func (r Reader) IntegrationStatus(ctx context.Context, workspace, provider string) (string, error) {
	if !ValidThreadReadID(workspace) || !ValidIntegration(provider) {
		return "", ErrInvalidRequest
	}
	const query = "query CLIIntegrationStatus($workspace:String!,$provider:String!){getCLIIntegrationStatus(workspaceId:$workspace,provider:$provider)}"
	var result struct {
		Status string `json:"getCLIIntegrationStatus"`
	}
	if err := r.read(ctx, query, map[string]string{"workspace": workspace, "provider": provider}, &result); err != nil {
		return "", err
	}
	switch result.Status {
	case "connected", "disconnected", "update", "error":
		return result.Status, nil
	default:
		return "", ErrInvalidResponse
	}
}
