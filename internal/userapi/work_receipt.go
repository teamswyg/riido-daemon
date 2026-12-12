package userapi

import (
	"context"
	"encoding/json"
	"regexp"
)

var receiptKey = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

type WorkReceipt struct {
	Found  bool   `json:"found"`
	WorkID string `json:"workId,omitempty"`
}

func (r Reader) WorkReceipt(ctx context.Context, workspace, team, key string) (WorkReceipt, error) {
	if !ValidThreadReadID(workspace) || !ValidThreadReadID(team) || !receiptKey.MatchString(key) {
		return WorkReceipt{}, ErrInvalidRequest
	}
	const q = `query CLIWorkReceipt($ws:String!,$team:String!,$key:String!){getCLIWorkReceipt(workspaceId:$ws,teamId:$team,idempotencyKey:$key)}`
	var result struct {
		ID json.RawMessage `json:"getCLIWorkReceipt"`
	}
	if err := r.read(ctx, q, map[string]string{"ws": workspace, "team": team, "key": key}, &result); err != nil {
		return WorkReceipt{}, err
	}
	if string(result.ID) == "null" {
		return WorkReceipt{}, nil
	}
	var id string
	if json.Unmarshal(result.ID, &id) != nil || !ValidThreadReadID(id) {
		return WorkReceipt{}, ErrInvalidResponse
	}
	return WorkReceipt{Found: true, WorkID: id}, nil
}
