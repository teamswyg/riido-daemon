# 작업 템플릿의 상대 마감일과 참여자

작업 또는 하위 작업 템플릿을 수정할 때는 `riido work update`의 `--attributes`에 JSON 객체를 전달한다. 작업 ID, 워크스페이스 ID, 팀 ID는 해당 템플릿의 값으로 바꾼다.

```sh
riido work update <TASK-ID> --workspace <WORKSPACE-ID> --team-id <TEAM-ID> --attributes '{"dueOffsetDays":5,"templateParticipantPreset":"applying_member","templateParticipantIds":["<TEAM-MEMBER-ID>"]}' --dry-run --json
riido work get <TASK-ID> --workspace <WORKSPACE-ID> --team-id <TEAM-ID> --locator-version 2 --view full --json
```

미리보기에서 대상과 속성을 확인한 뒤 저장하려면 `--dry-run` 대신 요청마다 새 `--idempotency-key`를 지정한다. 같은 요청의 재시도에는 원래 키와 값을 그대로 쓴다. 원본을 다시 읽으면 `data.work`에 다음 값들이 표시된다.

- `dueOffsetDays`는 템플릿 적용일로부터 0~999일이다. 0은 적용 당일이며 null로 해제한다.
- `templateParticipantPreset`은 프로젝트 생성자 `project_creator`, 적용자 `applying_member` 또는 동적 참여자 없음(null)이다.
- `templateParticipantIds`는 고정 참여자의 팀 멤버 ID 배열이다. 동적 참여자 옵션과 고정 목록은 함께 지정한다. 두 값을 모두 해제하려면 `{"templateParticipantPreset":null,"templateParticipantIds":[]}`을 보낸다.

지정하지 않은 설정은 유지한다. 별도 본문·일반 참여자·라벨·우선순위 변경은 분리한다. 기존 범위와 변경 시각 검증 후 동일 트랜잭션에서 속성을 반영한다. 참여자 변경은 작업 관리 권한, 마감일 간격은 일정 변경 권한이 필요하다. 일반 작업과 다른 팀의 참여자, 중복 ID, 알 수 없는 필드는 거절한다. 이전 버전 클라이언트의 요청과 재실행 키는 유지된다.
