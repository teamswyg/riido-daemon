package supervisor

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

type structuredDeliveryAdapter struct {
	stubAdapter
	event agentbridge.Event
}

func (a *structuredDeliveryAdapter) Translate(raw agentbridge.RawEvent) ([]agentbridge.Event, []agentbridge.Command, error) {
	if raw.Type == "event" {
		return []agentbridge.Event{a.event}, nil, nil
	}
	return a.stubAdapter.Translate(raw)
}

type blockedStructuredReporter struct {
	*reporterProbe
	event   agentbridge.Event
	entered chan struct{}
	release chan struct{}
}

func (r *blockedStructuredReporter) ReportEvent(ctx context.Context, id string, ev agentbridge.Event) error {
	if ev.Kind == r.event.Kind && ev.Phase == r.event.Phase && ev.ExecutionContext == nil {
		select {
		case <-r.entered:
		default:
			close(r.entered)
		}
		select {
		case <-r.release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return r.reporterProbe.ReportEvent(ctx, id, ev)
}
