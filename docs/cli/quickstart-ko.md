# Riido CLI 사용 가이드

## 1. 운영 CLI 설치

개인 터미널 로그인은 Apple Silicon Mac 또는 T2 칩이 있는 Intel Mac에서 사용할 수 있습니다. Windows와 Linux에서는 아래의 웹 에이전트 사용법을 참고하세요.

```sh
curl -fsSL https://raw.githubusercontent.com/teamswyg/riido-daemon/main/scripts/install-riido-daemon.sh | RIIDO_DAEMON_CHANNEL=latest sh
riido --version
```

설치 마지막에 PATH 설정이 표시되면 안내된 명령을 실행하고 새 터미널을 여세요. 설치 스크립트로 이미 설치했다면 `riido update --check --channel latest`로 확인하고 `riido update --channel latest`로 업데이트하세요. 운영 명령은 `riido`, QA 명령은 `riido-staging`입니다.

## 2. 로그인하고 내 워크스페이스 찾기

```sh
riido config set profile production
riido auth login --browser
riido whoami
riido workspace list
```

Mac에서 요청한 OS 확인을 완료하고 브라우저에서 평소 사용하는 Riido 계정과 권한을 확인한 뒤 승인하세요. 터미널에서 로그인이 끝날 때까지 기다리세요. `whoami`에 내 계정이, `workspace list`에 웹에서 쓰는 워크스페이스 이름과 ID가 보이는지 확인하세요. 목록이 비어 있으면 웹에서 같은 계정의 가입 상태를 확인하세요.

## 3. 내가 볼 수 있는 작업 검색

다음 예시에서 따옴표 안의 값을 바꿔 실행하세요. 첫 값은 방금 확인한 워크스페이스 ID, 두 번째 값은 웹에서 볼 수 있는 작업의 제목이나 키입니다.

```sh
WORKSPACE_ID='내 워크스페이스 ID'
riido work search --workspace "$WORKSPACE_ID" --query '내 작업의 제목이나 키'
```

검색 결과에서 종류가 `component`이고 찾던 작업 제목이 표시된 줄의 `id`와 `team`을 복사하세요. 새 워크스페이스에 작업이 하나도 없으면 빈 결과가 정상입니다. 웹에 작업이 생긴 뒤 다시 실행하세요.

```sh
WORK_ID='검색 결과의 작업 id'
TEAM_ID='같은 줄의 team'
riido work get "$WORK_ID" --team-id "$TEAM_ID"
riido work comments "$WORK_ID" --team-id "$TEAM_ID"
riido work activity "$WORK_ID" --team-id "$TEAM_ID"
```

작업 키가 없는 프로젝트나 목표는 워크스페이스 ID와 같은 조회 버전을 검색·상세 양쪽에 사용하세요.

```sh
riido work search --workspace "$WORKSPACE_ID" --locator-version 2 --query '내 프로젝트나 목표의 제목'
riido work get '검색 결과의 id' --workspace "$WORKSPACE_ID" --locator-version 2
```

## 4. 미팅과 연결 자료 읽기

```sh
riido context get --work "$WORK_ID" --team-id "$TEAM_ID"
riido meeting list --work "$WORK_ID" --team-id "$TEAM_ID"
riido resource list --work "$WORK_ID" --team-id "$TEAM_ID"
riido repo list --work "$WORK_ID" --team-id "$TEAM_ID"
```

연결된 미팅이 있을 때 `riido meeting get '미팅 ID' --team-id '미팅 소유 팀 ID'`로 본문과 보드를 읽을 수 있습니다. 작업 자료 목록에는 Riido에 저장된 링크와 첨부·Figma 참조가, 저장소 목록에는 연결된 저장소·PR 정보가 나옵니다. 스크립트용 출력은 `--json`을 붙이세요. 검색 결과에 다음 커서가 있으면 같은 검색 조건으로 `--cursor`에 그 값을 넣어 이어 읽으세요.

## 5. 웹에서 에이전트에게 요청

에이전트가 참여한 작업의 댓글에서 에이전트를 멘션해 “이 작업 본문에 연결된 작업과 연관 미팅을 읽고 결정 사항을 정리해 줘”라고 요청하세요. 팀원의 터미널 로그인이 필요하지 않습니다. 에이전트는 실행에서 허용한 자료를 한 단계까지 조회합니다. 명시적으로 언급된 작업과 직접 연결된 작업·미팅 각 5개, 하위 작업 10개, 상위 작업·목표·프로젝트 각 1개가 우선 범위입니다. 답글의 ‘조회한 자료’를 펼쳐 실제 출처를 확인하세요.

## 문제가 생기면

- 명령을 찾을 수 없으면 `"$HOME/.riido/bin/riido" --version`을 확인하고 설치 시 안내한 PATH 설정을 적용하세요.
- `AUTH_REQUIRED`이면 `riido config get profile`과 로그인 계정을 확인하세요. 해당 프로필에서 새 로그인이 필요한 경우에만 브라우저 승인을 다시 진행하세요.
- 특정 작업만 보이지 않으면 같은 계정으로 웹에서 해당 작업을 여세요. API 연결은 `riido doctor --check-api`로 확인합니다.
- 지원을 요청할 때는 명령 이름, CLI 버전, 오류 코드와 요청 ID를 알려주세요. 비밀번호·토큰·작업 본문은 제외하세요.
