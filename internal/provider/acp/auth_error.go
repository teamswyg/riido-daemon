package acp

import "strings"

// ACPAuthRequiredMessage marks a session failure caused by a missing or expired
// provider login. Keep the wording aligned with providerHealthObservation, which
// maps "login"/"authentication" reasons to the login-required diagnostic.
const ACPAuthRequiredMessage = "provider login is required (ACP authentication required)"

// acpAuthRequiredCode is the ACP JSON-RPC error code for auth_required.
const acpAuthRequiredCode = -32000

func isACPAuthError(e map[string]any) bool {
	if code, ok := e["code"].(float64); ok && int(code) == acpAuthRequiredCode {
		return true
	}
	message := strings.ToLower(str(e, "message"))
	return strings.Contains(message, "authentication required") ||
		strings.Contains(message, "auth_required") ||
		strings.Contains(message, "not logged in") ||
		strings.Contains(message, "not authenticated") ||
		strings.Contains(message, "login required")
}
