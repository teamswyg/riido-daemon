# RIID-9499 목록 페이지 크기

개인 로그인에서 `sprint list`, `intake list`, `backlog sections`, `backlog list`, `work comments <ID> --team-id <ID>`는 `--limit 101`처럼 한 번에 100개를 넘는 목록도 요청할 수 있다. `--page`와 `--limit`은 양의 정수이며 페이지의 끝 위치는 32비트 정수 범위에 있어야 한다. 본문·댓글의 버전 기반 이어 읽기와 에이전트 커서는 기존 계약을 따른다.

예를 들어 `--page 2 --limit 101`은 102번째부터 202번째까지다. CLI는 동일한 팀과 필터로 서버에 최대 100개씩 요청하고 해당 구간만 합친다. 전체 건수나 항목이 일관되지 않으면 부분 결과를 성공으로 반환하지 않는다. JSON 응답의 페이지 번호와 다음·이전·마지막 페이지도 요청한 크기를 기준으로 표시한다. `backlog sections --flat true`는 전체 섹션 배열에서 직접 구간을 잘라 기존 `page`와 `total` 형식을 유지한다.

`work replies`는 원 댓글과 동일하게 작성자의 워크스페이스 프로필을 `workspaceAuthor`에 포함한다. 서버에서 확인할 수 없는 작성자 정보는 생략된다.
