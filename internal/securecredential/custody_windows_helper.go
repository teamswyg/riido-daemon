//go:build windows

package securecredential

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"
)

func ServeWindowsCustody() error {
	caller, err := verifiedWindowsCaller()
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(caller)
	input, err := io.ReadAll(io.LimitReader(os.Stdin, maxMessageBytes+1))
	if err != nil || len(input) > maxMessageBytes {
		return ErrUnavailable
	}
	defer clear(input)
	data, err := windowsRequest(input)
	if windowsProcessAlive(caller) != nil {
		return ErrUnavailable
	}
	return writeWindowsResponse(os.Stdout, data, err)
}

func writeWindowsResponse(out io.Writer, data any, err error) error {
	result := map[string]any{"version": 1, "ok": err == nil}
	if err != nil {
		code := "UNAVAILABLE"
		if errors.Is(err, ErrCancelled) {
			code = "CANCELLED"
		}
		if errors.Is(err, ErrInteractionRequired) {
			code = "INTERACTION_REQUIRED"
		}
		if errors.Is(err, ErrNotFound) {
			code = "NOT_FOUND"
		}
		result["error"] = map[string]string{"code": code, "message": code}
	} else {
		result["data"] = data
	}
	return json.NewEncoder(out).Encode(result)
}

func windowsRequest(input []byte) (any, error) {
	fields, err := installationObject(input, "version", "operation", "key", "interactive", "value")
	var req request
	if err != nil || len(fields) < 4 || fields["interactive"] == nil || json.Unmarshal(input, &req) != nil || req.Version != 1 {
		return nil, ErrUnavailable
	}
	if _, err := installationHash(req.Key); err != nil {
		return nil, err
	}
	value, err := base64.StdEncoding.Strict().DecodeString(req.Value)
	defer clear(value)
	if err != nil || base64.StdEncoding.EncodeToString(value) != req.Value || len(value) > maxValueBytes {
		return nil, ErrUnavailable
	}
	switch req.Operation {
	case "status", "load", "delete", "confirm", "access-load", "access-delete":
		if len(value) != 0 {
			return nil, ErrUnavailable
		}
	case "installation-existing-key", "installation-device-link-proof", "installation-device-transfer-proof",
		"installation-repair-proof", "installation-transfer-repair-proof":
		if !req.Interactive {
			return nil, ErrInteractionRequired
		}
		return windowsExistingInstallation(req, value)
	case "save", "installation-key", "installation-proof", "access-save":
		if len(value) == 0 {
			return nil, ErrUnavailable
		}
	default:
		return nil, ErrUnavailable
	}
	if isAccessOperation(req.Operation) {
		return windowsCachedAccess(req, value)
	}
	if !req.Interactive && req.Operation != "status" {
		return nil, ErrInteractionRequired
	}
	return windowsCredential(req, value)
}
