package userauth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadGrantLocatorUsesSameLockedLogin(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	client, _ := NewClient(configFor(server))
	credential := validCredential()
	credential.AccessToken = "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"cliGrantId":"server-grant"}`)) + ".signature"
	store := newFakeStore(credential)
	manager := NewManager(client, store)
	var saved SessionReadClient
	err := manager.WithReadSession(t.Context(), func(c SessionReadClient) error {
		saved = c
		id, err := c.ReadGrantID()
		if err != nil || id != "server-grant" || id == credential.SessionID {
			t.Fatal("wrong grant locator", err)
		}
		store.credential.SessionID = "replacement-login"
		return nil
	})
	if !errors.Is(err, ErrLoggedOut) {
		t.Fatalf("result from replaced login: %v", err)
	}
	if _, err = saved.ReadGrantID(); !errors.Is(err, ErrLoggedOut) {
		t.Fatalf("locator available after protected read: %v", err)
	}
	store.credential = validCredential()
	err = manager.WithReadSession(context.Background(), func(c SessionReadClient) error {
		_, err := c.ReadGrantID()
		return err
	})
	if !errors.Is(err, ErrReauthRequired) {
		t.Fatalf("opaque access token used as a grant locator: %v", err)
	}
}
