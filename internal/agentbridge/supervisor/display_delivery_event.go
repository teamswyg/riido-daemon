package supervisor

import (
	"reflect"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

// Activity describes work already performed. Authority-bearing notifications
// still fence this lane before an approval, recovery or terminal transition.
func displayDeliveryEvent(ev agentbridge.Event) bool {
	if plainDeliveryEvent(ev) {
		return true
	}
	switch ev.Kind {
	case agentbridge.EventToolCallStarted, agentbridge.EventToolCallCompleted, agentbridge.EventToolCallFailed:
		ev.Tool = agentbridge.ToolRef{}
		ev.Err = ""
		ev.AutomaticallyApproved = false
	case agentbridge.EventLifecycle:
		if ev.Phase != agentbridge.StateRunning && ev.Phase != agentbridge.StateToolRunning {
			return false
		}
		ev.Phase = ""
	default:
		return false
	}
	ev.At, ev.Text = time.Time{}, ""
	return reflect.DeepEqual(ev, agentbridge.Event{Kind: ev.Kind})
}

func displayDeliveryBytes(ev agentbridge.Event) int {
	n := len(ev.Text) + len(ev.Err) + len(ev.Tool.ID) + len(ev.Tool.Name) + len(ev.Tool.Kind) + len(ev.Tool.ProviderRequestID)
	for key, value := range ev.Tool.Args {
		n += len(key) + len(value)
	}
	return n
}
