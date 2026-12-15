package standalonecli

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/userapi"
)

type BillingResult struct {
	userapi.BillingSummary
	PlansURL   string `json:"plansUrl"`
	BillingURL string `json:"billingUrl"`
	Opened     bool   `json:"opened"`
}

func (s *Service) Billing(ctx context.Context, workspace, page string, interactive bool) (BillingResult, error) {
	var result BillingResult
	if page != "" && page != "plans" && page != "billing" {
		return result, userapi.ErrInvalidRequest
	}
	origin, err := s.confirmationOrigin()
	if err != nil {
		return result, err
	}
	summary, err := s.reader.Billing(ctx, workspace)
	if err != nil {
		return result, err
	}
	root := origin + "/" + workspace + "/settings/workspace/"
	result = BillingResult{BillingSummary: summary, PlansURL: root + "plans", BillingURL: root + "billing"}
	if interactive && page != "" && s.openBrowser != nil {
		result.Opened = s.openBrowser(ctx, root+page) == nil
	}
	return result, nil
}
