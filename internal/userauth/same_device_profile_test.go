package userauth

import "testing"

func TestSameDeviceRecoveryBindsCanonicalProfile(t *testing.T) {
	for resource, want := range map[string]string{
		"https://monolith.api.riido.io": "staging",
		"https://monolith.riido.io":     "production",
		"https://monolith.riido.io/":    "",
		"https://app.riido.io":          "",
		"http://monolith.riido.io":      "",
		"":                              "",
	} {
		if got := SameDeviceProfile(resource); got != want {
			t.Errorf("%q selected %q, want %q", resource, got, want)
		}
	}
}
