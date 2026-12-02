# Linux CLI 사용자 로그인

이 배포는 커널 6.5 이상인 systemd 기반 Linux 데스크톱, 소유 계층을 사용할 수 있는 TPM 2.0 장치(`/dev/tpmrm0`), TPM2 지원 `systemd-creds`, tpm2-tools, Python 3 PyGObject(Gio), system D-Bus, polkit 인증 에이전트, 브라우저를 열 수 있는 XDG Desktop Portal을 사용한다. 승인 창은 활성 로컬 사용자 세션에 열린다. CLI가 사용자 계정의 로그인을 처리하고, 시스템 서비스는 해당 사용자의 암호화된 자격과 TPM 키를 관리한다.

일반 사용자로 공식 설치 스크립트를 실행한다. systemd와 TPM 리소스 관리자 장치가 있으면 관리자 승인을 요청해 검증한 CLI, 서비스, 소켓, polkit 정책을 설치한다. 사용자의 명령은 관리자 소유 실행 파일에 연결된다.

```sh
curl -fsSL https://raw.githubusercontent.com/teamswyg/riido-daemon/main/scripts/install-riido-daemon.sh | RIIDO_DAEMON_CHANNEL=latest sh
riido auth login --browser
riido whoami
riido workspace list
```

staging을 사용하려면 설치 명령에서 `RIIDO_DAEMON_CHANNEL=staging`을 지정하고 `riido-staging`을 실행한다. 운영 실행 파일은 `/usr/libexec/riido-cli/riido`, staging 실행 파일은 `/usr/libexec/riido-cli/staging/riido`에 설치한다. 두 배포는 버전 1 시스템 서비스를 함께 사용한다. 업그레이드할 때 같은 채널의 설치 스크립트를 다시 실행한다.

TPM이 없는 호스트에서는 사용자 전용 CLI를 설치한다. 시스템 관리자는 설치 명령에 `RIIDO_DAEMON_LINUX_CUSTODY=system`을 지정해 장치를 사용할 준비가 되기 전에 서비스를 설치할 수 있다. `RIIDO_DAEMON_LINUX_CUSTODY=user`를 지정하면 시스템 파일 설치를 생략한다. `riido auth logout`은 선택한 계정의 로그인 자격을 삭제하고 기기 연결 키를 유지한다.

서비스는 보호된 읽기·저장·서명마다 사용자의 OS 승인을 요청한다. TPM 초기화나 PCR 정책 변경으로 기존 자격을 열 수 없을 때 데이터 파일을 지우거나 덮어쓰지 말고 시스템 관리자에게 복구를 요청한다. 일반 계정 로그인, 기기 전환, 실제 TPM 및 배포판별 브라우저 수용은 각각 검증한다.
