# CLI 목록과 팀 옵션

RIID-9584, RIID-9585, RIID-9586, RIID-9595, RIID-9596

- work browse --type hierarchy --team-id TEAM --workspace WORKSPACE --view full --json 은 허용된 팀 목록의 전체 행과 meta를 보존한다. compact에서는 원문과 내부 메타데이터를 제외하고 참여자와 라벨 요약을 제공한다. page_info의 complete는 마지막 페이지 여부다. 다음 페이지 정보가 없으면 null이며, 다음 페이지가 명시적으로 null인 경우에만 true가 된다. 알려진 digest가 일치하면 항목을 다시 반환하지 않는다.
- work options teams --workspace WORKSPACE --json 의 workOptions.items에 memberCount와 activeMemberCount를 추가한다. 전체 및 활성 인원은 같은 디렉터리에서 계산한다. 상태가 없으면 활성 여부를 추측하지 않는다.
- work options --kinds statuses,labels,members,priorities --workspace WORKSPACE --team-id TEAM --view full --json 에서 data.counts는 요청한 종류별 원본 개수다. data.labels는 type과 label 또는 labelGroup을 담은 현재 페이지다. 그룹 안의 라벨은 현재 조회한 항목으로 제한된다. 평탄한 workOptions 항목도 유지된다. 원본 개수는 그룹을 한 항목으로 센다.
