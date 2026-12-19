package session

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/process"
)

type idleDeliveryDriver struct {
	fakeDriver
	grace      bool
	graceCalls int
	reads      int
	ended      int
}

func (d *idleDeliveryDriver) ConsumeIdleGrace() bool {
	d.graceCalls++
	granted := d.grace
	d.grace = false
	return granted
}

func (d *idleDeliveryDriver) BeginIdleRecovery(context.Context, ProtocolIO) (bool, error) {
	d.reads++
	return true, nil
}

func (d *idleDeliveryDriver) OnIdleRecoveryRaw(agentbridge.RawEvent) (agentbridge.Result, bool) {
	return agentbridge.Result{}, false
}

func (d *idleDeliveryDriver) EndIdleRecovery() { d.ended++ }

func startIdleDelivery(t *testing.T, driver *idleDeliveryDriver, hardTimeout time.Duration) (*sessionRunner, <-chan struct{}, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	r := &sessionRunner{
		ctx:   ctx,
		cfg:   Config{Now: time.Now, SemanticIdle: time.Second, HardTimeout: hardTimeout, ProtocolDriver: driver},
		sess:  &Session{events: make(chan agentbridge.Event, 1), cancel: make(chan cancelRequest, 1)},
		proc:  process.NewFakeRunning(),
		state: agentbridge.NewState(),
	}
	r.state.SessionID = "orchard-session"
	r.startTimers()
	r.sess.events <- agentbridge.Event{Kind: agentbridge.EventLog, Text: "queued"}
	delivered := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-delivered
		r.stopTimers()
		_ = r.proc.Kill(context.Background())
	})
	go func() {
		r.emit(agentbridge.Event{Kind: agentbridge.EventLog, Text: "pending"})
		close(delivered)
	}()
	synctest.Wait()
	return r, delivered, cancel
}

func TestBlockedDeliveryRetainsEventAcrossIdleGraceAndRecovery(t *testing.T) {
	for _, mode := range []string{"grace", "recovery"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				driver := &idleDeliveryDriver{grace: mode == "grace"}
				r, delivered, _ := startIdleDelivery(t, driver, 0)
				time.Sleep(time.Second)
				synctest.Wait()
				wantReads := 1
				if mode == "grace" {
					wantReads = 0
				}
				if driver.graceCalls != 1 || driver.reads != wantReads || r.state.Terminal {
					t.Fatalf("idle policy: grace calls=%d reads=%d state=%+v", driver.graceCalls, driver.reads, r.state)
				}
				select {
				case <-delivered:
					t.Fatal("idle handling acknowledged an undelivered event")
				default:
				}
				if ev := <-r.sess.events; ev.Text != "queued" {
					t.Fatalf("first event = %+v", ev)
				}
				<-delivered
				if ev := <-r.sess.events; ev.Text != "pending" {
					t.Fatalf("pending event lost or reordered: %+v", ev)
				}
			})
		})
	}
}

func TestIdleRecoveryDeadlinePreemptsBlockedDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		driver := &idleDeliveryDriver{}
		r, delivered, _ := startIdleDelivery(t, driver, 0)
		time.Sleep(time.Second)
		synctest.Wait()
		if driver.reads != 1 {
			t.Fatalf("recovery reads = %d", driver.reads)
		}
		time.Sleep(idleRecoveryTimeout)
		<-delivered
		if !r.deliveryInterrupted || r.state.Result.Status != agentbridge.ResultTimeout || r.state.Result.Error != "semantic idle timeout" || driver.ended != 1 {
			t.Fatalf("recovery deadline did not terminate delivery: state=%+v ended=%d", r.state, driver.ended)
		}
	})
}

func TestBlockedDeliveryCannotRenewIdleGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		driver := &idleDeliveryDriver{grace: true}
		r, delivered, _ := startIdleDelivery(t, driver, 0)
		time.Sleep(time.Second)
		synctest.Wait()
		if driver.graceCalls != 1 || driver.reads != 0 {
			t.Fatalf("first expiry: grace calls=%d reads=%d", driver.graceCalls, driver.reads)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if driver.graceCalls != 2 || driver.reads != 1 {
			t.Fatalf("second expiry: grace calls=%d reads=%d", driver.graceCalls, driver.reads)
		}
		time.Sleep(idleRecoveryTimeout)
		<-delivered
		if !r.deliveryInterrupted || r.state.Result.Status != agentbridge.ResultTimeout || driver.ended != 1 {
			t.Fatalf("grace exceeded its bound: state=%+v ended=%d", r.state, driver.ended)
		}
	})
}

func TestCancellationAndHardDeadlinePreemptBlockedIdleRecovery(t *testing.T) {
	for _, mode := range []string{"cancel", "context", "hard"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				driver := &idleDeliveryDriver{}
				r, delivered, cancel := startIdleDelivery(t, driver, 2*time.Second)
				time.Sleep(time.Second)
				synctest.Wait()
				if driver.reads != 1 {
					t.Fatalf("recovery reads = %d", driver.reads)
				}
				wantStatus, wantError := agentbridge.ResultTimeout, "hard timeout"
				if mode == "cancel" {
					wantStatus, wantError = agentbridge.ResultCancelled, "cancelled"
					r.sess.cancel <- cancelRequest{ctx: t.Context()}
				} else if mode == "context" {
					wantStatus, wantError = agentbridge.ResultCancelled, context.Canceled.Error()
					cancel()
				} else {
					time.Sleep(time.Second)
				}
				<-delivered
				if !r.deliveryInterrupted || r.state.Result.Status != wantStatus || r.state.Result.Error != wantError {
					t.Fatalf("termination did not preempt recovery: %+v", r.state)
				}
			})
		})
	}
}
