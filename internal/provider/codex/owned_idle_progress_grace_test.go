package codex

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestOwnedIdleGraceRearmsAfterCorrelatedProgress(t *testing.T) {
	for _, method := range []string{"item/agentMessage/delta", "item/commandExecution/outputDelta"} {
		t.Run(method, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sess, child := startOwnedSessionWithIdle(t, waitIdle)
				id := receiveIdleRead(t, child)
				child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
				synctest.Wait()
				emitOwnedWaitNotification(child)(method, map[string]any{
					"threadId": "parent", "turnId": "parent-turn", "itemId": "new-work", "delta": "verified work advanced",
				})
				id = receiveIdleRead(t, child)
				child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
				synctest.Wait()
				time.Sleep(waitIdle / 2)
				select {
				case result := <-sess.Result():
					t.Fatalf("new progress inherited the prior silent interval's spent grace: %+v", result)
				default:
				}
				emitIdleCompletion(t, child)
				if result := <-sess.Result(); result.Status != agentbridge.ResultCompleted {
					t.Fatalf("result = %+v", result)
				}
			})
		})
	}
}

func TestOwnedIdleGraceDoesNotRearmWithoutCorrelatedProgress(t *testing.T) {
	for _, tc := range []struct {
		name, method, thread, turn, item, delta string
	}{
		{"foreign thread", "item/commandExecution/outputDelta", "child", "parent-turn", "command", "output"},
		{"stale turn", "item/commandExecution/outputDelta", "parent", "old-turn", "command", "output"},
		{"missing identity", "item/commandExecution/outputDelta", "", "", "command", "output"},
		{"missing item", "item/commandExecution/outputDelta", "parent", "parent-turn", "", "output"},
		{"missing assistant item", "item/agentMessage/delta", "parent", "parent-turn", "", "output"},
		{"empty output", "item/commandExecution/outputDelta", "parent", "parent-turn", "command", ""},
		{"empty assistant delta", "item/agentMessage/delta", "parent", "parent-turn", "message", ""},
		{"structural notification", "hook/completed", "parent", "parent-turn", "hook", "output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sess, child := startOwnedSessionWithIdle(t, waitIdle)
				id := receiveIdleRead(t, child)
				child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
				synctest.Wait()
				emitOwnedWaitNotification(child)(tc.method, map[string]any{
					"threadId": tc.thread, "turnId": tc.turn, "itemId": tc.item, "delta": tc.delta,
				})
				id = receiveIdleRead(t, child)
				child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
				if result := <-sess.Result(); result.Status != agentbridge.ResultTimeout || result.Error != "semantic idle timeout" {
					t.Fatalf("unverified progress extended grace: %+v", result)
				}
			})
		})
	}
}
