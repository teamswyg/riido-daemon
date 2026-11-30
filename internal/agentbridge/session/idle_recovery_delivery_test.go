package session

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/process"
)

type deliveryIdleDriver struct {
	fakeDriver
	grace bool
	reads int
}

func (d *deliveryIdleDriver) ConsumeIdleGrace() bool {
	grace := d.grace
	d.grace = false
	return grace
}

func (d *deliveryIdleDriver) BeginIdleRecovery(context.Context, agentbridge.ProtocolIO) (bool, error) {
	d.reads++
	return true, nil
}

func (*deliveryIdleDriver) OnIdleRecoveryRaw(agentbridge.RawEvent) (agentbridge.Result, bool) {
	return agentbridge.Result{}, false
}

func (*deliveryIdleDriver) EndIdleRecovery() {}

func newIdleDeliveryRunner(t *testing.T, ctx context.Context, grace bool) (*sessionRunner, *deliveryIdleDriver) {
	t.Helper()
	child := process.NewFakeRunning()
	t.Cleanup(func() { _ = child.Kill(context.Background()) })
	driver := &deliveryIdleDriver{grace: grace}
	cfg := Config{
		Now:                time.Now,
		Adapter:            &trackingAdapter{},
		SemanticIdle:       time.Second,
		HardTimeout:        2 * time.Second,
		ProtocolDriver:     driver,
		ProcessKillTimeout: time.Second,
	}
	sess := &Session{events: make(chan agentbridge.Event, 1), cancel: make(chan cancelRequest)}
	r := newSessionRunner(ctx, cfg, sess, child)
	r.state.SessionID = "orchard-session"
	r.sess.events <- agentbridge.Event{Kind: agentbridge.EventLog, Text: "queued"}
	t.Cleanup(r.stopTimers)
	return r, driver
}

func TestIdleRecoveryRetainsPendingObserverEvent(t *testing.T) {
	for _, grace := range []bool{false, true} {
		name := "recovery"
		if grace {
			name = "grace"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, driver := newIdleDeliveryRunner(t, t.Context(), grace)
				done := make(chan struct{})
				go func() {
					r.emit(agentbridge.Event{Kind: agentbridge.EventProgress, Text: "inventory inspected"})
					close(done)
				}()
				synctest.Wait()
				time.Sleep(time.Second)
				synctest.Wait()
				wantReads := 1
				if grace {
					wantReads = 0
				}
				if driver.reads != wantReads {
					t.Fatalf("idle reads = %d, want %d", driver.reads, wantReads)
				}
				select {
				case <-done:
					t.Fatal("idle handling discarded the undelivered event")
				default:
				}
				if ev := <-r.sess.events; ev.Text != "queued" {
					t.Fatalf("queued event changed: %+v", ev)
				}
				select {
				case ev := <-r.sess.events:
					if ev.Kind != agentbridge.EventProgress || ev.Text != "inventory inspected" {
						t.Fatalf("pending event changed: %+v", ev)
					}
				case <-time.After(time.Second / 2):
					t.Fatal("pending event was not retried")
				}
				<-done
				select {
				case ev := <-r.sess.events:
					t.Fatalf("pending event delivered more than once: %+v", ev)
				default:
				}
				if r.state.Terminal {
					t.Fatalf("delivery terminated the session: %+v", r.state.Result)
				}
			})
		})
	}
}

func TestIdleRecoveryDeliveryStillTerminates(t *testing.T) {
	for _, mode := range []string{"recovery", "hard", "cancel", "session cancel"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				r, driver := newIdleDeliveryRunner(t, ctx, false)
				if mode == "recovery" {
					r.hardTimer.Stop()
					r.hardC = nil
				}
				done := make(chan struct{})
				go func() {
					r.emit(agentbridge.Event{Kind: agentbridge.EventProgress, Text: "inventory inspected"})
					close(done)
				}()
				synctest.Wait()
				time.Sleep(time.Second)
				synctest.Wait()
				if driver.reads != 1 || r.state.Terminal {
					t.Fatalf("expected bounded recovery before termination: reads=%d result=%+v", driver.reads, r.state.Result)
				}
				wantStatus, wantError := agentbridge.ResultTimeout, "semantic idle timeout"
				switch mode {
				case "cancel":
					wantStatus, wantError = agentbridge.ResultCancelled, "context canceled"
					cancel()
				case "session cancel":
					wantStatus, wantError = agentbridge.ResultCancelled, "context canceled"
					r.sess.cancel <- cancelRequest{ctx: t.Context(), cause: context.Canceled}
				case "hard":
					wantError = "hard timeout"
					time.Sleep(time.Second)
				default:
					time.Sleep(idleRecoveryTimeout)
				}
				<-done
				if !r.state.Terminal || r.state.Result.Status != wantStatus || r.state.Result.Error != wantError {
					t.Fatalf("delivery termination = %+v, want %s: %s", r.state.Result, wantStatus, wantError)
				}
			})
		})
	}
}
