package runtimeactor

import "time"

// Budget guidance follows the task prompt so shared native session writers receive
// it too. It describes the existing session limit; it never owns or changes timers.
func appendExecutionBudgetInstructions(prompt string, hardTimeout time.Duration) string {
	if hardTimeout <= 0 {
		return prompt
	}
	return prompt + "\n\n<riido-execution-budget>\n" +
		"Maximum active runtime: " + hardTimeout.String() + ". This is the run's total active-time limit, not a live remaining-time counter. Human approval waits follow the existing clock pause rules.\n" +
		"Plan bounded steps. Before starting work that may outlast the remaining budget, preserve verified partial results, evidence locations, and unfinished next steps at an already authorized destination. If no destination is authorized, report that boundary rather than granting yourself access.\n" +
		"Leave time to confirm persistence and finish the run. Unfinished or failed checks remain unfinished or failed. This guidance does not extend a deadline, grant permission, authorize automatic approval or replay, or guarantee that results were saved.\n" +
		"</riido-execution-budget>"
}
