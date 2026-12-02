package userauth

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestJobStatusValidatesResultIdentityAndState(t *testing.T) {
	id := "job_" + strings.Repeat("a", 64)
	now := time.Now()
	job := JobStatus{ID: id, WorkspaceID: "ws", WorkID: "task", ThreadID: "thread", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	for _, tc := range []struct {
		state, message, reason string
		valid                  bool
	}{{"applied", "msg", "", true}, {"failed", "", "expired", true}, {"canceled", "", "", true}, {"applying", "", "", true}, {"queued", "", "", true}, {"failed", "", "", false}, {"applied", "", "", false}, {"applying", "msg", "", false}, {"unknown", "", "", false}} {
		job.State, job.ResultMessageID, job.Reason = tc.state, tc.message, tc.reason
		raw, _ := json.Marshal(job)
		if _, err := DecodeJobStatus(raw, id); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
		if _, err := DecodeJobStatus(raw, "job_"+strings.Repeat("b", 64)); err == nil {
			t.Error("other job accepted")
		}
	}
	job.ResultMessageID, job.UnappliedSummary = "", "original recovery text"
	for _, tc := range []struct {
		state, reason string
		valid         bool
	}{{"failed", "session_forked", true}, {"failed", "expired", false}, {"queued", "", false}} {
		job.State, job.Reason = tc.state, tc.reason
		raw, _ := json.Marshal(job)
		got, err := DecodeJobStatus(raw, id)
		if (err == nil) != tc.valid || (tc.valid && got.UnappliedSummary != job.UnappliedSummary) {
			t.Errorf("recovery for %s/%s: %v", tc.state, tc.reason, err)
		}
	}
}
