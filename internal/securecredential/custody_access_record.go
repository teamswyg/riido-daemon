//go:build linux || windows

package securecredential

import (
	"encoding/json"
	"runtime"
	"time"
)

func isAccessOperation(op string) bool {
	return op == "access-load" || op == "access-save" || op == "access-delete"
}

// Only the short-lived access record belongs in the non-interactive OS item.
func validCachedAccess(raw []byte) bool {
	if len(raw) == 0 || len(raw) > maxAccessBytes {
		return false
	}
	outer, e := installationObject(raw, "schema_version", "grant")
	if e != nil || len(outer) != 2 {
		return false
	}
	var version string
	if json.Unmarshal(outer["schema_version"], &version) != nil || version != "riido-cli-access.v1" {
		return false
	}
	fields, e := installationObject(outer["grant"], "binding", "session_id", "access_token", "expires_at", "token_type", "scope", "rejected")
	if e != nil {
		return false
	}
	// The Windows helper must persist server rejection without copying
	// refresh material. Keep the Linux service's original schema.
	if marker := fields["rejected"]; marker != nil {
		var rejected bool
		if runtime.GOOS != "windows" || json.Unmarshal(marker, &rejected) != nil {
			return false
		}
	}
	for _, k := range []string{"session_id", "access_token", "expires_at", "token_type"} {
		if fields[k] == nil {
			return false
		}
	}
	if runtime.GOOS == "windows" {
		return validWindowsAccessFields(fields)
	}
	return true
}

// The non-interactive Windows slot accepts only the AccessGrant wire format.
// Keep binding optional for legacy entries and leave expiry policy to userauth.
func validWindowsAccessFields(fields map[string]json.RawMessage) bool {
	var grantType string
	if json.Unmarshal(fields["token_type"], &grantType) != nil || grantType != "Bearer" {
		return false
	}
	var expires time.Time
	if json.Unmarshal(fields["expires_at"], &expires) != nil {
		return false
	}
	for _, key := range []string{"session_id", "access_token", "scope"} {
		if key == "scope" && fields[key] == nil {
			continue
		}
		var value string
		if json.Unmarshal(fields[key], &value) != nil || (key != "scope" && value == "") {
			return false
		}
	}
	if fields["binding"] == nil {
		return true
	}
	binding, err := installationObject(fields["binding"], "resource", "client_id", "account_id", "key_fingerprint", "auth_origin")
	if err != nil || len(binding) != 5 {
		return false
	}
	for key, raw := range binding {
		var value string
		if json.Unmarshal(raw, &value) != nil || value == "" {
			return false
		}
		if key == "auth_origin" && value != "browser" && value != "desktop" {
			return false
		}
	}
	return true
}
