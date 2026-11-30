package codex

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestSharedWriterWaitsAndReconnectsWithoutUserRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, io := sharedPendingFixture(t)
		clientID := d.shared.clientID
		companion, companionIO := ownedTurnDriver(t)
		companionWrites := len(companionIO.writes)
		companionProgress := func(id string) {
			t.Helper()
			raw := makeNotification("item/completed", map[string]any{
				"threadId": "parent", "turnId": "parent-turn",
				"item": map[string]any{"id": id, "type": "agentMessage", "phase": "commentary", "text": "Companion is still running."},
			})
			events, commands, err := companion.OnRaw(t.Context(), raw, companionIO)
			if err != nil || len(commands) != 0 || len(events) != 1 || events[0].Kind != agentbridge.EventProgress {
				t.Fatalf("companion stopped making progress: %+v %v", events, err)
			}
			events, commands, err = d.OnRaw(t.Context(), raw, io)
			if err != nil || len(events) != 0 || len(commands) != 0 {
				t.Fatalf("another conversation affected reconnect: %+v %v", events, err)
			}
		}
		d.startSharedOwner = func(context.Context, agentbridge.StartRequest, string, string) error { return errSharedOwnerConnect }
		_, _, _ = d.OnRaw(t.Context(), makeResponse(5, map[string]any{"data": []any{map[string]any{"id": "mine", "clientUserMessageId": clientID}}}), io)
		if !d.ConsumeIdleGrace() {
			t.Fatal("connect-failure cleanup lost coordination grace")
		}
		deletion := assertSharedMethod(t, io, "thread/queue/delete")
		if deletion["params"].(map[string]any)["threadId"] != "native" || deletion["params"].(map[string]any)["queuedSubmissionId"] != "mine" {
			t.Fatal("reconnect cleaned up another request")
		}
		_, _, _ = d.OnRaw(t.Context(), makeResponse(int64(deletion["id"].(float64)), map[string]any{"deleted": true}), io)
		resume := assertSharedMethod(t, io, "thread/resume")
		if resume["params"].(map[string]any)["threadId"] != "native" {
			t.Fatal("reconnect selected another conversation")
		}
		events, _, err := d.OnRaw(t.Context(), agentbridge.RawEvent{Type: "error", Payload: map[string]any{
			"id": int64(resume["id"].(float64)), "error": map[string]any{"message": "thread native already has an active writer"},
		}}, io)
		for _, event := range events {
			if event.Kind == agentbridge.EventResult {
				t.Fatalf("a live owner must keep the request waiting: %+v", event.Result)
			}
		}
		if err != nil || d.shared == nil || d.shared.clientID != clientID || !d.ConsumeIdleGrace() {
			t.Fatal("waiting lost request identity or its coordination grace", err)
		}
		companionProgress("during-reconnect")
		_, _, _ = d.OnPoll(t.Context(), io)
		if len(io.writes) != 0 {
			t.Fatal("reconnect ignored backoff")
		}
		time.Sleep(10 * time.Second)
		_, _, _ = d.OnPoll(t.Context(), io)
		history := assertSharedMethod(t, io, "thread/turns/list")
		_, _, _ = d.OnRaw(t.Context(), makeResponse(int64(history["id"].(float64)), map[string]any{"data": []any{}}), io)
		queue := assertSharedMethod(t, io, "thread/queue/list")
		_, _, _ = d.OnRaw(t.Context(), makeResponse(int64(queue["id"].(float64)), map[string]any{"data": []any{}}), io)
		add := assertSharedMethod(t, io, "thread/queue/add")
		if add["params"].(map[string]any)["threadId"] != "native" || add["params"].(map[string]any)["clientUserMessageId"] != clientID {
			t.Fatal("recovery changed request identity")
		}
		starts := 0
		d.startSharedOwner = func(context.Context, agentbridge.StartRequest, string, string) error { starts++; return nil }
		_, _, _ = d.OnRaw(t.Context(), makeResponse(int64(add["id"].(float64)), map[string]any{"queuedSubmission": map[string]any{"id": "replacement", "clientUserMessageId": clientID}}), io)
		if starts != 1 || !d.shared.startRequested || d.ConsumeIdleGrace() {
			t.Fatal("owner recovery did not leave coordination wait")
		}
		events, _, err = d.finishSharedHistory(t.Context(), []any{sharedTurn(clientID, "reconnected", "completed", true)}, io)
		results := 0
		for _, event := range events {
			if event.Kind == agentbridge.EventResult {
				results++
				if event.Result.Status != agentbridge.ResultCompleted || d.threadID != "native" || d.shared.clientID != clientID || event.Result.Output != "reconnected" {
					t.Fatalf("recovery lost the original conversation: %+v", event.Result)
				}
			}
		}
		if err != nil || results != 1 || len(io.writes) != 0 {
			t.Fatal("result lost or request duplicated")
		}
		companionProgress("after-reconnect")
		var companionResult agentbridge.Result
		results = 0
		for _, raw := range []agentbridge.RawEvent{
			makeNotification("item/completed", map[string]any{"threadId": "parent", "turnId": "parent-turn", "item": map[string]any{"id": "companion-answer", "type": "agentMessage", "phase": "final_answer", "text": "Companion finished."}}),
			makeNotification("turn/completed", map[string]any{"threadId": "parent", "turn": map[string]any{"id": "parent-turn", "status": "completed"}}),
		} {
			events, commands, err := companion.OnRaw(t.Context(), raw, companionIO)
			if err != nil || len(commands) != 0 {
				t.Fatalf("companion completion: %+v %v", events, err)
			}
			for _, event := range events {
				if event.Kind == agentbridge.EventResult {
					results++
					companionResult = event.Result
				}
			}
		}
		if results != 1 || companionResult.Status != agentbridge.ResultCompleted || companion.threadID != "parent" || companion.owned.id != "parent-turn" || companionResult.Output != "Companion finished." {
			t.Fatalf("companion was interrupted or its result mixed: %+v", companionResult)
		}
		events, commands, err := d.OnPoll(t.Context(), io)
		if err != nil || len(events) != 0 || len(commands) != 0 || len(io.writes) != 0 || len(companionIO.writes) != companionWrites || io.closed || companionIO.closed {
			t.Fatal("reconnect duplicated execution or interfered with the companion")
		}
	})
}

func TestSharedWriterObservedExecutionEndsReconnectGrace(t *testing.T) {
	d, io := sharedPendingFixture(t)
	d.waitSharedReconnect()
	_, _, _ = d.finishSharedHistory(t.Context(), []any{sharedTurn(d.shared.clientID, "working", "inProgress", false)}, io)
	if d.ConsumeIdleGrace() {
		t.Fatal("an observed turn retained connection-wait grace")
	}
}

func TestSharedWriterReconnectCancellation(t *testing.T) {
	for _, stage := range []string{"cleanup", "resume", "backoff", "queue_read"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, io := sharedPendingFixture(t)
				d.startSharedOwner = func(context.Context, agentbridge.StartRequest, string, string) error { return errSharedOwnerConnect }
				_, _, _ = d.OnRaw(t.Context(), makeResponse(5, map[string]any{"data": []any{map[string]any{"id": "mine", "clientUserMessageId": d.shared.clientID}}}), io)
				pending := assertSharedMethod(t, io, "thread/queue/delete")
				response := map[string]any{"deleted": true}
				if stage != "cleanup" {
					_, _, _ = d.OnRaw(t.Context(), makeResponse(int64(pending["id"].(float64)), response), io)
					pending = assertSharedMethod(t, io, "thread/resume")
					response = map[string]any{"thread": map[string]any{"id": "native"}}
					if stage != "resume" {
						_, _, _ = d.OnRaw(t.Context(), agentbridge.RawEvent{Type: "error", Payload: map[string]any{
							"id": int64(pending["id"].(float64)), "error": map[string]any{"message": "thread native already has an active writer"},
						}}, io)
						pending = nil
						if stage == "queue_read" {
							time.Sleep(10 * time.Second)
							_, _, _ = d.OnPoll(t.Context(), io)
							pending = assertSharedMethod(t, io, "thread/turns/list")
							_, _, _ = d.OnRaw(t.Context(), makeResponse(int64(pending["id"].(float64)), map[string]any{"data": []any{}}), io)
							pending = assertSharedMethod(t, io, "thread/queue/list")
							response = map[string]any{"data": []any{}}
						}
					}
				}
				wait, err := d.OnTerminate(t.Context(), io)
				if err != nil || wait != (stage == "cleanup") {
					t.Fatalf("cleanup wait=%v err=%v", wait, err)
				}
				if pending != nil {
					_, _, err = d.OnRaw(t.Context(), makeResponse(int64(pending["id"].(float64)), response), io)
					if err != nil {
						t.Fatal(err)
					}
				}
				time.Sleep(20 * time.Second)
				_, _, _ = d.OnPoll(t.Context(), io)
				if len(io.writes) != 0 || d.ConsumeIdleGrace() {
					t.Fatal("cancelled request was restarted or retained idle grace")
				}
			})
		})
	}
}

func TestSharedWriterReconnectBackoffIsCappedAndAnnouncedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, _ := sharedPendingFixture(t)
		for i, delay := range []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 10 * time.Second, 10 * time.Second} {
			events := d.waitSharedReconnect()
			if (i == 0 && len(events) != 1) || (i > 0 && len(events) != 0) {
				t.Fatal("wait notice missing or repeated")
			}
			if got := time.Until(d.shared.retryAt); got != delay {
				t.Fatalf("attempt %d delay=%s", i, got)
			}
			time.Sleep(delay)
		}
	})
}

func TestSharedWriterCancelledReconnectRejectsDelayedResume(t *testing.T) {
	for _, stop := range []string{"context", "terminate"} {
		t.Run(stop, func(t *testing.T) {
			d, io := sharedPendingFixture(t)
			d.startSharedOwner = func(context.Context, agentbridge.StartRequest, string, string) error { return errSharedOwnerConnect }
			_, _, _ = d.OnRaw(t.Context(), makeResponse(5, map[string]any{"data": []any{map[string]any{"id": "mine", "clientUserMessageId": d.shared.clientID}}}), io)
			deletion := assertSharedMethod(t, io, "thread/queue/delete")
			_, _, _ = d.OnRaw(t.Context(), makeResponse(int64(deletion["id"].(float64)), map[string]any{"deleted": true}), io)
			resume := assertSharedMethod(t, io, "thread/resume")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if stop == "context" {
				cancel()
			} else if wait, err := d.OnTerminate(ctx, io); err != nil || wait {
				t.Fatalf("unexpected cancellation cleanup: wait=%v err=%v", wait, err)
			}
			reply := makeResponse(int64(resume["id"].(float64)), map[string]any{"thread": map[string]any{"id": "native"}})
			events, commands, err := d.OnRaw(ctx, reply, io)
			if err != nil || len(commands) != 0 || len(events) != 1 || events[0].Kind != agentbridge.EventResult || events[0].Result.Status != agentbridge.ResultCancelled {
				t.Fatalf("delayed resume lost cancellation: %+v %v", events, err)
			}
			if d.shared == nil || !d.shared.done || d.owned.clientID != "" || d.ConsumeIdleGrace() {
				t.Fatal("cancelled resume stayed active, transferred ownership or retained connection-wait grace")
			}
			// Session cleanup can use a fresh context after cancellation.
			// Neither polling nor a repeated acknowledgement may restart work.
			events, commands, err = d.OnPoll(t.Context(), io)
			if err != nil || len(events) != 0 || len(commands) != 0 || len(io.writes) != 0 {
				t.Fatalf("cancelled request resumed polling: %+v %v", events, err)
			}
			events, commands, err = d.OnRaw(t.Context(), reply, io)
			if err != nil || len(events) != 0 || len(commands) != 0 || len(io.writes) != 0 {
				t.Fatalf("repeated resume restarted cancelled work: %+v %v", events, err)
			}
		})
	}
}

func TestSharedWriterRepeatedOutagesAfterExternalChat(t *testing.T) {
	for _, releaseOwner := range []bool{false, true} {
		t.Run(map[bool]string{false: "control_restored", true: "writer_released"}[releaseOwner], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, io := sharedFixture(t)
				clientID := d.shared.clientID
				external := sharedTurn("desktop-client", "An unrelated chat answer", "completed", true)
				external["id"] = "desktop-turn"
				respond := func(frame map[string]any, result map[string]any) []agentbridge.Event {
					t.Helper()
					events, _, err := d.OnRaw(t.Context(), makeResponse(int64(frame["id"].(float64)), result), io)
					if err != nil {
						t.Fatal(err)
					}
					return events
				}
				_, _, err := d.OnRaw(t.Context(), makeResponse(4, map[string]any{"data": []any{external}}), io)
				if err != nil {
					t.Fatal(err)
				}
				queue := assertSharedMethod(t, io, "thread/queue/list")
				starts := 0
				d.startSharedOwner = func(_ context.Context, _ agentbridge.StartRequest, thread, submission string) error {
					starts++
					if thread != "native" || submission != "pending" {
						t.Fatalf("wrong owner target: %s %s", thread, submission)
					}
					return errSharedOwnerConnect
				}
				for attempt, delay := range []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 10 * time.Second} {
					respond(queue, map[string]any{"data": []any{}})
					add := assertSharedMethod(t, io, "thread/queue/add")
					if p := add["params"].(map[string]any); p["threadId"] != "native" || p["clientUserMessageId"] != clientID {
						t.Fatal("retry changed native session or request identity", p)
					}
					respond(add, map[string]any{"queuedSubmission": map[string]any{"id": "pending", "clientUserMessageId": clientID}})
					deletion := assertSharedMethod(t, io, "thread/queue/delete")
					if deletion["params"].(map[string]any)["queuedSubmissionId"] != "pending" {
						t.Fatal("cleanup targeted a different request")
					}
					respond(deletion, map[string]any{"deleted": true})
					resume := assertSharedMethod(t, io, "thread/resume")
					if resume["params"].(map[string]any)["threadId"] != "native" {
						t.Fatal("resume changed native session")
					}
					if releaseOwner && attempt == 4 {
						respond(resume, map[string]any{"thread": map[string]any{"id": "native"}})
						turn := assertSharedMethod(t, io, "turn/start")
						if p := turn["params"].(map[string]any); p["threadId"] != "native" || p["clientUserMessageId"] != clientID {
							t.Fatal("released writer lost request identity", p)
						}
						respond(turn, map[string]any{"turn": map[string]any{"id": "followup"}})
						events, _, err := d.OnRaw(t.Context(), makeNotification("turn/completed", map[string]any{
							"threadId": "native", "turn": map[string]any{"id": "followup", "status": "completed", "items": []any{
								map[string]any{"id": "answer", "type": "agentMessage", "phase": "final_answer", "text": "Follow-up answer"},
							}},
						}), io)
						if err != nil || len(events) == 0 || events[len(events)-1].Result.Status != agentbridge.ResultCompleted || events[len(events)-1].Result.Output != "Follow-up answer" || starts != 5 || len(io.writes) != 0 {
							t.Fatalf("released writer did not complete exactly once: %+v %v", events, err)
						}
						if _, _, err := d.OnPoll(t.Context(), io); err != nil || len(io.writes) != 0 || d.ConsumeIdleGrace() {
							t.Fatal("completed request resumed polling or kept connection-wait grace", err)
						}
						return
					}
					events, _, err := d.OnRaw(t.Context(), agentbridge.RawEvent{Type: "error", Payload: map[string]any{
						"id": int64(resume["id"].(float64)), "error": map[string]any{"message": "thread native already has an active writer"},
					}}, io)
					if err != nil || (attempt == 0 && len(events) != 1) || (attempt > 0 && len(events) != 0) || !d.ConsumeIdleGrace() {
						t.Fatalf("connection wait failed or repeated its notice: %+v %v", events, err)
					}
					time.Sleep(delay - time.Nanosecond)
					if _, _, err := d.OnPoll(t.Context(), io); err != nil || len(io.writes) != 0 {
						t.Fatal("retry ignored connection backoff", err)
					}
					time.Sleep(time.Nanosecond)
					if _, _, err := d.OnPoll(t.Context(), io); err != nil {
						t.Fatal(err)
					}
					respond(assertSharedMethod(t, io, "thread/turns/list"), map[string]any{"data": []any{external}})
					queue = assertSharedMethod(t, io, "thread/queue/list")
				}
				d.startSharedOwner = func(context.Context, agentbridge.StartRequest, string, string) error { starts++; return nil }
				respond(queue, map[string]any{"data": []any{}})
				add := assertSharedMethod(t, io, "thread/queue/add")
				if p := add["params"].(map[string]any); p["threadId"] != "native" || p["clientUserMessageId"] != clientID {
					t.Fatal("restored control lost request identity", p)
				}
				respond(add, map[string]any{"queuedSubmission": map[string]any{"id": "recovered", "clientUserMessageId": clientID}})
				if d.ConsumeIdleGrace() {
					t.Fatal("execution retained connection-wait grace")
				}
				if _, _, err := d.OnPoll(t.Context(), io); err != nil {
					t.Fatal(err)
				}
				events := respond(assertSharedMethod(t, io, "thread/turns/list"), map[string]any{"data": []any{external, sharedTurn(clientID, "Follow-up answer", "completed", true)}})
				if len(events) == 0 || events[len(events)-1].Result.Status != agentbridge.ResultCompleted || events[len(events)-1].Result.Output != "Follow-up answer" || starts != 6 || len(io.writes) != 0 {
					t.Fatalf("restored control lost or duplicated the follow-up: %+v", events)
				}
				if _, _, err := d.OnPoll(t.Context(), io); err != nil || len(io.writes) != 0 || d.ConsumeIdleGrace() {
					t.Fatal("completed request resumed polling or kept connection-wait grace", err)
				}
			})
		})
	}
}
