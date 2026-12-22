package standalonecli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
)

type decisionFixture struct {
	t                     *testing.T
	scenario              string
	posts, signs, prompts int
	target                TerminalTarget
}

func (f *decisionFixture) Do(ctx context.Context, r *http.Request) (*http.Response, error) {
	f.posts++
	var q terminalRequest
	if r.Method != http.MethodPost || r.URL.Path != "/oauth/cli/terminal-decisions" || r.GetBody != nil || json.NewDecoder(r.Body).Decode(&q) != nil || q.Target != f.target {
		f.t.Fatal("invalid preview")
	}
	resp := &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}
	if f.posts == 1 {
		if q.Challenge != "" || q.Signature != "" {
			f.t.Fatal("premature signature")
		}
		if f.scenario == "browser" {
			resp.StatusCode = http.StatusNotFound
			return resp, nil
		}
		raw, err := json.Marshal(q.Target)
		if err != nil {
			f.t.Fatal(err)
		}
		h := sha256.Sum256(raw)
		if f.scenario == "different" {
			h[0] ^= 1
		}
		offer, err := json.Marshal(terminalOffer{InstallationPublicKey: securecredential.InstallationPublicKey{Algorithm: securecredential.InstallationKeyAlgorithm, KeyFingerprint: strings.Repeat("a", 64), PublicKey: "fixture"}, TargetHash: hex.EncodeToString(h[:]), Challenge: strings.Repeat("a", 43)})
		if err != nil {
			f.t.Fatal(err)
		}
		resp.Body = io.NopCloser(strings.NewReader(string(offer)))
		return resp, nil
	}
	if f.posts != 2 || f.signs != 1 || q.Signature != "fixture" || q.Challenge != strings.Repeat("a", 43) {
		f.t.Fatal("proof missing or replayed")
	}
	if f.scenario == "lost" {
		return nil, io.EOF
	}
	if f.scenario == "once" || f.scenario == "incomplete" {
		body := "{\"code\":\"fixture\",\"state\":\"approved\"}"
		if f.scenario == "incomplete" {
			body = "{}"
		}
		resp.Body = io.NopCloser(strings.NewReader(body))
		return resp, nil
	}
	resp.StatusCode = http.StatusNoContent
	return resp, nil
}

func (f *decisionFixture) SignTerminalDecision(_ context.Context, _ securecredential.InstallationPublicKey, p securecredential.TerminalDecisionProof) (string, error) {
	f.signs++
	if f.prompts != 1 || p.Action != f.target.Action || p.ClientID != "riido-cli" {
		f.t.Fatal("wrong proof sequence")
	}
	if f.scenario == "denied" {
		return "", io.EOF
	}
	return "fixture", nil
}

func TestTerminalDecisionSequence(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		posts, prompts, signs int
		err                   error
	}{
		{"success", 2, 1, 1, nil}, {"browser", 1, 0, 0, nil}, {"changed-role", 0, 0, 0, nil}, {"cancel", 1, 1, 0, ErrDecisionCancelled}, {"denied", 1, 1, 1, ErrDecisionFailed}, {"different", 1, 0, 0, ErrDecisionFailed}, {"lost", 2, 1, 1, ErrDecisionUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &decisionFixture{t: t, scenario: tc.name, target: TerminalTarget{Action: "attachment-delete", Team: "team", Component: "task", File: "file", Version: strings.Repeat("a", 64)}}
			if tc.name == "changed-role" {
				f.target.Action = "member-role"
			}
			done, err := runTerminalDecision(t.Context(), f, f, "https://example.invalid", f.target, func() error {
				f.prompts++
				if tc.name == "cancel" {
					return ErrDecisionCancelled
				}
				return nil
			}, nil)
			if !errors.Is(err, tc.err) || done != (tc.name == "success") || tc.posts != f.posts || tc.signs != f.signs || tc.prompts != f.prompts {
				t.Fatal(done, err, f.posts, f.prompts, f.signs)
			}
		})
	}
}

func TestNeverReofferDeclinedEverydayPermissions(t *testing.T) {
	store := &workspaceTestStore{testStore: &testStore{}, slots: map[[3]string]*testStore{}}
	if n := len(missingScopes(t.Context(), store, "workspace", "parent", "work:write")); n != 18 {
		t.Fatal(n)
	}
	store.slots[[3]string{"workspace", "parent", "work:write"}] = &testStore{present: true}
	if offered := missingScopes(t.Context(), store, "workspace", "parent", "comment:write"); len(offered) != 14 {
		t.Fatal(offered)
	}
	for _, other := range [][2]string{{"workspace", "other"}, {"other", "parent"}} {
		if n := len(missingScopes(t.Context(), store, other[0], other[1], "comment:write")); n != 18 {
			t.Fatal(n)
		}
	}
}

func TestAgentReviewRequiresFixedOriginAndPinnedPreview(t *testing.T) {
	v := TerminalTarget{Action: "trash-delete", Workspace: "ws", Component: "task", Version: strings.Repeat("b", 64)}
	u, err := DeletionReviewURL("https://monolith.api.riido.io", v)
	if err != nil || u != "https://staging.v2.app.riido.io/oauth/cli/permanent-deletion?component=task&version="+v.Version+"&workspace=ws" {
		t.Fatal("wrong browser destination")
	}
	if _, err = DeletionReviewURL("https://unknown.invalid", v); err == nil {
		t.Fatal("unexpected origin")
	}
	v.Version = ""
	if _, err = DeletionReviewURL("https://monolith.riido.io", v); err == nil {
		t.Fatal("unversioned handoff")
	}
}

func TestOneTimeDecisionRequiresApprovalResponse(t *testing.T) {
	for _, action := range []string{"session-once", "comment-once"} {
		for _, scenario := range []string{"once", "incomplete"} {
			f := &decisionFixture{t: t, scenario: scenario, target: TerminalTarget{Action: action, Request: strings.Repeat("a", 43)}}
			var result approvalCode
			ok, err := runTerminalDecision(t.Context(), f, f, "https://example.invalid", f.target, func() error { f.prompts++; return nil }, &result)
			if f.prompts != 1 || f.posts != 2 || f.signs != 1 {
				t.Fatal("unexpected number of decisions")
			}
			if scenario == "once" {
				if err != nil || !ok || result.Code != "fixture" || result.State != "approved" {
					t.Fatal("missing one-time approval")
				}
			} else if ok || !errors.Is(err, ErrDecisionFailed) {
				t.Fatal("accepted incomplete approval")
			}
		}
	}
}
