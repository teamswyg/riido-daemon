#!/usr/bin/env bash
# The hosted fixture installs the PR's actual release archive and public entry
# point on a clean disposable systemd host. No OAuth principal or TPM is used.
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted && ${RUNNER_OS:-} == Linux && $(id -u) != 0 ]]
[[ ! -e /usr/libexec/riido-cli && ! -e /etc/systemd/system/riido-cli-custody.socket ]]
bash scripts/test-linux-system-recovery.sh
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

# Exercise rollback through the public entry point, with real systemd and
# root-owned files. Use only this disposable runner's own fixture socket.
socket=riido-cli-custody.socket
sudo systemctl disable --now "$socket"
installed=(
  /usr/libexec/riido-cli/{riido,VERSION,staging/{riido,VERSION,INSTALL_CHANNEL}}
  /usr/libexec/riido-cli-{custody,open-authorization}
  /usr/share/polkit-1/actions/io.riido.cli.custody.policy
  /etc/systemd/system/{riido-cli-custody.socket,riido-cli-custody@.service}
)
sha256sum "${installed[@]}" > "$work/installed.sums"
stat -c '%n %i %u %g %a' "${installed[@]}" > "$work/installed.meta"
good=$RIIDO_INSTALL_FIXTURE
mkdir "$work/bad" "$work/unpacked"
asset=riido-daemon_linux_amd64.tar.gz
tar -xzf "$good/$asset" -C "$work/unpacked"
printf 'v0.0.0-failed\n' > "$work/unpacked/VERSION"
[[ ! -e /run/riido-cli-install-test-started ]]
sed -i '/^\[Socket\]$/a ExecStartPre=/usr/bin/touch /run/riido-cli-install-test-started\nExecStartPre=/bin/false' "$work/unpacked/linux-custody/$socket"
tar -czf "$work/bad/$asset" -C "$work/unpacked" .
(cd "$work/bad" && sha256sum "$asset" > SHA256SUMS)
if RIIDO_INSTALL_FIXTURE="$work/bad" sh scripts/install-riido-daemon.sh; then
  echo 'Expected the fixture socket to fail during startup.' >&2
  exit 1
fi
[[ -f /run/riido-cli-install-test-started ]]
sha256sum -c "$work/installed.sums"
stat -c '%n %i %u %g %a' "${installed[@]}" | diff -u "$work/installed.meta" -
active="$(systemctl is-active "$socket" || :)"
enabled="$(systemctl is-enabled "$socket" || :)"
echo "Socket after failed installation: $active, $enabled"
[[ "$active" = inactive ]]
[[ "$enabled" = disabled ]]
[[ ! -e /var/lib/riido-cli-install.rollback ]]
sh scripts/install-riido-daemon.sh
systemctl is-active "$socket"
systemctl is-enabled "$socket"
for command in "$work/production/riido" "$work/links/riido-staging"; do "$command" --version | grep -F v0.0.0-ci; done
