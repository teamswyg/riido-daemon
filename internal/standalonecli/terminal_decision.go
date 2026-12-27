package standalonecli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"runtime"

	"github.com/teamswyg/riido-daemon/internal/securecredential"
)

type TerminalTarget struct {
	Action    string `json:"action"`
	Workspace string `json:"workspace,omitempty"`
	Team      string `json:"team,omitempty"`
	Component string `json:"component,omitempty"`
	File      string `json:"file,omitempty"`
	Version   string `json:"version,omitempty"`
	Request   string `json:"request,omitempty"`
}

type terminalRequest struct {
	Target    TerminalTarget `json:"target"`
	Challenge string         `json:"challenge,omitempty"`
	Signature string         `json:"signature,omitempty"`
}
type terminalOffer struct {
	securecredential.InstallationPublicKey
	Challenge  string `json:"challenge"`
	TargetHash string `json:"target_hash"`
}
type terminalSigner interface {
	SignTerminalDecision(context.Context, securecredential.InstallationPublicKey, securecredential.TerminalDecisionProof) (string, error)
}
type decisionTransport interface {
	Do(context.Context, *http.Request) (*http.Response, error)
}

var (
	ErrDecisionCancelled = errors.New("terminal confirmation cancelled")
	ErrDecisionUnknown   = errors.New("terminal confirmation result unknown")
	ErrDecisionFailed    = errors.New("terminal confirmation failed")
)

// TryTerminalDecision returns false,nil only before prompting, when browser
// confirmation is required. Never silently retry a submitted decision.
func (s *Service) TryTerminalDecision(ctx context.Context, t TerminalTarget, confirm func() error) (bool, error) {
	return s.tryDecision(ctx, t, confirm, nil)
}

type approvalCode struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

func (approvalCode) String() string   { return "[redacted terminal response]" }
func (approvalCode) GoString() string { return "[redacted terminal response]" }
func (s *Service) tryDecision(ctx context.Context, t TerminalTarget, confirm func() error, code *approvalCode) (bool, error) {
	store, ok := s.store.(*ProtectedStore)
	if !ok || store == nil || (runtime.GOOS != "darwin" && runtime.GOOS != "windows") || confirm == nil {
		return false, nil
	}
	signer, ok := store.Native.(terminalSigner)
	if !ok {
		return false, nil
	}
	return runTerminalDecision(ctx, s.manager, signer, s.origin, t, confirm, code)
}

func runTerminalDecision(ctx context.Context, transport decisionTransport, signer terminalSigner, origin string, t TerminalTarget, confirm func() error, code *approvalCode) (bool, error) {
	switch t.Action {
	case "comment-once", "session-once":
		if code == nil {
			return false, ErrDecisionFailed
		}
	case "trash-delete", "attachment-delete", "workspace-create", "workspace-rename", "team-create", "team-rename":
	default:
		return false, nil
	}
	post := func(q terminalRequest) (*http.Response, error) {
		body, err := json.Marshal(q)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/oauth/cli/terminal-decisions", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.GetBody = nil
		return transport.Do(ctx, req)
	}
	resp, err := post(terminalRequest{Target: t})
	if err != nil {
		return false, ErrDecisionFailed
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return false, nil
	case http.StatusOK:
	default:
		return false, ErrDecisionFailed
	}
	var offer terminalOffer
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	raw, marshalErr := json.Marshal(t)
	if marshalErr != nil {
		return false, ErrDecisionFailed
	}
	hash := sha256.Sum256(raw)
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &offer) != nil || offer.Algorithm != securecredential.InstallationKeyAlgorithm || offer.TargetHash != hex.EncodeToString(hash[:]) || len(offer.Challenge) != 43 || len(offer.KeyFingerprint) != 64 || offer.PublicKey == "" {
		return false, ErrDecisionFailed
	}
	if err = confirm(); err != nil {
		return false, err
	}
	if ctx.Err() != nil {
		return false, ErrDecisionFailed
	}
	proof := securecredential.TerminalDecisionProof{Resource: origin, ClientID: "riido-cli", Action: t.Action, KeyFingerprint: offer.KeyFingerprint, TargetHash: offer.TargetHash, Challenge: offer.Challenge}
	sig, err := signer.SignTerminalDecision(ctx, offer.InstallationPublicKey, proof)
	if err != nil || sig == "" || ctx.Err() != nil {
		return false, ErrDecisionFailed
	}
	result, err := post(terminalRequest{Target: t, Challenge: offer.Challenge, Signature: sig})
	if err != nil {
		return false, ErrDecisionUnknown
	}
	defer result.Body.Close()
	if code != nil {
		if result.StatusCode != http.StatusOK {
			return false, ErrDecisionFailed
		}
		b, err := io.ReadAll(io.LimitReader(result.Body, 2049))
		if err != nil || len(b) > 2048 || json.Unmarshal(b, code) != nil || code.Code == "" || code.State == "" {
			return false, ErrDecisionFailed
		}
		return true, nil
	}
	if result.StatusCode != http.StatusNoContent {
		return false, ErrDecisionUnknown
	}
	return true, nil
}
