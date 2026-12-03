#!/usr/bin/env bash
set -euo pipefail

mode="${1:?mode is required}"

case "$mode" in
  checksum)
    cd dist
    assets=(riido-daemon_{darwin,linux}_{amd64,arm64}.tar.gz)
    case "${RIIDO_PUBLISH_WINDOWS:-true}" in
      true) assets+=(riido-daemon_windows_{amd64,arm64}.zip) ;;
      false)
        if compgen -G 'riido-daemon_windows_*' >/dev/null; then
          echo 'Unexpected Windows assets in macOS/Linux release' >&2; exit 1
        fi ;;
      *) echo 'Invalid RIIDO_PUBLISH_WINDOWS value' >&2; exit 1 ;;
    esac
    sha256sum "${assets[@]}" > SHA256SUMS
    ;;
  release)
    notes_file="$RUNNER_TEMP/riido-daemon-release-notes.md"
    cat > "$notes_file" <<EOF
riido-daemon ${GITHUB_REF_NAME} binary release.

Install on macOS/Linux:

\`\`\`bash
curl -fsSL https://raw.githubusercontent.com/teamswyg/riido-daemon/main/scripts/install-riido-daemon.sh | sh
\`\`\`

Desktop/MSIX consumers should download the matching GitHub Release asset into
app user data and launch it without requiring administrator privileges.
EOF
    if [ ! -f dist/riido-daemon_windows_amd64.zip ]; then
      cat > "$notes_file" <<NOTES
Riido CLI ${GITHUB_REF_NAME}은 macOS와 Linux의 x64·ARM64용으로 공개합니다. Windows용 새 버전은 조직 서명 후 추가할 예정입니다.

같은 로그인과 워크스페이스에서 승인한 댓글·세션 쓰기 권한을 다시 사용할 수 있습니다. 비대화형 호출에서 추가 인증이 필요하면 터미널로 안내합니다.

[설치, 로그인 및 사용법](https://github.com/teamswyg/riido-daemon/blob/${GITHUB_REF_NAME}/docs/cli/quickstart-ko.md)
NOTES
    fi
    # Signed macOS inputs are staged in a draft before the tag is pushed.
    # Never replace assets of an already published immutable release.
    [ "$(gh release view "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" --json isDraft --jq .isDraft)" = true ] || {
      echo 'Expected a prepared draft release' >&2; exit 1;
    }
    gh release upload "$GITHUB_REF_NAME" dist/* --repo "$GITHUB_REPOSITORY" --clobber
    gh release edit "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" \
      --title "riido-daemon $GITHUB_REF_NAME" --notes-file "$notes_file" --prerelease --draft=false
    ;;
  *)
    echo "unsupported publish mode: $mode" >&2
    exit 1
    ;;
esac
