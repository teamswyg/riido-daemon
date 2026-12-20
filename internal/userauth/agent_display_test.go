package userauth

import "testing"

func TestAgentDisplayRequiresExplicitStart(t *testing.T) {
	in := AgentExecution{WorkspaceID: "w1", TeamID: "t1", TaskID: "task", AgentID: "ag", Message: "hello", Action: "agent-start", Key: "agent-req-1234", AgentName: "리뷰"}
	if in.Valid() {
		t.Fatal("display name without comment delivery")
	}
	in.ViaComment = true
	if !in.Valid() {
		t.Fatal("explicit comment delivery")
	}
	in.AgentName = "bad\nline"
	if in.Valid() {
		t.Fatal("multiple lines allowed")
	}
	in.AgentName = "review"
	in.Action = "agent-send"
	if in.Valid() {
		t.Fatal("send accepted start option")
	}
}
