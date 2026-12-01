package codex

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestOwnedRearmedGraceKeepsHardDeadlineAndCancellation(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			sess, child := startOwnedSessionWithIdle(t, 2*time.Second)
			id := receiveIdleRead(t, child)
			child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
			synctest.Wait()
			emitOwnedWaitNotification(child)("item/agentMessage/delta", map[string]any{
				"threadId": "parent", "turnId": "parent-turn", "itemId": "progress", "delta": "new progress",
			})
			id = receiveIdleRead(t, child)
			child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
			synctest.Wait()
			want := agentbridge.ResultTimeout
			if cancel {
				sess.Cancel(nil)
				want = agentbridge.ResultCancelled
			}
			result := <-sess.Result()
			if result.Status != want {
				t.Fatalf("result = %+v", result)
			}
			if !cancel && ((result.Error != "hard timeout" && result.Error != "run hard timeout exceeded (5s)") || result.FinishedAt.Sub(result.StartedAt) != 5*time.Second) {
				t.Fatalf("rearmed grace changed the hard deadline: %+v", result)
			}
		})
	}
}

func TestOwnedDuplicateCompletedTextDoesNotRearmGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sess, child := startOwnedSessionWithIdle(t, waitIdle)
		emit := emitOwnedWaitNotification(child)
		emit("item/agentMessage/delta", map[string]any{
			"threadId": "parent", "turnId": "parent-turn", "itemId": "message", "delta": "already streamed",
		})
		id := receiveIdleRead(t, child)
		child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
		synctest.Wait()
		emit("item/completed", map[string]any{
			"threadId": "parent", "turnId": "parent-turn",
			"item": map[string]any{"id": "message", "type": "agentMessage", "text": "already streamed"},
		})
		id = receiveIdleRead(t, child)
		child.EmitStdout(idleReadReply(t, id, "parent", "parent-turn", "inProgress"))
		if result := <-sess.Result(); result.Status != agentbridge.ResultTimeout || result.Error != "semantic idle timeout" {
			t.Fatalf("duplicate completed text rearmed grace: %+v", result)
		}
	})
}
