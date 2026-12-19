package userauth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWorkChangeKeepsWorkspaceApprovalAndEmptyAssignment(t *testing.T) {
	const origin = "https://monolith.riido.io"
	attempts := 0
	reply := `{"data":{"applyCLIWorkChange":"created-task"}}`
	client := &Client{config: Config{Resource: origin, Scopes: []string{WorkWriteScope}}, http: &http.Client{Transport: sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		attempts++
		var req struct {
			Query     string
			Variables struct{ Input map[string]any }
		}
		if r.URL.String() != origin+"/graphql" || r.Header.Get("Authorization") != "Bearer approved" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Fatal("wrong destination or input")
		}
		v := req.Variables.Input
		if !strings.Contains(req.Query, "applyCLIWorkChange") || v["teamId"] != "team" || v["expectedUserId"] != "user" || v["parentGrantId"] != "login" || v["workspaceId"] != "ws" || v["idempotencyKey"] != "key" {
			t.Fatal("invalid approval target")
		}
		members, ok := v["memberIds"].([]any)
		if !ok || len(members) != 0 || v["labelIds"] != nil {
			t.Fatal("lost explicit assignment or changed labels")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}}
	title := "new"
	empty := []string{}
	q := WorkChange{Action: "CREATE", WorkspaceID: "ws", TeamID: "team", ExpectedUserID: "user", ParentGrantID: "login", Key: "key", WorkFields: WorkFields{Title: &title, MemberIDs: &empty}}
	g := Credential{AccessToken: "approved", TokenType: "Bearer", Scope: WorkWriteScope}
	if id, e := client.SubmitWorkChange(t.Context(), g, q); e != nil || id != "created-task" {
		t.Fatal("create failed", e)
	}
	reply = `{"errors":[{"extensions":{"code":"conflict"}}]}`
	if _, e := client.SubmitWorkChange(t.Context(), g, q); e == nil {
		t.Fatal("conflict appears successful")
	}
	for _, scope := range []string{"read", CommentWriteScope, SessionWriteScope} {
		g.Scope = scope
		if _, e := client.SubmitWorkChange(t.Context(), g, q); e == nil || attempts != 2 {
			t.Fatal("used wrong grant", scope)
		}
	}
}

func TestWorkChangeKeepsRetryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		status    int
		ext, want string
	}{{404, "", "WORK_CHANGE_NOT_FOUND"}, {403, "", "WORK_CHANGE_DENIED"}, {409, "", "WORK_CHANGE_CONFLICT"}, {429, "", "WORK_CHANGE_RATE_LIMITED"}, {503, "", "WORK_CHANGE_UNCONFIRMED"}, {200, "resource_exhausted", "WORK_CHANGE_LIMIT"}, {200, "not_found", "WORK_CHANGE_NOT_FOUND"}} {
		_, err := changeResult([]byte(`{"errors":[{"extensions":{"code":"`+tc.ext+`"}}]}`), tc.status, nil, "applyCLIWorkChange", nil)
		var e *Error
		if !errors.As(err, &e) || e.Code != tc.want {
			t.Errorf("%+v got %v", tc, err)
		}
	}
}

func TestMeetingEditConflict(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusConflict} {
		_, err := changeResult([]byte(`{"errors":[{"extensions":{"code":"conflict"}}]}`), status, nil, "applyCLIMeetingEdit", nil)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != "WORK_CHANGE_CONFLICT" {
			t.Errorf("status %d: %v", status, err)
		}
	}
}

func TestPlanLimitRequiresExplicitReason(t *testing.T) {
	for _, tc := range []struct{ code, reason, want string }{
		{"permission_denied", "plan_limit_exceeded", "WORK_CHANGE_LIMIT"},
		{"permission_denied", "", "WORK_CHANGE_DENIED"},
		{"permission_denied", "unknown", "WORK_CHANGE_DENIED"},
		{"authentication_required", "plan_limit_exceeded", "REAUTH_REQUIRED"},
		{"rate_limited", "", "WORK_CHANGE_RATE_LIMITED"},
	} {
		for _, field := range []string{"applyCLIWorkChange", "applyCLIProjectChange"} {
			raw := []byte(`{"errors":[{"message":"요금제 한도","extensions":{"code":"` + tc.code + `","reason":"` + tc.reason + `"}}]}`)
			_, err := changeResult(raw, http.StatusOK, nil, field, nil)
			if tc.code == "authentication_required" && errors.Is(err, ErrReauthRequired) {
				continue
			}
			var e *Error
			if !errors.As(err, &e) || e.Code != tc.want {
				t.Errorf("%s %+v got %v", field, tc, err)
			}
		}
	}
}
