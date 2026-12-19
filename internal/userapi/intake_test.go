package userapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const intakeRow = `{"id":"req-1","title":"권한 검토","status":"rejected","createdAt":"2026-12-09"}`

func TestIntakeClosedPageSendsServerPagination(t *testing.T) {
	r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, request *http.Request) (*http.Response, error) {
		var body struct {
			Variables struct {
				Team    string
				Options struct {
					Page, Limit, Closed string
					Urgents, LabelIDs   []string
				}
			}
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		v := body.Variables
		if v.Team != "team-one" || v.Options.Page != "2" || v.Options.Limit != "1" || v.Options.Closed != "true" || strings.Join(v.Options.Urgents, ",") != "high" || strings.Join(v.Options.LabelIDs, ",") != "a,b" {
			t.Fatalf("wrong request variables: %+v", v)
		}
		return response(http.StatusOK, `{"data":{"getIntakes":{"intakes":[`+intakeRow+`],"meta":{"total":2,"currentPage":2,"lastPage":2,"nextPage":null,"prevPage":1}}}}`), nil
	})}
	got, err := r.IntakeList(t.Context(), "team-one", ActivityPagination{"2", "1"}, true, IntakeFilters{Urgents: []string{"high"}, LabelIDs: []string{"a", "b"}})
	if err != nil || len(got.Intakes) != 1 || got.Intakes[0].Status != "rejected" {
		t.Fatalf("closed intake: %v, %v", got, err)
	}
}

func TestIntakeRejectsMalformedResults(t *testing.T) {
	for _, tc := range []struct{ rows, meta string }{
		{"null", activityMetaFixture},
		{"[]", activityMetaFixture},
		{"[" + intakeRow + "," + intakeRow + "]", strings.Replace(activityMetaFixture, `"total":1`, `"total":2`, 1)},
	} {
		r := relationReader(`{"data":{"getIntakes":{"intakes":` + tc.rows + `,"meta":` + tc.meta + `}}}`)
		if page, err := r.IntakeList(t.Context(), "team-one", ActivityPagination{"1", "20"}, false, IntakeFilters{}); page != nil || !errors.Is(err, ErrInvalidResponse) {
			t.Fatalf("malformed list returned: %v, %v", page, err)
		}
	}
	r := relationReader(`{"data":{"getIntake":{"id":"req-1","title":"검토","status":"open","createdAt":"yesterday","updatedAt":"today","estimate":0}}}`)
	item, err := r.IntakeGet(t.Context(), "team-one", "req-1", false)
	if err != nil || item.Estimate == nil || *item.Estimate != 0 || item.Urgent != nil {
		t.Fatalf("detail: %v, %v", item, err)
	}
	if item, err := r.IntakeGet(t.Context(), "team-one", "req-2", false); item != nil || !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("different item returned: %v, %v", item, err)
	}
}

func TestIntakeBodyIsExplicitAndPreservesContent(t *testing.T) {
	const data = `{"data":{"getIntake":{"id":"req-1","title":"검토","status":"open","createdAt":"yesterday","updatedAt":"today","document":{"id":"doc-1","content":"<p>검토 요청</p>"}}}}`
	for _, include := range []bool{false, true} {
		r := Reader{Endpoint: "https://api.example/graphql", Client: doerFunc(func(_ context.Context, req *http.Request) (*http.Response, error) {
			var query struct{ Variables struct{ Body *bool } }
			if err := json.NewDecoder(req.Body).Decode(&query); err != nil || query.Variables.Body == nil || *query.Variables.Body != include {
				t.Fatalf("body selection: %v, %v", query, err)
			}
			return response(http.StatusOK, data), nil
		})}
		item, err := r.IntakeGet(t.Context(), "team-one", "req-1", include)
		if !include {
			if item != nil || !errors.Is(err, ErrInvalidResponse) {
				t.Fatal("unexpected unrequested document")
			}
			continue
		}
		if err != nil || item.Document == nil || *item.Document.Content != "<p>검토 요청</p>" {
			t.Fatal("lost request body", err)
		}
	}
}
