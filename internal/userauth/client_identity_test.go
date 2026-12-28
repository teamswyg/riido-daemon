package userauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIdentifiesItselfOnlyToRiido(t *testing.T) {
	t.Cleanup(func() { SetClientVersion("dev") })
	var got []string
	record := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Values("X-Riido-Client") })
	riido, other := httptest.NewServer(record), httptest.NewServer(record)
	defer riido.Close()
	defer other.Close()
	client, err := NewClient(Config{ClientID: "riido-cli", Resource: riido.URL, Endpoints: Endpoints{AuthorizeURL: riido.URL + "/a", TokenURL: riido.URL + "/t", RevokeURL: riido.URL + "/r"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ version, origin, want string }{
		{"v0.1.85", riido.URL, "cli/v0.1.85"},
		{"bad version\n", riido.URL, "cli/dev"},
		{"v0.1.85", other.URL, ""},
	} {
		SetClientVersion(test.version)
		request, _ := http.NewRequest(http.MethodGet, test.origin, nil)
		response, err := client.http.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if test.want == "" && len(got) != 0 || test.want != "" && (len(got) != 1 || got[0] != test.want) {
			t.Fatalf("%q to %s: %q", test.version, test.origin, got)
		}
		if request.Header.Get("X-Riido-Client") != "" {
			t.Fatal("caller request was changed")
		}
	}
}
