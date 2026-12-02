package standalonecli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func (s *Service) readRunRecord(ctx context.Context, session userauth.SessionReadClient, workspace, task, thread string) (userauth.RunView, error) {
	body, err := json.Marshal(map[string]string{"workspace_id": workspace, "task_id": task, "thread_id": thread})
	if err != nil {
		return userauth.RunView{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.origin+"/oauth/cli/run-record", bytes.NewReader(body))
	if err != nil {
		return userauth.RunView{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := session.DoRead(ctx, req)
	if err != nil {
		return userauth.RunView{}, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound:
		return userauth.RunView{}, userapi.ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return userauth.RunView{}, &userauth.Error{Code: "SESSION_NOT_AUTHORIZED"}
	case http.StatusOK:
	default:
		return userauth.RunView{}, &userauth.Error{Code: "RUN_UNAVAILABLE"}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 128<<10+1))
	if err != nil || len(raw) > 128<<10 {
		return userauth.RunView{}, &userauth.Error{Code: "INVALID_RESPONSE"}
	}
	return userauth.DecodeRunView(raw)
}
