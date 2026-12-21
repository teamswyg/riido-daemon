package agentbridge

import "testing"

func TestResultProviderAuthFailureCategoryOnlyForLoginFailures(t *testing.T) {
	for _, test := range []struct {
		name string
		res  Result
		want string
	}{
		{"failed login", Result{Status: ResultFailed, ProviderAuthRequired: true}, ProviderAuthFailureCategory},
		{"blocked login", Result{Status: ResultBlocked, ProviderAuthRequired: true}, ProviderAuthFailureCategory},
		{"cancelled login", Result{Status: ResultCancelled, ProviderAuthRequired: true}, ""},
		{"completed login flag", Result{Status: ResultCompleted, ProviderAuthRequired: true}, ""},
		{"ordinary failure", Result{Status: ResultFailed, Error: "tool failed"}, ""},
	} {
		if got := test.res.ProviderAuthCategory(); got != test.want {
			t.Fatalf("%s: category = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestProviderAuthFailureCategoryWireValue(t *testing.T) {
	// The control plane matches this exact value to start a fresh same-thread run.
	if ProviderAuthFailureCategory != "provider_authentication" {
		t.Fatalf("ProviderAuthFailureCategory = %q", ProviderAuthFailureCategory)
	}
}
