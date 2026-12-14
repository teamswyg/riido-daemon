package claude

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/session"
	"github.com/teamswyg/riido-daemon/internal/process"
)

func TestSilentDeploymentWaitSurvivesSemanticIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		child := process.NewFakeRunning()
		defer child.EmitExit(0, nil)
		driver, _ := NewProtocolDriver(agentbridge.StartRequest{Prompt: "verify existing deployment", ResumeSessionID: "session"})
		sess, err := session.Start(t.Context(), session.Config{Adapter: integrationAdapter{}, Process: &process.Fake{NextRunning: child}, ProtocolDriver: driver, Spawn: process.Command{Executable: "fake"}, SemanticIdle: 100 * time.Millisecond, HardTimeout: time.Second})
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
		send(`{"type":"assistant","session_id":"session","message":{"content":[{"type":"tool_use","id":"deploy-wait","name":"Bash","input":{"command":"wait for existing deployment","timeout":400}}]}}`)
		time.Sleep(350 * time.Millisecond)
		synctest.Wait()
		select {
		case r := <-sess.Result():
			t.Fatalf("silent deployment wait terminated before its tool deadline: %+v", r)
		default:
		}
		send(`{"type":"user","session_id":"session","message":{"content":[{"type":"tool_result","tool_use_id":"deploy-wait","content":"Succeeded"}]}}`)
		send(`{"type":"result","subtype":"success","session_id":"session","result":"deployment verified"}`)
		r := <-sess.Result()
		if r.Status != agentbridge.ResultCompleted || r.Output != "deployment verified" {
			t.Fatalf("result=%+v", r)
		}
	})
}

func TestSilentToolWaitRemainsBoundedAndInterruptible(t *testing.T) {
	for _, mode := range []string{"expiry", "hard", "cancel", "exit", "completed"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				child := process.NewFakeRunning()
				defer child.EmitExit(0, nil)
				driver, _ := NewProtocolDriver(agentbridge.StartRequest{ResumeSessionID: "session"})
				hard := time.Second
				if mode == "hard" {
					hard = 250 * time.Millisecond
				}
				sess, err := session.Start(t.Context(), session.Config{Adapter: integrationAdapter{}, Process: &process.Fake{NextRunning: child}, ProtocolDriver: driver, Spawn: process.Command{Executable: "fake"}, SemanticIdle: 100 * time.Millisecond, HardTimeout: hard})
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
				send(`{"type":"assistant","session_id":"session","message":{"content":[{"type":"tool_use","id":"wait","name":"Bash","input":{"command":"wait","timeout":400}}]}}`)
				time.Sleep(220 * time.Millisecond)
				synctest.Wait()
				select {
				case r := <-sess.Result():
					t.Fatalf("wait ended early: %+v", r)
				default:
				}
				want := agentbridge.ResultTimeout
				why := "semantic idle timeout"
				switch mode {
				case "expiry":
					time.Sleep(200 * time.Millisecond)
				case "hard":
					why = "hard timeout"
					time.Sleep(40 * time.Millisecond)
				case "cancel":
					want = agentbridge.ResultCancelled
					why = ""
					sess.Cancel(nil)
				case "exit":
					want = agentbridge.ResultFailed
					why = ""
					child.EmitExit(1, nil)
				case "completed":
					send(`{"type":"user","session_id":"session","message":{"content":[{"type":"tool_result","tool_use_id":"wait","content":"done"}]}}`)
					time.Sleep(110 * time.Millisecond)
				}
				synctest.Wait()
				r := <-sess.Result()
				if r.Status != want || (why != "" && r.Error != why) {
					t.Fatalf("termination=%+v want=%s/%s", r, want, why)
				}
			})
		})
	}
}
