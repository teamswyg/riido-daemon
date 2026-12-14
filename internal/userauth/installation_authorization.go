package userauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"time"
)

type installationAuthorization struct {
	proof InstallationProof
	sign  InstallationSigner
}

func (c *Client) BeginInstallationAuthorization(ctx context.Context, key InstallationKey, sign InstallationSigner) (*Authorization, error) {
	return c.beginInstallation(ctx, key, sign, "", "")
}

func (c *Client) BeginWorkspaceWriteAuthorization(ctx context.Context, key InstallationKey, sign InstallationSigner, workspace, parent string, optional ...string) (*Authorization, error) {
	if len(c.config.Scopes) != 1 || !IsWriteScope(c.config.Scopes[0]) || !threadReadID(workspace) || !threadReadID(parent) {
		return nil, failure("INVALID_CONFIG")
	}
	if !validOffer(c.config.Scopes[0], optional) {
		return nil, failure("INVALID_CONFIG")
	}
	return c.beginInstallation(ctx, key, sign, workspace, parent, optional...)
}

func (c *Client) beginInstallation(ctx context.Context, key InstallationKey, sign InstallationSigner, workspace, parent string, optional ...string) (*Authorization, error) {
	if err := c.validateInstallationConfiguration(key, sign); err != nil {
		return nil, err
	}
	a, err := c.BeginAuthorization(ctx)
	if err != nil {
		return nil, err
	}
	address, _ := url.Parse(a.URL)
	query := address.Query()
	intent, err := c.createBoundInstallationIntent(a.ctx, key, query, workspace, parent, optional)
	if err != nil {
		a.Close()
		return nil, err
	}
	if err := a.ctx.Err(); err != nil {
		a.Close()
		return nil, err
	}
	challenge, _ := base64.RawURLEncoding.DecodeString(intent.Challenge)
	digest := sha256.Sum256(challenge)
	a.offered = append([]string(nil), optional...)
	a.installation = &installationAuthorization{sign: sign, proof: InstallationProof{
		Resource: c.config.Resource, ClientID: c.config.ClientID, Intent: intent.ID,
		ChallengeHash: hex.EncodeToString(digest[:]), KeyFingerprint: key.KeyFingerprint,
		RedirectURI: a.RedirectURI, CodeChallenge: query.Get("code_challenge"), State: a.state, ExpiresAt: intent.ExpiresAt,
	}}
	if scope := query.Get("scope"); IsWriteScope(scope) {
		a.installation.proof.Scope = scope
	}
	query.Set("installation_intent", intent.ID)
	address.RawQuery = query.Encode()
	a.URL = address.String()
	return a, nil
}

func (c *Client) validateInstallationConfiguration(key InstallationKey, sign InstallationSigner) error {
	if sign == nil || key.Algorithm != "p256-sha256-x962-der-v1" {
		return failure("STORAGE_ERROR")
	}
	raw, err := decodeInstallationURL(key.PublicKey, 65)
	if err != nil {
		return failure("STORAGE_ERROR")
	}
	if _, err = ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw); err != nil {
		return failure("STORAGE_ERROR")
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != key.KeyFingerprint {
		return failure("STORAGE_ERROR")
	}
	if c.config.ClientID != "riido-cli" || len(c.config.Scopes) != 1 || (c.config.Scopes[0] != "read" && !IsWriteScope(c.config.Scopes[0])) ||
		c.resource.Path != "" || c.resource.RawPath != "" || c.resource.RawQuery != "" || c.resource.ForceQuery {
		return failure("INVALID_CONFIG")
	}
	for _, endpoint := range []string{c.config.Endpoints.AuthorizeURL, c.config.Endpoints.TokenURL, c.config.Endpoints.RevokeURL} {
		u, _ := url.Parse(endpoint)
		if !c.permits(u) || u.RawQuery != "" || u.ForceQuery {
			return failure("INVALID_CONFIG")
		}
	}
	return nil
}

func decodeInstallationURL(value string, size int) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) != size || base64.RawURLEncoding.EncodeToString(raw) != value {
		return nil, failure("INVALID_RESPONSE")
	}
	return raw, nil
}

func (a *Authorization) waitContext() (context.Context, context.CancelFunc) {
	if a.installation != nil {
		return context.WithDeadline(a.ctx, time.Unix(a.installation.proof.ExpiresAt, 0))
	}
	return context.WithCancel(a.ctx)
}

// CompleteOneTimeApproval accepts only the state for this pending request.
// Use the ordinary installation proof and PKCE exchange, including its expiry.
func (a *Authorization) CompleteOneTimeApproval(ctx context.Context, code, state string) (Credential, error) {
	a.mu.Lock()
	if a.used || a.installation == nil || a.desktop != nil || len(a.offered) != 0 || state == "" || state != a.state ||
		(a.installation.proof.Scope != CommentWriteScope && a.installation.proof.Scope != SessionWriteScope) {
		a.mu.Unlock()
		return Credential{}, failure("AUTH_CALLBACK")
	}
	a.used = true
	a.mu.Unlock()
	defer a.Close()
	if err := a.ctx.Err(); err != nil {
		return Credential{}, err
	}
	return a.exchange(ctx, code)
}
