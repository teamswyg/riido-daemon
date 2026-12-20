package standalonecli

import (
	"errors"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

func TestAgentExecutionTargetBeforeWriteConsent(t *testing.T) {
	in := userauth.AgentExecution{TaskID: "task", AgentID: "agent", ThreadID: "old", AssignmentID: "a", RunID: "r"}
	parent := userapi.ThreadSummary{ThreadIdentity: userapi.ThreadIdentity{TaskID: in.TaskID, AgentID: in.AgentID, ThreadID: in.ThreadID, AssignmentID: in.AssignmentID, RunID: in.RunID, RequestedBy: "owner", AssignmentState: "waiting_for_user"}}
	child := userapi.ThreadSummary{ThreadIdentity: userapi.ThreadIdentity{TaskID: in.TaskID, AgentID: in.AgentID, ThreadID: "new", AssignmentID: "next", RunID: "next-run", ParentThreadID: "old", RequestedBy: "owner", AssignmentState: "queued"}}
	check := func(action string, dry, want bool, threads ...userapi.ThreadSummary) {
		t.Helper()
		in.Action = action
		target, err := agentExecutionTarget(threads, "owner", in, dry)
		if want {
			if err != nil || target.ThreadID != in.ThreadID || target.AssignmentID != in.AssignmentID || target.RunID != in.RunID {
				t.Fatal("valid target rejected", err)
			}
			return
		}
		if !errors.Is(err, userapi.ErrThreadNotRetained) || target != (userapi.ThreadIdentity{}) {
			t.Fatalf("unexpected target or error: %v", err)
		}
	}
	check("agent-send", true, true, parent)
	check("agent-send", true, false, parent, child)
	check("agent-send", false, true, child, parent)
	check("agent-stop", false, false, child, parent)
	check("agent-stop", true, false, parent, child)
	other := child
	other.AgentID = "another-agent"
	check("agent-stop", false, true, parent, other)
	for _, state := range []string{"stopping", "stopped", "completed", "failed", "unassigned", "", "unknown"} {
		ended := parent
		ended.AssignmentState = state
		check("agent-stop", false, state == "stopped" || state == "stopping", ended)
		check("agent-stop", true, false, ended)
		check("agent-send", false, false, ended)
	}
	for _, field := range []string{"RequestedBy", "ThreadID", "RunID", "AssignmentID", "AgentID", "TaskID"} {
		wrong := parent
		switch field {
		case "RequestedBy":
			wrong.RequestedBy = "other"
		case "ThreadID":
			wrong.ThreadID = "other"
		case "RunID":
			wrong.RunID = "other"
		case "AssignmentID":
			wrong.AssignmentID = "other"
		case "AgentID":
			wrong.AgentID = "other"
		case "TaskID":
			wrong.TaskID = "other"
		}
		check("agent-send", false, false, wrong)
		wrong.AssignmentState = "stopped"
		check("agent-stop", false, false, wrong)
	}
	in.ThreadID, in.AssignmentID, in.RunID = child.ThreadID, child.AssignmentID, child.RunID
	check("agent-stop", false, true, child, parent)
	check("agent-send", true, true, parent, child)
}
