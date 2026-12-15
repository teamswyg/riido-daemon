package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWorkspaceBillingReadAndConfirmation(t *testing.T) {
	const root = "https://staging.v2.app.riido.io/ws/settings/workspace/"
	const payload = `{"workspaceId":"ws","subscription":{"plan":"business","trial":true,"interval":1,"nextRenewalDate":"2027-01-11T00:00:00Z","nextPlan":"pro"},"latestInvoice":{"status":"success","currency":"KRW","amount":9000,"billingEmail":"private@example.test"},"upcoming":[{"currency":"KRW","total":8000}]}`
	response := payload
	var opened string
	calls := 0
	client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var req struct {
			Query     string
			Variables map[string]string
		}
		if r.URL.String() != "https://monolith.api.riido.io/graphql" || r.Header.Get("Authorization") != "Bearer fixture-access" || json.NewDecoder(r.Body).Decode(&req) != nil || !strings.HasPrefix(req.Query, "query CLIBilling(") || req.Variables["workspace"] != "ws" || strings.Contains(req.Query, "billingEmail") {
			t.Fatal("unexpected billing request")
		}
		body := `{"data":{"getCLIBilling":` + response + `}}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	store := &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}}
	service, err := standalonecli.New(standalonecli.Config{APIOrigin: "https://monolith.api.riido.io", Store: store, HTTPClient: client, OnApprovalWait: func() {
		t.Fatal("unexpected authorization wait on a workspace page")
	}, OpenBrowser: func(_ context.Context, url string) error { opened = url; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ flags, page, want string }{
		{"", "", "8000 KRW"},
		{"--open plans", "plans", "2027-01-11"},
		{"--open billing", "billing", "9000 KRW"},
		{"--open plans --json", "", "business"},
		{"--open billing --no-input", "", "business"},
	} {
		opened = ""
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		err := runWorkspace(h.io, strings.Fields("billing --workspace ws "+tc.flags))
		out := h.stdout.String()
		if err != nil || !strings.Contains(out, tc.want) || !strings.Contains(out, root+"plans") || strings.Contains(out, "private@") {
			t.Fatal(tc, err, out)
		}
		if strings.Contains(tc.flags, "--json") {
			var envelope struct {
				Data struct {
					Opened      *bool
					WorkspaceID string
				}
			}
			if json.Unmarshal(h.stdout.Bytes(), &envelope) != nil || envelope.Data.Opened == nil || *envelope.Data.Opened || envelope.Data.WorkspaceID != "ws" {
				t.Fatal(out)
			}
		}
		if tc.page != "" && opened != root+tc.page || tc.page == "" && opened != "" {
			t.Fatal("unexpected page", opened)
		}
	}
	if calls != 5 {
		t.Fatal("expected a fresh read for each preview", calls)
	}
	for _, bad := range []string{strings.Replace(payload, `"ws"`, `"other"`, 1), strings.Replace(payload, "KRW", "KRW\\n", 1), `{"workspaceId":"ws"}`} {
		response, opened = bad, ""
		h := newContextHarness(t, nil)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return service, nil }
		if runWorkspace(h.io, strings.Fields("billing --workspace ws --open plans")) == nil || opened != "" {
			t.Fatal("invalid response reached confirmation")
		}
	}
}

func TestWorkspaceBillingScope(t *testing.T) {
	for _, tc := range []struct {
		args  string
		agent bool
	}{
		{"billing --workspace ws --open https://example.org", false},
		{"billing --workspace ../ws", false},
		{"billing --workspace ws --open plans", true},
		{"billing --workspace ws cancel", false},
	} {
		env := map[string]string{}
		if tc.agent {
			env[contextcli.EnvRunToken] = "test-run"
		}
		h := newContextHarness(t, env)
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
			t.Fatal("unexpected credential access")
			return nil, nil
		}
		if runWorkspace(h.io, strings.Fields(tc.args)) == nil {
			t.Fatal(tc)
		}
	}
}

func TestWorkspaceBillingInternational(t *testing.T) {
	const summary = `{"workspaceId":"ws","subscription":{"plan":"pro","interval":1,"endDate":"2027-01-10T00:00:00Z"},"upcoming":[],"international":{"subscriptionStatus":"active","invoiceState":"available","latestInvoice":{"status":"paid","amountMinor":"1980","currency":"USD","createdAt":"2026-12-10T00:00:00Z","receiptUrl":"private-link","customerId":"private-id"}}}`
	const noInvoice = `{"workspaceId":"ws","subscription":{"plan":"pro","interval":1},"upcoming":[],"international":{"subscriptionStatus":"active","invoiceState":"empty","latestInvoice":null}}`
	replace := func(old, replacement string) string { return strings.Replace(summary, old, replacement, 1) }
	for _, tc := range []struct {
		name, data, want string
		json             bool
	}{
		{"paid", summary, "결제 완료 · 19.80 USD", false},
		{"minor units", summary, `"amountMinor":"1980"`, true},
		{"refunded", replace("paid", "refunded"), "환불 완료 · 19.80 USD", false},
		{"partly refunded", replace("paid", "partial_refund"), "부분 환불", false},
		{"free", replace("1980", "0"), "0.00 USD", false},
		{"one cent", replace("1980", "1"), "0.01 USD", false},
		{"large exact value", replace("1980", "9007199254740991"), "90071992547409.91 USD", false},
		{"period", summary, "현재 결제 기간 종료", false},
		{"empty", noInvoice, "최근 해외 청구 내역 없음", false},
		{"unavailable", strings.Replace(noInvoice, "empty", "unavailable", 1), "조회하지 못했습니다", false},
		{"bad currency", replace("USD", "KRW"), "", false},
		{"decimal minor units", replace("1980", "19.80"), "", false},
		{"imprecise", replace("1980", "9007199254740992"), "", false},
		{"unknown state", replace("available", "future"), "", false},
		{"bill despite failure", replace("available", "unavailable"), "", false},
		{"provider text", replace("paid", "private-link"), "", true},
		{"missing invoice", strings.Replace(noInvoice, "empty", "available", 1), "", true},
		{"mixed", replace(`"upcoming":[]`, `"upcoming":[{"total":20,"currency":"KRW"}]`), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: threadCLITransport(func(r *http.Request) (*http.Response, error) {
				var req struct{ Query string }
				if json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(req.Query, "international{subscriptionStatus invoiceState latestInvoice{status currency amountMinor createdAt}}") || strings.Contains(req.Query, "receiptUrl") {
					t.Fatal("unexpected CLI projection")
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":{"getCLIBilling":` + tc.data + `}}`))}, nil
			})}
			store := &cliMemoryStore{present: true, credential: userauth.Credential{SessionID: "fixture-session", AccessToken: "fixture-access", RefreshToken: "fixture-refresh", TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}}
			svc, err := standalonecli.New(standalonecli.Config{APIOrigin: "https://monolith.api.riido.io", Store: store, HTTPClient: client, OpenBrowser: func(context.Context, string) error { t.Fatal("unexpected browser"); return nil }})
			if err != nil {
				t.Fatal(err)
			}
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
			args := []string{"billing", "--workspace", "ws", "--open", "billing"}
			if tc.json {
				args = append(args, "--json")
			} else if tc.want != "" {
				args = append(args, "--no-input")
			}
			err = runWorkspace(h.io, args)
			out := h.stdout.String()
			if tc.json && err == nil {
				var envelope struct {
					Data standalonecli.BillingResult
				}
				if json.Unmarshal(h.stdout.Bytes(), &envelope) != nil || envelope.Data.Opened || envelope.Data.International == nil || envelope.Data.International.LatestInvoice == nil || envelope.Data.International.LatestInvoice.AmountMinor != "1980" || envelope.Data.International.LatestInvoice.Currency != "USD" {
					t.Fatal("invalid JSON billing amount or browser state", out)
				}
				var compact bytes.Buffer
				if e := json.Compact(&compact, h.stdout.Bytes()); e != nil {
					t.Fatal(e)
				}
				out = compact.String()
			}
			if (err != nil) != (tc.want == "") || !strings.Contains(out, tc.want) || strings.Contains(out+h.stderr.String(), "private-") || strings.Contains(out, "구독 종료") || strings.Contains(out, "1980 USD") {
				t.Fatalf("unexpected billing output %q, error %v", out, err)
			}
		})
	}
}

func TestWorkspaceBillingPreviousServerNotice(t *testing.T) {
	var b bytes.Buffer
	var result standalonecli.BillingResult
	result.DomesticOnly = true
	printBilling(&b, result)
	out := b.String()
	if !strings.Contains(out, "국내 청구 내역만") || !strings.Contains(out, "최근 국내 청구 내역 없음") || strings.Contains(out, "최근 청구 내역 없음") {
		t.Fatalf("overstated previous server coverage %q", out)
	}
	raw, err := json.Marshal(result)
	if err != nil || !bytes.Contains(raw, []byte(`"domesticOnly":true`)) {
		t.Fatal("missing machine-readable warning")
	}
}
