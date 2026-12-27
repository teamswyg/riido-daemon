package saasplane

import (
	"context"
	"errors"
	"sync/atomic"
)

func (p *Plane) withState(ctx context.Context, fn func(*planeState)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// A callback often populates the caller's result variables. Cancellation
	// may withdraw a queued operation, but cannot race a callback already writing.
	var claimed atomic.Bool
	run := func(state *planeState) {
		if claimed.CompareAndSwap(false, true) {
			fn(state)
		}
	}
	ack := make(chan struct{})
	select {
	case p.ops <- stateOp{fn: run, ack: ack}:
	case <-p.done:
		return errors.New("saasplane: closed")
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-ack:
		return nil
	case <-p.done:
		return errors.New("saasplane: closed")
	case <-ctx.Done():
		if claimed.CompareAndSwap(false, true) {
			return ctx.Err()
		}
		<-ack
		return ctx.Err()
	}
}
