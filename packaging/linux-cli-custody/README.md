# Linux CLI 사용자 로그인

이 배포는 커널 6.5 이상인 systemd 기반 Linux 데스크톱, 소유 계층을 사용할 수 있는 TPM 2.0 장치(`/dev/tpmrm0`), TPM2 지원 `systemd-creds`, tpm2-tools, Python 3 PyGObject(Gio), system D-Bus, polkit 인증 에이전트, 브라우저를 열 수 있는 XDG Desktop Portal을 사용한다. 승인 창은 활성 로컬 사용자 세션에 열린다. CLI가 사용자 계정의 로그인을 처리하고, 시스템 서비스는 해당 사용자의 암호화된 자격과 TPM 키를 관리한다.

관리자가 공식 Linux 릴리스 아카이브의 SHA256SUMS를 대조한 다음 관리자 소유 디렉터리에 압축을 풀고, 그 안의 `linux-custody` 디렉터리에서 다음 파일을 설치한다.

```sh
sudo install -D -m 0755 ../riido /usr/libexec/riido-cli/riido
sudo install -D -m 0755 riido-cli-custody /usr/libexec/riido-cli-custody
sudo install -D -m 0644 riido-cli-open-authorization /usr/libexec/riido-cli-open-authorization
sudo install -D -m 0644 riido-cli-custody.socket /etc/systemd/system/riido-cli-custody.socket
sudo install -D -m 0644 riido-cli-custody@.service /etc/systemd/system/riido-cli-custody@.service
sudo install -D -m 0644 io.riido.cli.custody.policy /usr/share/polkit-1/actions/io.riido.cli.custody.policy
sudo systemctl daemon-reload
sudo systemctl enable --now riido-cli-custody.socket
```

개인 터미널에서 관리자가 설치한 `/usr/libexec/riido-cli/riido auth login --browser`를 실행한다. OS 확인과 브라우저 승인을 마친 뒤 `/usr/libexec/riido-cli/riido whoami`와 `/usr/libexec/riido-cli/riido workspace list`로 해당 계정의 조회를 확인한다. `riido auth logout`은 선택한 계정의 로그인 자격을 삭제한다. 설치 키는 기기 연결에 쓰이므로 유지된다.

배포 관리자는 이 바이너리를 시스템 PATH의 `riido` 이름으로 연결할 수 있다. 사용자 홈 디렉터리에 복사한 다른 실행파일 대신 관리자가 검증한 설치본을 사용한다.

서비스는 보호된 읽기·저장·서명마다 사용자의 OS 승인을 요청한다. TPM 초기화나 PCR 정책 변경으로 기존 자격을 열 수 없을 때 데이터 파일을 지우거나 덮어쓰지 말고 시스템 관리자에게 복구를 요청한다. 일반 계정 로그인, 기기 전환, 실제 TPM 및 배포판별 브라우저 수용은 각각 검증한다.
