package userapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestSprintCurrentRequiresAnExplicitEmptyResult(t *testing.T) {
	for _, tc := range []struct {
		data  string
		valid bool
	}{
		{`{"item":null}`, true}, {`{}`, false}, {`{"item":{"id":"invalid"}}`, false},
	} {
		r := Reader{Endpoint: "https://qa.example/graphql", Client: doerFunc(func(context.Context, *http.Request) (*http.Response, error) {
			return response(http.StatusOK, `{"data":`+tc.data+`}`), nil
		})}
		s, err := r.SprintGet(t.Context(), "team", "")
		if s != nil || tc.valid != (err == nil) || !tc.valid && !errors.Is(err, ErrInvalidResponse) {
			t.Fatalf("%s: %#v %v", tc.data, s, err)
		}
	}
}

func TestSprintPaginationReturnsLegacyRowsAndValidatesPage(t *testing.T) {
	const row = `{"id":"s1","sprintNumber":1,"title":"Plan","state":"","startDate":"2026-12-10T00:00:00Z","endDate":"2026-12-17T00:00:00Z"}`
	const body = `{"data":{"getSprints":{"sprints":[` + row + `],"meta":{"total":2,"currentPage":2,"lastPage":2,"nextPage":null,"prevPage":1}}}}`
	for _, result := range []string{body, strings.Replace(body, `"currentPage":2`, `"currentPage":1`, 1)} {
		r := Reader{Endpoint: "https://qa.example/graphql", Client: doerFunc(func(context.Context, *http.Request) (*http.Response, error) {
			return response(http.StatusOK, result), nil
		})}
		p, err := r.SprintList(t.Context(), "team", ActivityPagination{"2", "1"})
		if result == body {
			if err != nil || len(p.Sprints) != 1 || p.Sprints[0].ID != "s1" {
				t.Fatal(p, err)
			}
		} else if !errors.Is(err, ErrInvalidResponse) {
			t.Fatal(err)
		}
	}
}
