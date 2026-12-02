#!/usr/bin/env bash
# The hosted fixture installs the PR's actual release archive and public entry
# point on a clean disposable systemd host. No OAuth principal or TPM is used.
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted && ${RUNNER_OS:-} == Linux && $(id -u) != 0 ]]
[[ ! -e /usr/libexec/riido-cli && ! -e /etc/systemd/system/riido-cli-custody.socket ]]
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
export GITHUB_WORKSPACE="$work" GITHUB_ENV="$work/package.env" GITHUB_EVENT_NAME=push GITHUB_REF_NAME=v0.0.0-ci GITHUB_REF=refs/heads/fixture
scripts/build-release-package.sh linux/amd64/tar
export RIIDO_INSTALL_FIXTURE="$work/dist/linux_amd64"
(cd "$RIIDO_INSTALL_FIXTURE" && sha256sum *.tar.gz > SHA256SUMS)
mkdir "$work/bin"
cat > "$work/bin/curl" <<'CURL'
#!/bin/sh
set -eu
[ "$1" = -fsSL ] && [ "$3" = -o ]
case "$2" in
  https://cdn.riido.io/releases/safe/ai-agent/*|https://cdn.riido.io/releases/staging-safe/ai-agent/*) ;;
  *) exit 1 ;;
esac
cp "$RIIDO_INSTALL_FIXTURE/${2##*/}" "$4"
CURL
chmod +x "$work/bin/curl"
export PATH="$work/bin:$PATH" RIIDO_DAEMON_LINUX_CUSTODY=system
export RIIDO_DAEMON_INSTALL_DIR="$work/production" RIIDO_DAEMON_CHANNEL=latest
sh scripts/install-riido-daemon.sh
[[ $(readlink -f "$work/production/riido") == /usr/libexec/riido-cli/riido ]]
[[ $(stat -c '%u:%a' /usr/libexec/riido-cli/riido) == 0:755 ]]
"$work/production/riido" --version | grep -F v0.0.0-ci
systemctl is-active riido-cli-custody.socket
systemctl is-enabled riido-cli-custody.socket
export RIIDO_DAEMON_INSTALL_DIR="$work/staging" RIIDO_DAEMON_LINK_DIR="$work/links" RIIDO_DAEMON_CHANNEL=staging
sh scripts/install-riido-daemon.sh
[[ $(readlink -f "$work/links/riido-staging") == /usr/libexec/riido-cli/staging/riido ]]
[[ $(cat /usr/libexec/riido-cli/staging/INSTALL_CHANNEL) == staging ]]
[[ ! -e /usr/libexec/riido-cli/INSTALL_CHANNEL ]]
for command in "$work/production/riido" "$work/links/riido-staging"; do "$command" --version | grep -F v0.0.0-ci; done
