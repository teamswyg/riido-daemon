package userapi

import (
	"context"
	"strconv"
	"time"
)

type BillingSummary struct {
	International *InternationalBilling `json:"international,omitempty"`
	WorkspaceID   string                `json:"workspaceId"`
	Subscription  *BillingSubscription  `json:"subscription"`
	LatestInvoice *BillingInvoice       `json:"latestInvoice"`
	Upcoming      []BillingEstimate     `json:"upcoming"`
}

type BillingSubscription struct {
	Plan            string     `json:"plan"`
	Trial           bool       `json:"trial"`
	Interval        int        `json:"interval"`
	EndDate         *time.Time `json:"endDate"`
	CancelledAt     *time.Time `json:"cancelledAt"`
	NextRenewalDate *time.Time `json:"nextRenewalDate"`
	NextPlan        string     `json:"nextPlan,omitempty"`
}

type BillingInvoice struct {
	Status          string     `json:"status"`
	Amount          int        `json:"amount"`
	Currency        string     `json:"currency"`
	CreatedAt       *time.Time `json:"createdAt"`
	CancelledAmount *int       `json:"cancelledAmount"`
}

type BillingEstimate struct {
	Date     *time.Time `json:"date"`
	Currency string     `json:"currency"`
	Total    int        `json:"total"`
}

func validCurrency(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

func (r Reader) Billing(ctx context.Context, workspace string) (BillingSummary, error) {
	if !ValidThreadReadID(workspace) {
		return BillingSummary{}, ErrInvalidRequest
	}
	const query = `query CLIBilling($workspace:String!){
        getCLIBilling(workspaceId:$workspace){
            workspaceId
            subscription{plan trial interval endDate cancelledAt nextRenewalDate nextPlan}
            latestInvoice{status amount currency createdAt cancelledAmount}
            upcoming{date currency total}
  international{subscriptionStatus invoiceState latestInvoice{status currency amountMinor createdAt}}
        }
    }`
	var data struct {
		Summary BillingSummary `json:"getCLIBilling"`
	}
	if err := r.read(ctx, query, map[string]string{"workspace": workspace}, &data); err != nil {
		return BillingSummary{}, err
	}
	result := data.Summary
	if result.WorkspaceID != workspace || result.Upcoming == nil {
		return BillingSummary{}, ErrInvalidResponse
	}
	if sub := result.Subscription; sub != nil && (!ValidThreadReadID(sub.Plan) || sub.NextPlan != "" && !ValidThreadReadID(sub.NextPlan)) {
		return BillingSummary{}, ErrInvalidResponse
	}
	if inv := result.LatestInvoice; inv != nil && (!ValidThreadReadID(inv.Status) || !validCurrency(inv.Currency)) {
		return BillingSummary{}, ErrInvalidResponse
	}
	for _, item := range result.Upcoming {
		if !validCurrency(item.Currency) {
			return BillingSummary{}, ErrInvalidResponse
		}
	}
	if intl := result.International; intl != nil && (result.LatestInvoice != nil || len(result.Upcoming) > 0 || !intl.valid()) {
		return BillingSummary{}, ErrInvalidResponse
	}
	return result, nil
}

// Keep the provider's exact minor units in machine output. No floating point
// conversion or provider contact data crosses the CLI boundary.
type InternationalBilling struct {
	SubscriptionStatus string                `json:"subscriptionStatus"`
	InvoiceState       string                `json:"invoiceState"`
	LatestInvoice      *InternationalInvoice `json:"latestInvoice"`
}

type InternationalInvoice struct {
	Status      string    `json:"status"`
	Currency    string    `json:"currency"`
	AmountMinor string    `json:"amountMinor"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (b InternationalBilling) valid() bool {
	switch b.SubscriptionStatus {
	case "active", "cancelled", "past_due", "unpaid", "paused", "expired":
	case "unknown":
		return b.InvoiceState == "unavailable" && b.LatestInvoice == nil
	default:
		return false
	}
	inv := b.LatestInvoice
	switch b.InvoiceState {
	case "empty", "unavailable":
		return inv == nil
	case "available":
		if inv == nil || inv.Currency != "USD" || inv.CreatedAt.IsZero() {
			return false
		}
	default:
		return false
	}
	switch inv.Status {
	case "paid", "pending", "void", "refunded", "partial_refund":
		n, err := strconv.ParseUint(inv.AmountMinor, 10, 53)
		return err == nil && strconv.FormatUint(n, 10) == inv.AmountMinor
	default:
		return false
	}
}
