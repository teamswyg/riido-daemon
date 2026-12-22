package saasplane

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Existing fixtures use both default clients and server.Client(). Route only
// registered fixture hosts in memory so neither path needs a listening socket.
var assignmentFixtureTransport = &inMemoryAssignmentTransport{
	handlers: make(map[string]http.Handler),
	next:     http.DefaultTransport,
}

func TestMain(m *testing.M) {
	http.DefaultTransport = assignmentFixtureTransport
	m.Run()
}

type inMemoryAssignmentTransport struct {
	mu       sync.RWMutex
	sequence uint64
	handlers map[string]http.Handler
	next     http.RoundTripper
}

func (transport *inMemoryAssignmentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	transport.mu.RLock()
	handler := transport.handlers[req.URL.Host]
	transport.mu.RUnlock()
	if handler == nil {
		if strings.HasSuffix(req.URL.Hostname(), ".assignment-fixture.invalid") {
			return nil, fmt.Errorf("assignment fixture is closed")
		}
		return transport.next.RoundTrip(req)
	}
	if req.Body != nil {
		defer req.Body.Close()
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	response := recorder.Result()
	response.Request = req
	return response, nil
}

type inMemoryAssignmentServer struct {
	URL  string
	host string
}

func newInMemoryAssignmentServer(handler http.Handler) *inMemoryAssignmentServer {
	transport := assignmentFixtureTransport
	transport.mu.Lock()
	defer transport.mu.Unlock()
	transport.sequence++
	host := fmt.Sprintf("%d.assignment-fixture.invalid", transport.sequence)
	transport.handlers[host] = handler
	return &inMemoryAssignmentServer{URL: "https://" + host, host: host}
}

func (server *inMemoryAssignmentServer) Client() *http.Client {
	return &http.Client{Transport: assignmentFixtureTransport}
}

func (server *inMemoryAssignmentServer) Close() {
	assignmentFixtureTransport.mu.Lock()
	defer assignmentFixtureTransport.mu.Unlock()
	delete(assignmentFixtureTransport.handlers, server.host)
}
