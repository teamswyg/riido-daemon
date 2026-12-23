package supervisor

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func TestRecoveryDeadlineProducesTimeoutWithCancellationPrecedence(t *testing.T) {
	for _, row := range []struct {
		name string
		err  error
		want agentbridge.ResultStatus
	}{
		{"deadline", &recoveryFailure{cause: context.DeadlineExceeded}, agentbridge.ResultTimeout},
		{"wrapped deadline", fmt.Errorf("activation: %w", &recoveryFailure{cause: context.DeadlineExceeded}), agentbridge.ResultTimeout},
		{"cancelled deadline", &recoveryFailure{cause: errors.Join(context.DeadlineExceeded, context.Canceled)}, agentbridge.ResultCancelled},
		{"attempt exhaustion", &recoveryFailure{cause: errors.New("provider recovery budget exhausted")}, agentbridge.ResultFailed},
		{"authorization", &recoveryFailure{cause: errors.New("not authorized"), blocked: true}, agentbridge.ResultBlocked},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := resultForActivationError(row.err); got.Status != row.want {
				t.Fatalf("activation status=%s want=%s error=%s", got.Status, row.want, got.Error)
			}
		})
	}
}
