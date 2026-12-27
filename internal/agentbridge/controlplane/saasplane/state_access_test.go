package saasplane

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStateCancellationCannotRaceStartedResult(t *testing.T) {
	p := &Plane{ops: make(chan stateOp, 4), done: make(chan struct{})}
	go p.loop()
	defer p.Close()
	started, finish := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	var result int
	go func() { done <- p.withState(ctx, func(*planeState) { close(started); <-finish; result = 42 }) }()
	<-started
	cancel()
	select {
	case <-done:
		close(finish)
		t.Fatal("caller returned during state access")
	case <-time.After(20 * time.Millisecond):
	}
	queued, stop := context.WithCancel(t.Context())
	rejected := make(chan error, 1)
	go func() { rejected <- p.withState(queued, func(*planeState) { t.Error("cancelled request executed") }) }()
	stop()
	select {
	case err := <-rejected:
		if !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Error("queued cancellation blocked")
	}
	close(finish)
	<-done
	if result != 42 {
		t.Fatal("state result not published")
	}
}
