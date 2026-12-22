package userapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestBillingPreviousSchema(t *testing.T) {
	const diagnostic = `{"message":"Cannot query field \"international\" on type \"CLIBilling\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}`
	const unsupported = `{"data":null,"errors":[` + diagnostic + `]}`
	const legacy = `{"data":{"getCLIBilling":{"workspaceId":"ws","latestInvoice":{"status":"DONE","currency":"KRW","amount":1500},"upcoming":[]}}}`
	for _, tc := range []struct {
		name     string
		code     int
		body     string
		fallback bool
		wantErr  error
	}{
		{"previous schema", http.StatusUnprocessableEntity, unsupported, true, nil},
		{"retry also unsupported", http.StatusUnprocessableEntity, unsupported, true, ErrUnavailable},
		{"retry denied", http.StatusUnprocessableEntity, unsupported, true, ErrPermission},
		{"partial data", http.StatusUnprocessableEntity, strings.Replace(unsupported, "null", "{}", 1), false, ErrUnavailable},
		{"other field", http.StatusUnprocessableEntity, strings.Replace(unsupported, "international", "something", 1), false, ErrUnavailable},
		{"mixed errors", http.StatusUnprocessableEntity, `{"errors":[` + diagnostic + `,{"extensions":{"code":"permission_denied"}}]}`, false, ErrUnavailable},
		{"wrong code", http.StatusUnprocessableEntity, strings.Replace(unsupported, "GRAPHQL_VALIDATION_FAILED", "permission_denied", 1), false, ErrUnavailable},
		{"server error", http.StatusServiceUnavailable, unsupported, false, ErrUnavailable},
		{"no login", http.StatusUnauthorized, unsupported, false, ErrAuthentication},
		{"denied", http.StatusForbidden, unsupported, false, ErrPermission},
		{"limited", http.StatusTooManyRequests, unsupported, false, ErrRateLimited},
		{"malformed", http.StatusUnprocessableEntity, "{", false, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count := 0
			r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
				count++
				var b struct {
					Query     string
					Variables map[string]string
				}
				if json.NewDecoder(req.Body).Decode(&b) != nil || req.Method != http.MethodPost || !strings.HasPrefix(b.Query, "query CLIBilling(") || b.Variables["workspace"] != "ws" || strings.Contains(b.Query, "international") != (count == 1) {
					t.Fatal("scope changed during fallback")
				}
				if count == 1 {
					return response(tc.code, tc.body), nil
				}
				if !tc.fallback || count > 2 {
					t.Fatal("unexpected fallback")
				}
				switch tc.name {
				case "retry denied":
					return response(http.StatusForbidden, ""), nil
				case "retry also unsupported":
					return response(http.StatusUnprocessableEntity, unsupported), nil
				default:
					return response(http.StatusOK, legacy), nil
				}
			})}
			v, err := r.Billing(t.Context(), "ws")
			if !errors.Is(err, tc.wantErr) || (count == 2) != tc.fallback {
				t.Fatalf("calls=%d got %v want %v", count, err, tc.wantErr)
			}
			if err == nil && (!v.DomesticOnly || v.International != nil || v.LatestInvoice == nil || v.LatestInvoice.Amount != 1500 || v.LatestInvoice.Currency != "KRW") {
				t.Fatal("lost older server's domestic projection or warning")
			}
		})
	}
}
