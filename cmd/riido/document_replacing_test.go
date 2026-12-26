package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestDocumentServerReplacingSaysNothingWasSaved(t *testing.T) {
	refused := fmt.Errorf("change: %w", userauth.ErrDocumentServerReplacing)
	unknown := fmt.Errorf("change: %w", &userauth.Error{Code: "WORK_CHANGE_UNCONFIRMED"})
	for name, finish := range map[string]func(contextIO, contextcli.Args, error) error{
		"work": func(c contextIO, a contextcli.Args, err error) error {
			return c.finishWorkChange("req", a, "", "ws", "team", "key", "", err)
		},
		"document": func(c contextIO, a contextcli.Args, err error) error {
			return c.fail(a.JSON, "req", documentChangeError(a, err))
		},
		"meeting": func(c contextIO, a contextcli.Args, err error) error {
			return c.fail(a.JSON, "req", meetingEditError(a, "RENAME", err))
		},
		"project": func(c contextIO, a contextcli.Args, err error) error {
			return c.fail(a.JSON, "req", projectChangeError(a, err, ""))
		},
	} {
		for _, asJSON := range []bool{true, false} {
			h := newContextHarness(t, nil)
			if finish(h.io, contextcli.Args{Options: contextcli.Options{JSON: asJSON}}, refused) == nil {
				t.Fatal(name, "refusal reported as success")
			}
			out := h.stdout.String() + h.stderr.String()
			if !strings.Contains(out, "문서는 바뀌지 않았습니다") || !strings.Contains(out, "같은 요청 키") || strings.Contains(out, "확인할 수 없") || strings.Contains(out, "receipt") {
				t.Errorf("%s json=%v: %s", name, asJSON, out)
			}
			if asJSON {
				var env struct {
					Error struct {
						Code      string
						Retryable bool
					}
				}
				if json.Unmarshal(h.stdout.Bytes(), &env) != nil || env.Error.Code != string(contextcli.CodeUnavailable) || !env.Error.Retryable {
					t.Errorf("%s: %s", name, h.stdout.String())
				}
			}
			h = newContextHarness(t, nil)
			_ = finish(h.io, contextcli.Args{Options: contextcli.Options{JSON: asJSON}}, unknown)
			if out := h.stdout.String() + h.stderr.String(); !strings.Contains(out, "결과를 확인할 수 없습니다") || strings.Contains(out, "바뀌지 않았습니다") {
				t.Errorf("%s json=%v unknown outcome: %s", name, asJSON, out)
			}
		}
	}
}
