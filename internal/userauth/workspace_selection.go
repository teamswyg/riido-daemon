package userauth

import (
	"context"
	"slices"
)

// This is the explicit list of durable workspace permissions. One-off
// operations, account login and device repair never use this offer.
func EverydayWriteScopes() []string {
	return []string{
		WorkWriteScope, WorkManageScope, WorkDatesScope, CommentWriteScope, ReactionWriteScope,
		PlanningManageScope, WorkHierarchyScope, WorkRelationsScope, WorkMaterialsScope, DocumentManageScope,
		CommentManageScope, ProjectManageScope, MeetingEditScope, MeetingOrganizeScope,
		MeetingScheduleScope, MeetingTrashScope, NotificationManageScope, AgentExecuteScope, SessionWriteScope,
	}
}

func validOffer(required string, scopes []string) bool {
	if len(scopes) == 0 {
		return true
	}
	allowed := EverydayWriteScopes()
	if !slices.Contains(allowed, required) || len(scopes) >= len(allowed) {
		return false
	}
	for i, s := range scopes {
		if s == required || !slices.Contains(allowed, s) || slices.Contains(scopes[:i], s) {
			return false
		}
	}
	return true
}

type selectionResponse struct {
	tokenResponse
	Additional []tokenResponse `json:"additional_grants"`
}

func (selectionResponse) String() string   { return "[redacted workspace selection]" }
func (selectionResponse) GoString() string { return "[redacted workspace selection]" }

func (r selectionResponse) credentials(required string, offered []string) (Credential, []Credential, error) {
	if !validOffer(required, offered) || r.Scope != required || r.RefreshToken == "" || len(r.Additional) > len(offered) {
		return Credential{}, nil, failure("INVALID_RESPONSE")
	}
	first, err := credentialFromToken(r.tokenResponse)
	if err != nil {
		return Credential{}, nil, err
	}
	var others []Credential
	seen := map[string]bool{required: true}
	used := map[string]bool{first.AccessToken: true, first.RefreshToken: true}
	for _, raw := range r.Additional {
		if r.AuthOrigin != AuthOriginBrowser || raw.AuthOrigin != AuthOriginBrowser || !slices.Contains(offered, raw.Scope) || seen[raw.Scope] || raw.RefreshToken == "" || used[raw.RefreshToken] || used[raw.AccessToken] || raw.AccessToken == raw.RefreshToken {
			return Credential{}, nil, failure("INVALID_RESPONSE")
		}
		item, err := credentialFromToken(raw)
		if err != nil {
			return Credential{}, nil, err
		}
		seen[raw.Scope] = true
		used[item.AccessToken], used[item.RefreshToken] = true, true
		others = append(others, item)
	}
	return first, others, nil
}

// WaitWorkspaceSelection returns additional approvals to the protected store
// layer only. The caller of a write operation receives only its own bearer.
func (a *Authorization) WaitWorkspaceSelection(ctx context.Context) (Credential, []Credential, error) {
	primary, err := a.Wait(ctx)
	if err != nil {
		return Credential{}, nil, err
	}
	return primary, a.additional, nil
}
