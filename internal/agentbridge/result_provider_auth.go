package agentbridge

// ProviderAuthFailureCategory is the control-plane failure category for a run
// that stopped at provider login. A same-thread follow-up then starts a fresh
// run with the thread context instead of resuming the login-failed session.
const ProviderAuthFailureCategory = "provider_authentication"

// ProviderAuthCategory returns ProviderAuthFailureCategory for a failed
// or blocked result that stopped at provider login, and "" otherwise.
func (r Result) ProviderAuthCategory() string {
	if !r.ProviderAuthRequired {
		return ""
	}
	switch r.Status {
	case ResultFailed, ResultBlocked:
		return ProviderAuthFailureCategory
	default:
		return ""
	}
}
