//go:build riido_windows_renewal

package securecredential

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/teamswyg/riido-daemon/internal/userauth"
)

// The CLI serializes the typed record with json.Marshal. Requiring this exact
// representation also rejects duplicate fields, nulls and unrecognized data.
func validWindowsRenewal(raw []byte) bool {
	var item userauth.Renewal
	if len(raw) == 0 || len(raw) > maxAccessBytes || json.Unmarshal(raw, &item) != nil ||
		item.Version != 1 || item.Token == "" || len(item.Token) > 512 || item.SessionID == "" {
		return false
	}
	canonical, err := json.Marshal(item)
	defer clear(canonical)
	if err != nil || !bytes.Equal(raw, canonical) {
		return false
	}
	if item.Resource != "https://monolith.riido.io" && item.Resource != "https://monolith.api.riido.io" {
		return false
	}
	if item.Binding != nil && (!item.Binding.Valid() || item.Binding.Resource != item.Resource) {
		return false
	}
	if item.Scope == "read" {
		if item.Binding == nil {
			return false
		}
	} else if !slices.Contains(userauth.EverydayWriteScopes(), item.Scope) {
		return false
	}
	if item.Pending != "" {
		pair, e := base64.RawURLEncoding.Strict().DecodeString(item.Pending)
		defer clear(pair)
		if e != nil || len(pair) != 32 || len(item.Pending) != 43 {
			return false
		}
	}
	return true
}

func validRenewalRequest(req request, value []byte) bool {
	if _, err := installationHash(req.Key); err != nil || req.Version != 1 {
		return false
	}
	switch req.Operation {
	case "session-load", "session-delete":
		return len(value) == 0
	case "session-save":
		return validWindowsRenewal(value)
	}
	return false
}

// Only the service derives this namespace, using the connected process token.
// The CLI already hashes resource, origin and the scope-specific slot into key.
func renewalSlot(sid, key string) string {
	digest := sha256.Sum256([]byte("riido-cli-renewal.v1\x00" + sid + "\x00" + key))
	return "renewal-" + hex.EncodeToString(digest[:])
}

// Service profile only. Never open the interactive user's access-cache slot.
func renewalRecord(sid string, input []byte) (any, error) {
	var req request
	if sid == "" || json.Unmarshal(input, &req) != nil || req.Interactive {
		return nil, ErrUnavailable
	}
	canonical, err := json.Marshal(req)
	defer clear(canonical)
	if err != nil || !bytes.Equal(canonical, input) {
		return nil, ErrUnavailable
	}
	value, err := base64.StdEncoding.Strict().DecodeString(req.Value)
	defer clear(value)
	if err != nil || !validRenewalRequest(req, value) {
		return nil, ErrUnavailable
	}
	slot := renewalSlot(sid, req.Key)
	switch req.Operation {
	case "session-load":
		blob, e := readWindowsSlot(slot)
		if e != nil {
			return nil, e
		}
		raw, e := protectAccessItem(slot, blob, true)
		defer clear(raw)
		if e != nil || !validWindowsRenewal(raw) {
			return nil, ErrUnavailable
		}
		return map[string]any{"present": true, "value": base64.StdEncoding.EncodeToString(raw)}, nil
	case "session-save":
		sealed, e := protectAccessItem(slot, value, false)
		if e != nil {
			return nil, e
		}
		return map[string]bool{"present": true}, setRegistryBinary(slot, sealed)
	case "session-delete":
		return map[string]bool{"present": false}, setRegistryBinary(slot, nil)
	}
	return nil, ErrUnavailable
}
