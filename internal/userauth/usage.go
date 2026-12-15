package userauth

import "sync/atomic"

// Personal CLI processes run one command. Multiple credential checks in that
// command count as one observation of each kind and never expose the credential.
type CommandAuthUsage struct {
	AccessReused    atomic.Bool
	ApprovalReused  atomic.Bool
	NewApproval     atomic.Bool
	Refreshed       atomic.Bool
	Login           atomic.Bool
	Reauthenticated atomic.Bool
}

var activeUsage atomic.Pointer[CommandAuthUsage]

func ObserveCommandAuth(usage *CommandAuthUsage) { activeUsage.Store(usage) }
