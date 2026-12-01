package saasplane

import (
	"context"
	"errors"

	assignmentcontract "github.com/teamswyg/riido-contracts/assignment"
)

// Only the private claim captured from authenticated PollActive can admit a
// running resume. Public metadata or a mutable assignment snapshot cannot.
func (p *Plane) admitRecoveredRunning(ctx context.Context, executionID string, a assignmentcontract.Assignment) (bool, error) {
	binding, err := p.claimBinding(ctx, executionID)
	if err != nil || binding == nil || binding.resumeSessionID == "" {
		return false, err
	}
	valid := false
	err = p.withState(ctx, func(s *planeState) {
		current, ok := s.assignmentsByExecution[executionID]
		identity := binding.assignment
		valid = ok && currentClaimScope(ctx, s, executionID) && !binding.serverTerminal.Load() &&
			binding.deviceID == p.cfg.DeviceID && binding.daemonID == p.cfg.DaemonID &&
			s.runtimeIDsByExecution[executionID] == binding.runtimeID &&
			current.ID == a.ID && current.ID == identity.ID && current.TaskID == identity.TaskID &&
			current.ComponentID == identity.ComponentID && current.AgentID == identity.AgentID &&
			current.RuntimeProvider == identity.RuntimeProvider && current.LeaseToken == identity.LeaseToken &&
			current.State == assignmentcontract.AssignmentRunning &&
			assignmentResumeSessionID(current) == binding.resumeSessionID
	})
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && !valid {
		err = errors.New("recovered running claim authority changed")
	}
	if err != nil {
		return true, &readyReportError{cause: err, phase: "resume_admission", reason: "authority_invalid"}
	}
	return true, nil
}
