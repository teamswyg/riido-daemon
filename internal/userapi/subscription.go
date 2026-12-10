package userapi

import "context"

type SubscriptionTarget struct {
	Workspace string `json:"workspace"`
	Team      string `json:"team"`
	Kind      string `json:"kind"`
	ID        string `json:"id"`
}

func (q SubscriptionTarget) Valid() bool {
	return ValidThreadReadID(q.Workspace) && ValidThreadReadID(q.Team) && ValidThreadReadID(q.ID) && (q.Kind == "work" || q.Kind == "meeting" || q.Kind == "comment")
}

func (r Reader) Subscription(ctx context.Context, q SubscriptionTarget) (bool, error) {
	if !q.Valid() {
		return false, ErrInvalidRequest
	}
	var out struct {
		Value *bool `json:"getCLINotificationSubscription"`
	}
	const op = "query CLISubscription($workspace:String!,$team:String!,$kind:String!,$id:String!){getCLINotificationSubscription(workspaceId:$workspace,teamId:$team,kind:$kind,targetId:$id)}"
	if err := r.read(ctx, op, q, &out); err != nil {
		return false, err
	}
	if out.Value == nil {
		return false, ErrInvalidResponse
	}
	return *out.Value, nil
}
