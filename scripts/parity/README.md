# 공개 API·MCP와 CLI의 계약 비교

공개된 서버 리비전과 CLI 후보를 같은 시점에 대조한다. Python 3.11 이상과 Go가 필요하다. 로그인과 네트워크 요청은 없다.

```sh
go build -o /tmp/riido-contract ./cmd/riido
python3 -B -m unittest discover -s scripts/parity
python3 -B scripts/parity/check.py --cli /tmp/riido-contract --server ../riido-monolith-service --mcp ../riido-mcp-server
```

CI는 저장소의 기준표를 사용해 명령의 사용자 모드와 지원 상태, 도움말 옵션, JSON 태그 변화를 검사한다. 별도 저장소 경로를 전달하면 공개 명세에서 등록된 경로의 매개변수·요청·응답과 참조 스키마를 펼쳐 비교한다. MCP는 도구 목록과 인수 정의, 함수 서명, 반환문과 선택 필드의 변화를 비교한다. Python AST를 사용하므로 기준 갱신 시 Python 버전도 확인한다.

변경이 감지되면 경로별 대응 명령과 테스트를 검토하고 해당 기준만 갱신한다. 자동 갱신은 하지 않는다. 공개 명세 밖의 동적 응답이나 헬퍼가 런타임에 조립한 값은 별도 검증이 필요하다. Go 경계값 테스트와 staging 저장·재조회로 권한, 누락, 빈 값과 재시도 동작을 검증한다.
