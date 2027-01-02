package main

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

// Exercise the daemon adapter through the runtime and supervisor: liveness
// heartbeats must not stand in for semantic progress from the owned turn.
func TestDaemonSilentCodexTurnReportsTimeoutWhileHeartbeatsContinue(t *testing.T) {
	for _, confirmRunning := range []bool{false, true} {
		name := "recovery read stays silent"
		if confirmRunning {
			name = "running replies grant only bounded grace"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rt, source, reporter, child, idle := startSilentCodexDaemon(t)
				completeSilentCodexHandshake(t, child)
				synctest.Wait()

				before := source.activeHeartbeats.Load()
				time.Sleep(idle / 2)
				synctest.Wait()
				if source.activeHeartbeats.Load() <= before {
					t.Fatal("runtime heartbeats stopped during the silent turn")
				}
				assertSilentCodexStillRunning(t, reporter)

				reads := 1
				if confirmRunning {
					reads = 2
				}
				for range reads {
					request := receiveSilentCodexRequest(t, child, "thread/read", idle+time.Second)
					if request.Params.ThreadID != "quiet-thread" || !request.Params.IncludeTurns {
						t.Fatalf("idle read lost the owned thread: %+v", request)
					}
					// Leave the read pending long enough to observe liveness during
					// recovery, without reaching its two-second response deadline.
					before = source.activeHeartbeats.Load()
					time.Sleep(time.Second)
					synctest.Wait()
					if source.activeHeartbeats.Load() <= before {
						t.Fatal("runtime heartbeats stopped during idle recovery")
					}
					assertSilentCodexStillRunning(t, reporter)
					if confirmRunning {
						emitSilentCodexReply(t, child, request.ID, map[string]any{
							"thread": map[string]any{
								"id": "quiet-thread",
								"turns": []any{map[string]any{
									"id": "quiet-turn", "status": "inProgress",
								}},
							},
						})
					}
				}

				select {
				case completed := <-reporter.completed:
					res := completed.result
					if completed.taskID != "quiet-run" || res.Status != agentbridge.ResultTimeout || res.Error != "semantic idle timeout" || res.SessionID != "quiet-thread" || res.Output != "" {
						t.Fatalf("unexpected terminal report: %+v", completed)
					}
					elapsed := res.FinishedAt.Sub(res.StartedAt)
					// Each answered read takes one second in this fixture; the
					// unanswered read has its existing two-second response limit.
					minimum := idle + 2*time.Second
					if confirmRunning {
						minimum = 2*idle + 2*time.Second
					}
					if elapsed < minimum || elapsed > time.Duration(reads)*idle+3*time.Second {
						t.Fatalf("idle recovery escaped its bound: %s", elapsed)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("silent turn did not deliver its bounded terminal outcome")
				}
				synctest.Wait()
				select {
				case <-child.KillRecv():
				default:
					t.Fatal("timed-out provider process was not stopped")
				}
				status, err := rt.Status(t.Context())
				if err != nil || status.RunningSessions != 0 {
					t.Fatalf("timed-out turn retained its runtime slot: %+v, %v", status, err)
				}
				before = source.idleHeartbeats.Load()
				time.Sleep(time.Second)
				synctest.Wait()
				if source.idleHeartbeats.Load() <= before {
					t.Fatal("heartbeats did not clear the completed execution")
				}
				select {
				case duplicate := <-reporter.completed:
					t.Fatalf("terminal outcome was reported twice: %+v", duplicate)
				default:
				}
			})
		})
	}
}

func assertSilentCodexStillRunning(t *testing.T, reporter *silentCodexReporter) {
	t.Helper()
	select {
	case completed := <-reporter.completed:
		t.Fatalf("turn ended before its idle recovery bound: %+v", completed)
	default:
	}
}
