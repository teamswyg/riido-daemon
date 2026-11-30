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

func startIdleDelivery(t *testing.T, driver *idleDeliveryDriver) (*sessionRunner, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	r := &sessionRunner{
		ctx:   ctx,
		cfg:   Config{Now: time.Now, SemanticIdle: time.Second, ProtocolDriver: driver},
		sess:  &Session{events: make(chan agentbridge.Event, 1)},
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
	return r, delivered
}

func TestBlockedDeliveryRetainsEventAcrossIdleGraceAndRecovery(t *testing.T) {
	for _, mode := range []string{"grace", "recovery"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				driver := &idleDeliveryDriver{grace: mode == "grace"}
				r, delivered := startIdleDelivery(t, driver)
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
		r, delivered := startIdleDelivery(t, driver)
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
