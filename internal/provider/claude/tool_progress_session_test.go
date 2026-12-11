package claude

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/session"
	"github.com/teamswyg/riido-daemon/internal/process"
)

func TestToolProgressKeepsDeploymentWaitAliveAndRespectsHardTimeout(t *testing.T) {
	for _, hard := range []bool{false, true} {
		t.Run(fmt.Sprint(hard), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				child := process.NewFakeRunning()
				defer child.EmitExit(0, nil)
				driver, _ := NewProtocolDriver(agentbridge.StartRequest{Prompt: "wait for existing deployment", ResumeSessionID: "session"})
				cfg := session.Config{Adapter: integrationAdapter{}, Process: &process.Fake{NextRunning: child}, ProtocolDriver: driver, Spawn: process.Command{Executable: "fake"}, SemanticIdle: 100 * time.Millisecond, HardTimeout: time.Second}
				if hard {
					cfg.HardTimeout = 250 * time.Millisecond
				}
				sess, err := session.Start(t.Context(), cfg)
				if err != nil {
					t.Fatal(err)
				}
				go func() {
					for range sess.Events() {
					}
				}()
				<-child.StdinRecv()
				send := func(s string) { child.EmitStdout([]byte(s + "\n")); synctest.Wait() }
				send(`{"type":"system","subtype":"init","session_id":"session"}`)
				send(`{"type":"assistant","session_id":"session","message":{"content":[{"type":"tool_use","id":"build","name":"Bash","input":{}}]}}`)
				for i := 1; i <= 6; i++ {
					time.Sleep(40 * time.Millisecond)
					send(fmt.Sprintf(`{"type":"tool_progress","tool_use_id":"build","tool_name":"Bash","session_id":"session","elapsed_time_seconds":%d}`, i*30))
					select {
					case r := <-sess.Result():
						t.Fatalf("deployment wait ended despite progress: %+v", r)
					default:
					}
				}
				if hard {
					time.Sleep(20 * time.Millisecond)
				} else {
					send(`{"type":"result","subtype":"success","session_id":"session","result":"existing deployment verified"}`)
				}
				synctest.Wait()
				r := <-sess.Result()
				if hard {
					if r.Status != agentbridge.ResultTimeout || r.Error != "hard timeout" {
						t.Fatalf("hard limit lost: %+v", r)
					}
				} else if r.Status != agentbridge.ResultCompleted {
					t.Fatalf("result=%+v", r)
				}
			})
		})
	}
}

func TestResumeFrameRequiresExternalStatusBeforeRepeatingSideEffects(t *testing.T) {
	for _, resume := range []string{"", "existing"} {
		d, _ := NewProtocolDriver(agentbridge.StartRequest{Prompt: "continue deployment", ResumeSessionID: resume})
		io := &controlIO{}
		if err := d.OnStart(t.Context(), io); err != nil {
			t.Fatal(err)
		}
		frame := string(io.writes[0])
		if strings.Contains(frame, "authoritative live status") != (resume != "") {
			t.Fatalf("resume guard presence incorrect: %q", frame)
		}
		if !strings.Contains(frame, "continue deployment") {
			t.Fatal("original request lost")
		}
	}
}
