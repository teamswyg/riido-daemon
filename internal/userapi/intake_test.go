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
				Options struct{ Page, Limit, Closed string }
			}
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		v := body.Variables
		if v.Team != "team-one" || v.Options.Page != "2" || v.Options.Limit != "1" || v.Options.Closed != "true" {
			t.Fatalf("wrong request variables: %+v", v)
		}
		return response(http.StatusOK, `{"data":{"getIntakes":{"intakes":[`+intakeRow+`],"meta":{"total":2,"currentPage":2,"lastPage":2,"nextPage":null,"prevPage":1}}}}`), nil
	})}
	got, err := r.IntakeList(t.Context(), "team-one", ActivityPagination{"2", "1"}, true)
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
		if page, err := r.IntakeList(t.Context(), "team-one", ActivityPagination{"1", "20"}, false); page != nil || !errors.Is(err, ErrInvalidResponse) {
			t.Fatalf("malformed list returned: %v, %v", page, err)
		}
	}
	r := relationReader(`{"data":{"getIntake":{"id":"req-1","title":"검토","status":"open","createdAt":"yesterday","updatedAt":"today","estimate":0}}}`)
	item, err := r.IntakeGet(t.Context(), "team-one", "req-1")
	if err != nil || item.Estimate == nil || *item.Estimate != 0 || item.Urgent != nil {
		t.Fatalf("detail: %v, %v", item, err)
	}
	if item, err := r.IntakeGet(t.Context(), "team-one", "req-2"); item != nil || !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("different item returned: %v, %v", item, err)
	}
}
