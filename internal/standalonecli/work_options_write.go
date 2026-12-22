package standalonecli

import (
	"context"
	"strings"

	"github.com/teamswyg/riido-daemon/internal/userapi"
	"github.com/teamswyg/riido-daemon/internal/userauth"
)

type WorkOptionError struct{ Kind, message string }

func (e *WorkOptionError) Error() string { return e.message }

func resolveWorkSelections(ctx context.Context, reader userapi.Reader, workspace, team string, fields *userauth.WorkFields) error {
	for _, group := range []struct {
		kind        string
		add, remove **string
	}{
		{"members", &fields.AddMember, &fields.RemoveMember},
		{"labels", &fields.AddLabel, &fields.RemoveLabel},
	} {
		if *group.add == nil && *group.remove == nil {
			continue
		}
		choices := []*string{*group.add, *group.remove}
		var matches [2]string
		q := userapi.WorkOptionsRequest{Kind: group.kind, WorkspaceID: workspace, TeamID: team, Page: 1, Limit: 100}
		for {
			page, err := reader.WorkOptions(ctx, q)
			if err != nil {
				return err
			}
			for _, item := range page.Items {
				for i, choice := range choices {
					if choice == nil {
						continue
					}
					value, byID := strings.CutPrefix(*choice, "id:")
					match := item.Name == strings.TrimPrefix(*choice, "name:")
					if byID {
						match = item.ID == value
					}
					if !match {
						continue
					}
					if matches[i] != "" && matches[i] != item.ID {
						return &WorkOptionError{group.kind, "같은 이름이 여러 개입니다. 사용할 항목을 ID로 선택하세요."}
					}
					matches[i] = item.ID
				}
			}
			if page.NextPage == nil {
				break
			}
			q.Page = *page.NextPage
		}
		for i, dest := range []**string{group.add, group.remove} {
			if *dest == nil {
				continue
			}
			if matches[i] == "" {
				return &WorkOptionError{group.kind, "현재 팀에서 선택할 수 있는 항목을 찾지 못했습니다."}
			}
			*dest = &matches[i]
		}
		if matches[0] != "" && matches[0] == matches[1] {
			return &WorkOptionError{group.kind, "같은 항목을 동시에 추가하고 제거할 수 없습니다."}
		}
	}
	return nil
}
