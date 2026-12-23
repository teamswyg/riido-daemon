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
		{"members", &fields.AddMember, &fields.RemoveMember}, {"labels", &fields.AddLabel, &fields.RemoveLabel},
	} {
		var choices []string
		var targets []**string
		for _, dest := range []**string{group.add, group.remove} {
			if *dest != nil {
				choices = append(choices, **dest)
				targets = append(targets, dest)
			}
		}
		if len(choices) == 0 {
			continue
		}
		q := userapi.WorkOptionsRequest{Kind: group.kind, WorkspaceID: workspace, TeamID: team, Page: 1, Limit: 100}
		ids, err := resolveOptionIDs(ctx, reader, q, choices, nil)
		if err != nil {
			return err
		}
		for i, target := range targets {
			*target = &ids[i]
		}
	}
	return nil
}

func resolveOptionIDs(ctx context.Context, reader userapi.Reader, q userapi.WorkOptionsRequest, choices []string, aliases map[string]string) ([]string, error) {
	matches := make([]string, len(choices))
	for {
		page, err := reader.WorkOptions(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if aliases != nil && q.Kind == "members" {
				if err := registerMemberAlias(item, aliases); err != nil {
					return nil, err
				}
			}
			for i, choice := range choices {
				value, byID := strings.CutPrefix(choice, "id:")
				match := item.Name == strings.TrimPrefix(choice, "name:")
				if byID {
					match = item.ID == value
				}
				if !match {
					continue
				}
				if matches[i] != "" && matches[i] != item.ID {
					return nil, &WorkOptionError{q.Kind, "같은 이름이 여러 개입니다. 사용할 항목을 ID로 선택하세요."}
				}
				matches[i] = item.ID
			}
		}
		if page.NextPage == nil {
			break
		}
		q.Page = *page.NextPage
	}
	seen := map[string]bool{}
	for _, id := range matches {
		if id == "" {
			return nil, &WorkOptionError{q.Kind, "현재 팀에서 선택할 수 있는 항목을 찾지 못했습니다."}
		}
		if seen[id] {
			return nil, &WorkOptionError{q.Kind, "같은 항목을 중복 지정하거나 동시에 추가하고 제거할 수 없습니다."}
		}
		seen[id] = true
	}
	return matches, nil
}
