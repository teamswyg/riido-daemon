//go:build !linux

package securecredential

func NewPlatformStore(helper, locks string, interactive bool) Store {
	return Store{HelperPath: helper, LockDir: locks, Interactive: interactive, SharedSession: interactive}
}
