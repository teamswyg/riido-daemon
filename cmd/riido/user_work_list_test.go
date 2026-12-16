package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/teamswyg/riido-daemon/internal/userapi"

	"github.com/teamswyg/riido-daemon/internal/contextcli"
	"github.com/teamswyg/riido-daemon/internal/standalonecli"
)

func TestTeamWorkListReadsOnePageForTheSelectedUserAndFilters(t *testing.T) {
	for _, sub := range []string{"list", "mine"} {
		t.Run(sub, func(t *testing.T) {
			h := newContextHarness(t, nil)
			calls := 0
			svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body struct{ Variables map[string]any }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				v := body.Variables
				if v["teamId"] != "team-one" || v["workspaceId"] != "workspace-one" || v["mine"] != (sub == "mine") || v["labelId"] != "label-one" || v["statusId"] != "status-one" || v["memberId"] != "member-one" || v["limit"] != float64(1) {
					t.Fatalf("unexpected variables %v", v)
				}
				fmt.Fprint(w, `{"data":{"getCLIWorkList":{"workspaceId":"workspace-one","teamId":"team-one","items":[{"id":"work-one","key":"RD-22","title":"테스트","componentType":"task","statusId":"status-one","statusName":"진행 중"}],"nextCursor":null}}}`)
			})
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
			err := runWork(h.io, []string{sub, "--workspace", "workspace-one", "--team-id", "team-one", "--status-id", "status-one", "--member-id", "member-one", "--label-id", "label-one", "--limit", "1"})
			if err != nil || calls != 1 || h.stdout.String() != "RD-22  테스트\n" {
				t.Fatalf("%q, %d calls, err %v", h.stdout.String(), calls, err)
			}
		})
	}
}

func TestWorkListProjectDatesAndSortedContinuation(t *testing.T) {
	const first = "2026-03-08T08:00:00Z"
	const last = "2026-03-09T06:59:59.999999Z"
	stamp, err := time.Parse(time.RFC3339, first)
	if err != nil {
		t.Fatal(err)
	}
	prefix := "work-list.v2." + strings.Repeat("C", 43) + "."
	cursor := prefix + strconv.FormatInt(stamp.UnixMicro(), 10) + ".z"
	for _, jsonMode := range []bool{false, true} {
		h := newContextHarness(t, nil)
		count := 0
		svc := commentService(t, func(w http.ResponseWriter, r *http.Request) {
			count++
			var request struct {
				Query     string
				Variables map[string]any
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			v := request.Variables
			if !strings.Contains(request.Query, "dueBefore:$dueBefore") || v["projectId"] != "p" || v["mine"] != true ||
				v["dueFrom"] != first || v["dueBefore"] != "2026-03-09T07:00:00Z" || v["sort"] != "due-asc" {
				t.Fatal(v)
			}
			id, date, next := "z", first, any(cursor)
			if count == 2 {
				if v["cursor"] != cursor {
					t.Fatal(v)
				}
				id, date, next = "a", last, nil
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"getCLIWorkList": map[string]any{
				"workspaceId": "ws", "teamId": "team", "items": []map[string]any{{"id": id, "key": id, "title": "달력", "componentType": "task", "endDate": date}}, "nextCursor": next,
			}}})
		})
		h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) { return svc, nil }
		args := strings.Fields("mine --workspace ws --team-id team --project-id p --due-from 2026-03-08 --due-through 2026-03-08 --timezone America/Los_Angeles --sort due-asc --limit 1")
		if jsonMode {
			args = append(args, "--json")
		}
		for n, id := range []string{"z", "a"} {
			if n == 1 {
				args = append(args, "--cursor", cursor)
			}
			h.stdout.Reset()
			if err := runWork(h.io, args); err != nil {
				t.Fatal(err, h.stderr)
			}
			if jsonMode {
				var out struct {
					Data struct {
						WorkList struct {
							Items []struct{ ID, EndDate string }
						}
					}
				}
				if err := json.Unmarshal(h.stdout.Bytes(), &out); err != nil || len(out.Data.WorkList.Items) != 1 || out.Data.WorkList.Items[0].ID != id || out.Data.WorkList.Items[0].EndDate == "" {
					t.Fatal(h.stdout)
				}
			} else if !strings.Contains(h.stdout.String(), id+"  달력  마감 2026-03-08") {
				t.Fatal(h.stdout)
			}
		}
		if count != 2 {
			t.Fatalf("sent %d requests", count)
		}
	}
}

func TestWorkListInvalidCalendarOptions(t *testing.T) {
	for _, options := range []string{"--due-from 2026-02-30", "--due-from 2026-03-09 --due-through 2026-03-08", "--sort unknown", "--timezone Asia/Seoul", "--due-through 2011-12-30 --timezone Pacific/Apia", "--project-id a/b", "--start-from 2026-01-01 --timezone Unknown/Place"} {
		t.Run(options, func(t *testing.T) {
			h := newContextHarness(t, nil)
			h.io.userSession = func(contextcli.Args) (*standalonecli.Service, error) {
				t.Fatal("opened session before validation")
				return nil, nil
			}
			if err := runWork(h.io, strings.Fields("list --team-id team --workspace ws "+options)); exitCodeOf(t, err) != 2 {
				t.Fatal(h.stderr)
			}
		})
	}
}

func TestWorkListCalendarBoundaries(t *testing.T) {
	for _, tc := range []struct{ day, zone, from, before string }{
		{"2026-11-01", "America/Los_Angeles", "2026-11-01T07:00:00Z", "2026-11-02T08:00:00Z"},
		{"2011-12-29", "Pacific/Apia", "2011-12-29T10:00:00Z", "2011-12-30T10:00:00Z"},
		{"2026-12-11", "Asia/Seoul", "2026-12-10T15:00:00Z", "2026-12-11T15:00:00Z"},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			h := newContextHarness(t, nil)
			args, e := h.io.parseArgs([]string{"--start-from", tc.day, "--start-through", tc.day, "--timezone", tc.zone}, contextcli.ArgSpec{Values: []string{"--start-from", "--start-through", "--timezone"}})
			if e != nil {
				t.Fatal(e)
			}
			var request userapi.TeamWorkListRequest
			_, err := parseWorkListDates(args, &request)
			if err != nil || request.StartFrom != tc.from || request.StartBefore != tc.before {
				t.Fatal(request, err)
			}
		})
	}
}
