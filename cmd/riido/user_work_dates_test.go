package main

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkCalendarDatesMatchWeb(t *testing.T) {
	local, err := time.LoadLocation("Local")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want map[string]any
	}{
		{"default local timezone", []string{"update", "T-1", "--end-date", "2026-12-12"}, map[string]any{"endDate": time.Date(2026, 12, 12, 0, 0, 0, 0, local).UTC().Format("2006-01-02T15:04:05.000Z")}},
		{"Seoul create", []string{"create", "--title", "dates", "--timezone", "Asia/Seoul", "--start-date", "2026-12-10"}, map[string]any{"title": "dates", "startDate": "2026-12-09T15:00:00.000Z"}},
		{"Los Angeles spring", []string{"update", "T-1", "--start-date", "2026-03-08", "--end-date", "2026-03-09", "--timezone", "America/Los_Angeles"}, map[string]any{"startDate": "2026-03-08T08:00:00.000Z", "endDate": "2026-03-09T07:00:00.000Z"}},
		{"Los Angeles fall", []string{"update", "T-1", "--start-date", "2026-11-01", "--end-date", "2026-11-02", "--timezone", "America/Los_Angeles"}, map[string]any{"startDate": "2026-11-01T07:00:00.000Z", "endDate": "2026-11-02T08:00:00.000Z"}},
		{"midnight gap", []string{"update", "T-1", "--start-date", "2018-11-04", "--timezone", "America/Sao_Paulo"}, map[string]any{"startDate": "2018-11-04T03:00:00.000Z"}},
		{"end and clear start", []string{"update", "T-1", "--end-date", "2028-02-29", "--timezone", "UTC", "--clear-start-date"}, map[string]any{"endDate": "2028-02-29T00:00:00.000Z", "clearStartDate": true}},
		{"clear end", []string{"update", "T-1", "--clear-end-date"}, map[string]any{"clearEndDate": true}},
		{"clear both", []string{"update", "T-1", "--clear-start-date", "--clear-end-date"}, map[string]any{"clearEndDate": true, "clearStartDate": true}},
		{"invalid date", []string{"update", "T-1", "--start-date", "2026-02-29"}, nil},
		{"missing local day", []string{"update", "T-1", "--start-date", "2011-12-30", "--timezone", "Pacific/Apia"}, nil},
		{"unknown zone", []string{"update", "T-1", "--start-date", "2026-12-10", "--timezone", "Bad/Name"}, nil},
		{"date and clear", []string{"update", "T-1", "--start-date", "2026-12-10", "--clear-start-date"}, nil},
		{"reverse range", []string{"update", "T-1", "--start-date", "2026-12-10", "--end-date", "2026-12-09"}, nil},
		{"date and label use separate consent", []string{"update", "T-1", "--add-label", "date", "--start-date", "2026-12-10"}, nil},
		{"duplicate date", []string{"update", "T-1", "--start-date", "2026-12-10", "--start-date", "2026-12-11"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newContextHarness(t, nil)
			args := append(slices.Clone(tc.args), "--workspace", "w", "--team-id", "t", "--json", "--dry-run")
			err := runWork(h.io, args)
			if tc.want == nil {
				if err == nil || !strings.Contains(h.stdout.String()+h.stderr.String(), "USAGE") {
					t.Fatal("expected input error")
				}
				return
			}
			var got struct {
				Data struct{ Changes map[string]any }
			}
			if err != nil || json.Unmarshal(h.stdout.Bytes(), &got) != nil || !maps.Equal(got.Data.Changes, tc.want) {
				t.Fatalf("expected %v, got %s (%v)", tc.want, h.stdout.String(), err)
			}
		})
	}
}
