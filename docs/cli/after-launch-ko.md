# 개인 CLI로 작업 관리하기

## RIID-9454, RIID-9455 조회

개인 로그인의 현재 접근 권한으로 조회합니다. 워크스페이스의 담당자 후보는 workspace-members, 가입 팀은 teams, 프로젝트에 참여할 팀 후보는 project-teams를 사용합니다. 팀 작업의 우선순위 조회에는 팀 ID가 필요합니다. 프로젝트와 목표는 팀을 생략하세요. 변경 이력의 날짜만 입력하면 UTC 기준으로 해당 날짜를 포함합니다.

```sh
riido work options workspace-members --workspace "$WS" --json
riido work options teams --workspace "$WS" --json
riido work options project-teams --workspace "$WS" --json
riido work priorities "$ID" --workspace "$WS" --team-id "$TEAM" --json
riido backlog get "$ID" --workspace "$WS" --team-id "$TEAM" --json
riido work changes --workspace "$WS" --team-id "$TEAM" --start-date 2026-12-01 --end-date 2026-12-20 --page 1 --limit 50 --order desc --json
```

## 미팅 일정과 상세 정보 (RIID-9457)

`meeting create`와 `meeting edit`은 `--description`, `--location`, `--online true|false`, `--all-day true|false`, `--color`, `--palette-id`를 받습니다. 편집 시 제목은 선택 사항입니다. `--clear-description`, `--clear-location`, `--clear-color`로 값을 비울 수 있습니다. 생략한 속성은 유지합니다. `meeting get`의 updatedAt을 확인한 후 실행하세요.

```sh
riido meeting edit "$ID" --workspace "$WS" --team-id "$TEAM" --expected-updated-at "$VERSION" --online false --location 회의실 --start "$START" --end "$END" --dry-run
```

## 백로그와 대기 (RIID-9455)

`work convert <ID> --to backlog|intake`는 작업 ID를 유지합니다. 백로그로 이동할 때만 `--section-id`를 선택할 수 있습니다. `intake review-unlink <ID> --review-id <UUID>`는 지정한 현재 검토와의 연결만 해제합니다. 백로그 라벨을 추가하거나 뺄 때는 `--add-label-ids`와 `--remove-label-ids`에 쉼표로 구분한 ID를 전달하세요. `--label-ids`는 전체를 교체합니다.

```sh
riido work convert "$ID" --workspace "$WS" --team-id "$TEAM" --to backlog --section-id "$SECTION" --dry-run
riido backlog update "$ID" --workspace "$WS" --team-id "$TEAM" --attributes '{"startDate":"2026-12-21","estimate":3}' --dry-run
riido intake update "$ID" --workspace "$WS" --team-id "$TEAM" --attributes '{"urgent":"high","endDate":null}' --dry-run
```

## 추가 속성 (RIID-9455, RIID-9456)

`--attributes`는 다음 키를 가진 JSON 객체를 받습니다. ID 목록은 문자열 배열로 입력합니다. 날짜는 YYYY-MM-DD 또는 RFC3339를 사용합니다. 수정 시 생략한 필드는 유지하고, 해제 가능한 필드에 null을 지정하면 값을 지웁니다. 본문 변경은 해당 문서의 버전을 확인하세요.

- `backlog create` — content body editorTemplateId memberIds labelIds importances urgents endDate
- `backlog update` — description startDate expectedStartingDate endDate estimate importance urgent assigneeId backlogOrder
- `backlog convert` — componentType parentId
- `intake create` — body endDate assigneeId memberIds editorTemplateId
- `intake update` — startDate endDate estimate importance urgent assigneeId
- `intake approve` — title content endDate memberIds parentId componentType
- `project create` — body content startDate endDate memberIds labelIds teamIds leadMemberId editorTemplateId
- `project update` — teamIds leadMemberId memberIds labelIds
- `milestone create` — body content endDate memberIds labelIds editorTemplateId
- `milestone update` — memberIds labelIds

## 항목 삭제와 복구 (RIID-9456)

`work trash`는 하위 작업도 휴지통에 보냅니다. `project trash`는 프로젝트와 연결된 하위 항목까지 영향을 줍니다. 목표는 서버 정책상 **영구 삭제**되고 작업과의 연결도 해제됩니다. `milestone delete`와 `project trash` 실행 시 `--ack-milestone-deletion`이 필요합니다. 미리보기를 검토한 후 `--confirm --idempotency-key <KEY>`로 실행하세요. 일반 작업의 기존 `work delete`는 휴지통에서 영구 삭제할 때만 쓰세요.

```sh
riido work trash "$ID" --workspace "$WS" --team-id "$TEAM" --dry-run
riido project edit "$PROJECT" --workspace "$WS" --expected-updated-at "$VERSION" --attributes '{"teamIds":["TEAM-ID"],"leadMemberId":"MEMBER-ID"}' --dry-run
riido project trash "$PROJECT" --workspace "$WS" --expected-updated-at "$VERSION" --dry-run
riido milestone delete "$MILESTONE" --workspace "$WS" --expected-updated-at "$VERSION" --dry-run
```
