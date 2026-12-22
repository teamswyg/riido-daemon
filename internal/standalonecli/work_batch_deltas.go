package standalonecli

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// Keep the single-selection wire format (including its receipt keys) unchanged.
type BatchChanges struct {
	userauth.WorkFields
	BatchDeltas
}

type BatchDeltas struct {
	AddMembers    []string `json:"addMembers,omitempty"`
	RemoveMembers []string `json:"removeMembers,omitempty"`
	AddLabels     []string `json:"addLabels,omitempty"`
	RemoveLabels  []string `json:"removeLabels,omitempty"`
}

func (d BatchDeltas) Empty() bool {
	return len(d.AddMembers)+len(d.RemoveMembers)+len(d.AddLabels)+len(d.RemoveLabels) == 0
}

func (d BatchDeltas) Valid(f userauth.WorkFields) bool {
	for _, g := range []struct {
		add, remove []string
		replace     bool
	}{
		{d.AddMembers, d.RemoveMembers, f.MemberIDs != nil || f.AddMember != nil || f.RemoveMember != nil},
		{d.AddLabels, d.RemoveLabels, f.LabelIDs != nil || f.AddLabel != nil || f.RemoveLabel != nil},
	} {
		seen := map[string]bool{}
		for _, v := range slices.Concat(g.add, g.remove) {
			if g.replace || v == "" || seen[v] {
				return false
			}
			seen[v] = true
		}
	}
	return true
}

// Resolve every selector against the same paginated option set. Never modify
// the original flags: a read-session retry resolves names again.
func (d BatchDeltas) resolve(ctx context.Context, r userapi.Reader, workspace, team string) (BatchDeltas, map[string]string, error) {
	if d.Empty() {
		return d, nil, nil
	}
	aliases := map[string]string{}
	for _, g := range []struct {
		kind        string
		add, remove *[]string
	}{{"members", &d.AddMembers, &d.RemoveMembers}, {"labels", &d.AddLabels, &d.RemoveLabels}} {
		selectors := slices.Concat(*g.add, *g.remove)
		if len(selectors) == 0 {
			continue
		}
		q := userapi.WorkOptionsRequest{WorkspaceID: workspace, TeamID: team, Kind: g.kind, Page: 1, Limit: 100, Full: g.kind == "members"}
		matches, err := resolveOptionIDs(ctx, r, q, selectors, aliases)
		if err != nil {
			return BatchDeltas{}, nil, err
		}
		n := len(*g.add)
		*g.add, *g.remove = matches[:n], matches[n:]
	}
	return d, aliases, nil
}

// Apply only the requested differences to each task's own snapshot. The
// confirmation includes the resulting lists, the write pins updatedAt, and
// retries identify the original operation independently of the snapshot.
func (d BatchDeltas) apply(w userapi.Work, f userauth.WorkFields, aliases map[string]string) (*userauth.WorkFields, error) {
	if len(d.AddMembers)+len(d.RemoveMembers) > 0 {
		ids := make([]string, 0, len(w.ComponentMembers))
		for _, m := range w.ComponentMembers {
			id := ""
			if m.TeamMember != nil {
				id = m.TeamMember.ID
			} else if m.WorkspaceMember != nil {
				id = m.WorkspaceMember.ID
			}
			if id == "" {
				return nil, userapi.ErrInvalidResponse
			}
			ids = append(ids, id)
		}
		f.MemberIDs = mergeBatchIDs(ids, d.AddMembers, d.RemoveMembers, aliases)
	}
	if len(d.AddLabels)+len(d.RemoveLabels) > 0 {
		ids := make([]string, 0, len(w.ComponentLabels))
		for _, l := range w.ComponentLabels {
			if l.Label == nil || l.Label.ID == "" {
				return nil, userapi.ErrInvalidResponse
			}
			ids = append(ids, l.Label.ID)
		}
		f.LabelIDs = mergeBatchIDs(ids, d.AddLabels, d.RemoveLabels, nil)
	}
	for _, ids := range []*[]string{f.MemberIDs, f.LabelIDs} {
		if ids != nil && len(*ids) > 256 {
			return nil, userapi.ErrInvalidRequest
		}
	}
	return &f, nil
}

func mergeBatchIDs(current, add, remove []string, aliases map[string]string) *[]string {
	seen := map[string]bool{}
	for _, id := range remove {
		seen[id] = true
	}
	out := make([]string, 0, len(current)+len(add))
	for _, id := range slices.Concat(current, add) {
		key := id
		if teamID := aliases[id]; teamID != "" {
			key = teamID
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, id)
		}
	}
	return &out
}

func registerMemberAlias(item userapi.WorkOption, aliases map[string]string) error {
	if len(item.Details) == 0 {
		return nil
	}
	var details struct {
		WorkspaceMemberID string `json:"workspaceMemberId"`
	}
	if json.Unmarshal(item.Details, &details) != nil {
		return userapi.ErrInvalidResponse
	}
	if id := details.WorkspaceMemberID; id != "" {
		if other := aliases[id]; other != "" && other != item.ID {
			return userapi.ErrInvalidResponse
		}
		aliases[id] = item.ID
	}
	return nil
}
