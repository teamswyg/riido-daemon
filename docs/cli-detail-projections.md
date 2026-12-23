# CLI 조회 응답

이 문서는 로그인한 사용자의 JSON 출력에 적용됩니다.

- `work search`는 현재 페이지에 검색어와 같은 `key` 또는 `keyNumber`가 둘 이상이면 `data.search.exact_key_matches`와 `data.search.ambiguity_note`를 제공합니다. 한 행의 두 값이 모두 일치해도 한 번만 셉니다. 선택 전에 ID와 팀을 확인하세요. 다음 커서와 검색 미완료 경고는 그대로 유지됩니다.
- `document get --representation readonly_markdown`의 `readonly_content`는 기존 `content`와 같은 읽기 전용 마크다운입니다. `editable`은 false입니다. `source_html_chars`는 변환 전 HTML의 유니코드 코드 포인트 수입니다. 이전 서버에서 길이를 제공하지 않으면 필드를 생략합니다. `edit_note`에 따라 편집 전에 HTML 본문과 리비전을 다시 읽으세요.
- `meeting get`에서 기존 본문과 제공자 HTML이 모두 존재하고 바이트 단위로 동일하면 `data.meeting.document.content_same_as_HTMLContent`가 true입니다. 본문을 생략했거나 불완전한 응답에는 이 표시가 없습니다. `details.deletedAt`은 현재 접근 가능한 미팅에서 null입니다. 이전 서버에서는 지원되지 않는 두 필드를 요청에서 제외합니다.
- `work comments`와 `work replies`의 `author.type`은 팀 참여자라면 `teamMember`, 워크스페이스 참여자라면 `workspaceMember`입니다. 작성자를 확인할 수 없으면 유형을 추가하지 않습니다. 상세 보기에서는 기존 `workspaceAuthor`와 팀 프로필을 유지합니다. 기본 댓글 조회의 `meta.limit`는 요청한 페이지 크기이고, 답글 조회의 `parentCommentId`는 요청한 부모 댓글 ID입니다.
