# 백로그, 대기, 미팅 변경 결과

개인 CLI에서 저장한 변경은 `--json` 응답의 `data`에서 확인할 수 있습니다. 기존 ID와 중복 방지 키는 그대로 유지됩니다. 미리보기에는 저장 결과가 없습니다.

- `backlog section-rename`, `backlog section-move`, `backlog update`, `intake update`, `meeting edit`의 `updated_fields`는 서버가 수락한 입력 필드를 이름순으로 표시합니다. 명시적인 해제, 빈 목록, false도 포함합니다. 이전 값과 동일한 입력도 표시될 수 있습니다. 섹션, 백로그, 대기의 수정 결과에는 대상 ID와 서버의 `status_code`도 표시됩니다.
- `backlog create`와 `backlog convert`의 `url`은 해당 환경의 백로그 또는 전환된 작업을 엽니다. 워크스페이스, 팀 경로와 공식 서버를 확인할 수 있을 때만 링크를 제공합니다.
- `work convert`는 원본 `component_id`, `stage`, `backlogId` 또는 `intakeId`, 저장 당시의 `title`을 제공합니다.
- `backlog update --remove-label-ids … --add-label-ids …`는 쉼표로 나눈 ID를 받아 제거 후 추가 순서로 `results`에 `action`, `label_id`, `success`, `changed`를 표시합니다. 실제 추가와 제거에는 저장 결과의 `status_code`도 표시합니다. 연결되지 않은 라벨의 제거는 해당 항목에 `success: false`와 오류를 표시하며 다른 항목이 저장될 수 있으므로 `results`를 확인하세요. 257개 이상도 입력할 수 있습니다. 같은 ID를 반복하거나 추가와 제거에 동시에 넣을 수 없습니다. 변경은 하나의 트랜잭션으로 처리하며 저장이 확인되지 않으면 성공 목록을 출력하지 않습니다.
- `intake review-unlink`는 기존 항목과 검토 이력을 보존합니다. `review_unlinked`는 해당 연결을 해제했으면 1, 같은 검토가 이미 해제됐으면 0입니다. `review_id`, `intake_id`, `team_id`, `item_preserved`도 확인할 수 있습니다. 다른 항목의 검토나 현재 검토와 충돌하는 요청은 거부됩니다.

전환과 검토 해제는 같은 입력과 같은 중복 방지 키로 재시도하면 처음 저장한 결과를 돌려줍니다. 구버전 서버나 과거 저장 건에서 부가 정보를 확인할 수 없으면 기존 성공 ID와 `planningDataWarning`을 확인하세요. 링크와 저장 당시 값은 추측해서 채우지 않습니다.
