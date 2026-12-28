package userauth

import (
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
)

const clientHeader = "X-Riido-Client"

var (
	clientVersionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`)
	clientVersion        atomic.Value
)

// SetClientVersion sets the build version that the Riido API sees. A value
// the server would reject is reported as "dev".
func SetClientVersion(version string) {
	version = strings.TrimSpace(version)
	if !clientVersionPattern.MatchString(version) {
		version = "dev"
	}
	clientVersion.Store(version)
}

// identifiedTransport names this CLI and its version on Riido API requests
// only. It adds no user, workspace or command data.
type identifiedTransport struct {
	client *Client
	next   http.RoundTripper
}

func (t identifiedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}
	if !t.client.permits(request.URL) {
		return next.RoundTrip(request)
	}
	version, _ := clientVersion.Load().(string)
	if version == "" {
		version = "dev"
	}
	// RoundTrip must not change the caller's request.
	request = request.Clone(request.Context())
	request.Header.Set(clientHeader, "cli/"+version)
	return next.RoundTrip(request)
}
