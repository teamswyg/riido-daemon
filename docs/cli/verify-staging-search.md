# Staging CLI 제목·키 검색 확인

별도로 로그인한 staging CLI와 해당 테스트 작업을 웹에서 볼 수 있는 계정을 사용한다. 검색어 두 개와 동일한 작업 ID를 전달한다. 워크스페이스·제목·작업 ID를 입력으로 받으므로 다른 테스트 작업에도 쓸 수 있다.

```sh
python3 scripts/riido-cli-qa/verify_staging_search.py --cli riido-staging \
  --workspace '테스트 워크스페이스 ID' --work-id '기대 작업 ID' \
  --key '테스트 작업 키' --title '테스트 작업 제목'
```

검사기는 staging 프로필로 제목과 키 각각의 첫 CLI 페이지를 조회하고 자료 ID와 일치 필드를 검증한다. 출력에는 검사 이름, 소요 시간, 종료 상태만 남긴다. OS의 사용자 확인이 필요한 자격은 별도 로그인된 터미널에서 먼저 확인한다. 웹 검색 결과와 CLI 검색 결과는 각각 기록한다.
