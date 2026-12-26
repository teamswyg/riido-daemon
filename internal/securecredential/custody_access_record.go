//go:build linux || windows

package securecredential

import (
	"encoding/json"
	"runtime"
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
	return true
}
