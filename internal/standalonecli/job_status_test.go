package standalonecli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestJobReadWaitAndCancelPreview(t *testing.T) {
	now := time.Now().UTC()
	job := userauth.JobStatus{ID: "job_" + strings.Repeat("a", 64), WorkID: "work", WorkspaceID: "workspace", ThreadID: "thread", State: "queued", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	store := &testStore{present: true, credential: userauth.Credential{AccessToken: "read-fixture", TokenType: "Bearer", RefreshToken: "fixture-refresh", SessionID: "fixture-login", ExpiresAt: now.Add(time.Hour)}}
	reads := 0
	service, browsers := testLoginService(t, store, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer read-fixture" {
			t.Error("expected protected read")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/graphql":
			_, _ = w.Write([]byte(`{"data":{"getMyAccountInfo":{"id":"user-1","username":"Fixture","email":"fixture@example.test"}}}`))
		case "/oauth/cli/job-status":
			var q map[string]string
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q) != 1 || q["job_id"] != job.ID {
				t.Error("incorrect job request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			reads++
			out := job
			if reads >= 4 {
				out.State = "applied"
				out.ResultMessageID = "message"
			}
			_ = json.NewEncoder(w).Encode(out)
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if got, _, err := service.jobRead(context.Background(), "bad", false, nil); !errors.Is(err, userapi.ErrInvalidRequest) || got.ID != "" {
		t.Fatalf("invalid ID: %+v %v", got, err)
	}
	for _, tc := range []struct {
		action, state string
		dry           bool
	}{{"status", "queued", false}, {"cancel", "queued", true}, {"wait", "applied", false}} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		got, err := service.Job(ctx, job.ID, tc.action, tc.dry)
		cancel()
		if err != nil || got.State != tc.state {
			t.Fatalf("%s: got %+v err %v", tc.action, got, err)
		}
	}
	if *browsers != 0 || reads != 4 {
		t.Fatalf("unexpected reads %d or browser requests %d", reads, *browsers)
	}
}
