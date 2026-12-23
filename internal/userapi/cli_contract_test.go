package userapi

import (
	"encoding/json"
	"testing"
)

func TestParentSelectedNullOnly(t *testing.T) {
	var p WorkParent
	if err := json.Unmarshal([]byte(`{"id":"m","deletedAt":null,"project":{"id":"p","isPublished":null,"deletedAt":"date"}}`), &p); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(p)
	var out map[string]any
	if err != nil || json.Unmarshal(raw, &out) != nil {
		t.Fatal(err)
	}
	nested := out["project"].(map[string]any)
	_, published := nested["isPublished"]
	_, deleted := out["deletedAt"]
	_, extra := out["isPublished"]
	if !published || nested["isPublished"] != nil || nested["deletedAt"] != "date" || !deleted || extra {
		t.Fatal(out)
	}
}

func TestLinkedMeetingAndRetainedThread(t *testing.T) {
	const linked = `{"projects":[{"id":"p","componentType":"project","keyNumber":"T-1","title":"a"}],"milestones":[{"id":"m","componentType":"milestone","keyNumber":"T-2","title":"b"}]}`
	var m ReadMeeting
	if json.Unmarshal([]byte(`{"linkedComponents":`+linked+`}`), &m) != nil || string(m.LinkedComponents) != linked {
		t.Fatal(string(m.LinkedComponents))
	}
	client := &threadFixtureClient{body: threadHistoryFixture, status: 200}
	r := ThreadReader{Client: client}
	v, e := r.Show(t.Context(), "workspace-one", "task-one", "thread-one")
	if e != nil {
		t.Fatal(e)
	}
	v.SetPage("from", "next")
	raw, err := json.Marshal(v)
	var out map[string]any
	if err != nil || json.Unmarshal(raw, &out) != nil || out["nextCursor"] != "next" || out["projection_complete"] != false || out["agent_snapshot"] == nil {
		t.Fatal(string(raw))
	}
	thread := out["thread"].(map[string]any)
	if thread["conversation_id"] != "conversation-one" || len(thread["messages"].([]any)) != 3 {
		t.Fatal(thread)
	}
	if _, err = r.Show(t.Context(), "workspace-one", "other", "thread-one"); err == nil {
		t.Fatal("cross-task response accepted")
	}
}
