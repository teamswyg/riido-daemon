package userauth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

// readGrantLocator extracts a lookup hint for the issuing monolith. It has no
// authority on its own: the server checks the active grant, actor and installation.
func readGrantLocator(token string) string {
	if len(token) > 32<<10 {
		return ""
	}
	header, payloadAndSig, ok := strings.Cut(token, ".")
	payload, signature, signed := strings.Cut(payloadAndSig, ".")
	if !ok || !signed || header == "" || signature == "" || strings.Contains(signature, ".") {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	var claims struct {
		Grant string `json:"cliGrantId"`
	}
	if err != nil || json.Unmarshal(b, &claims) != nil || !threadReadID(claims.Grant) {
		return ""
	}
	return claims.Grant
}

func (s *sessionReadClient) ReadGrantID() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active || s.manager.generation.Load() != s.generation {
		return "", ErrLoggedOut
	}
	if s.grantID == "" {
		return "", ErrReauthRequired
	}
	return s.grantID, nil
}
