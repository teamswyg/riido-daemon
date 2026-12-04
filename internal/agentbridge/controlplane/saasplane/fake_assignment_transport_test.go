package saasplane

import (
	"net/http"
	"net/http/httptest"
)

// Exercise assignment HTTP handlers without binding a local listener.
type fakeAssignmentTransport struct {
	fake *fakeAssignmentServer
}

func (t fakeAssignmentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	recorder := httptest.NewRecorder()
	t.fake.handle(recorder, req)
	response := recorder.Result()
	response.Request = req
	return response, nil
}
