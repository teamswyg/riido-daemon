package standalonecli

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestWorkBatchMultiDelta(t *testing.T) {
	priority, score := "priority", 4.0
	svc, f := newWorkBatchFixture(t, func(_ *workBatchFixture, _ http.ResponseWriter, c userauth.WorkChange) bool {
		if c.MemberIDs == nil || !slices.Equal(*c.MemberIDs, []string{"mem", "mem2"}) || c.LabelIDs == nil || !slices.Equal(*c.LabelIDs, []string{"label-id"}) || c.PriorityScore == nil || *c.PriorityScore != score {
			t.Errorf("incomplete write: %+v", c)
		}
		return false
	})
	q := WorkBatchRequest{WorkspaceID: "workspace-one", TeamID: "team-one", Action: "UPDATE", Key: "repeat", Targets: []string{"task-one", "task-two"}, Changes: userauth.WorkFields{PriorityID: &priority, PriorityScore: &score}, Deltas: BatchDeltas{AddMembers: []string{"id:mem", "id:mem2"}, AddLabels: []string{"qa"}}}
	p, e := svc.WorkBatch(t.Context(), q, "")
	if e != nil || len(p.Items) != 2 || p.Items[0].Effective == nil || len(p.Changes.AddMembers) != 2 {
		t.Fatal(p, e)
	}
	for _, bad := range [][]string{{"qa", "id:label-id"}, {"missing", "qa"}, {"Same", "qa"}} {
		altered := q
		altered.Deltas.AddLabels = bad
		if _, err := svc.WorkBatch(t.Context(), altered, ""); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	altered := q
	altered.Deltas.AddMembers = []string{"id:label-id", "id:mem2"}
	if _, e := svc.WorkBatch(t.Context(), altered, p.Confirmation); !errors.Is(e, userapi.ErrConflict) || len(f.attempts) != 0 {
		t.Fatal(e)
	}
	original := f.version
	f.version = "2026-11-30T13:59:00Z"
	if _, e := svc.WorkBatch(t.Context(), q, p.Confirmation); !errors.Is(e, userapi.ErrConflict) || len(f.attempts) != 0 {
		t.Fatal(e)
	}
	f.version = original
	if _, e := svc.WorkBatch(t.Context(), q, p.Confirmation); e != nil || len(f.receipts) != 2 {
		t.Fatal(e)
	}
	retry, e := svc.WorkBatch(t.Context(), q, "")
	if e != nil || retry.Items[0].Status != "already_saved" || retry.Items[1].Status != "already_saved" {
		t.Fatal(e, retry)
	}
}

func TestBatchDeltaPreservesAssignments(t *testing.T) {
	d := BatchDeltas{AddMembers: []string{"teamA", "teamB"}, RemoveMembers: []string{"remove"}, RemoveLabels: []string{"l1", "l2"}}
	w := userapi.Work{
		ComponentMembers: []userapi.WorkMember{
			{WorkspaceMember: &userapi.NativeWorkspaceMember{ID: "wA"}},
			{WorkspaceMember: &userapi.NativeWorkspaceMember{ID: "wR"}},
			{TeamMember: &userapi.WorkTeamMember{ID: "keep"}},
		},
		ComponentLabels: []userapi.WorkLabel{{Label: &userapi.WorkLabelInfo{ID: "l1"}}, {Label: &userapi.WorkLabelInfo{ID: "l2"}}},
	}
	a, err := d.apply(w, userauth.WorkFields{}, map[string]string{"wA": "teamA", "wR": "remove"})
	if err != nil || !slices.Equal(*a.MemberIDs, []string{"wA", "keep", "teamB"}) || a.LabelIDs == nil || *a.LabelIDs == nil || len(*a.LabelIDs) > 0 {
		t.Fatal(a, err)
	}
	w.ComponentLabels[1].Label = nil
	if _, err := d.apply(w, userauth.WorkFields{}, nil); err == nil {
		t.Fatal("replaced incomplete selection")
	}
}
