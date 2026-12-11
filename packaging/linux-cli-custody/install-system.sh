#!/bin/sh
# Run by the public installer from a private, reverified copy of the archive.
set -eu
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 022
[ "$(id -u)" = 0 ] || { echo 'System installation requires administrator privileges.' >&2; exit 1; }
case "$1" in
  staging) cli_dir=/usr/libexec/riido-cli/staging ;;
  latest) cli_dir=/usr/libexec/riido-cli ;;
  *) exit 2 ;;
esac
command -v systemctl >/dev/null
[ -d /run/systemd/system ] || { echo 'Linux system installation requires systemd.' >&2; exit 1; }
exec 9>/run/riido-cli-install.lock
flock -x 9

socket=riido-cli-custody.socket
journal=/var/lib/riido-cli-install.rollback
recovery_notice() {
  echo "이전 설치 복구를 확인해야 합니다. $journal 및 복구 파일을 보존하고 시스템 관리자에게 문의하세요." >&2
}
[ ! -e "$journal" ] && [ ! -L "$journal" ] || { recovery_notice; exit 1; }
# A masked or transitioning socket is an administrator decision, not an
# inactive socket we may enable. Never change it on an ambiguous probe.
enabled=$(systemctl is-enabled "$socket" 2>/dev/null || :)
active=$(systemctl is-active "$socket" || :)
case "$enabled" in
  enabled|disabled) ;;
  ''|not-found)
    [ ! -e "/etc/systemd/system/$socket" ] && [ ! -L "/etc/systemd/system/$socket" ] || exit 1
    enabled=not-found ;;
  *) echo "Cannot update $socket ($enabled)." >&2; exit 1 ;;
esac
case "$active" in
  active|inactive) ;;
  unknown) [ "$enabled" = not-found ] || exit 1; active=inactive ;;
  *) echo "Cannot update $socket ($active)." >&2; exit 1 ;;
esac

# All targets are fixed, whitespace-free paths. Keep private backups on the
# target filesystem, outside the caller's disposable extraction directory.
prepared=
replacing=
reloaded=no
enabling=no
starting=no
committed=no
finish() {
  status=$?
  trap - EXIT
  trap '' HUP INT TERM
  set +e
  failed=no
  if [ "$committed" != yes ]; then
    [ "$status" -ne 0 ] || status=1
    if [ "$starting" = yes ]; then
      systemctl stop "$socket" || failed=yes
      # A socket whose ExecStartPre failed can stay failed after stop. Only
      # reset the failure we introduced on a previously inactive socket.
      if systemctl is-failed --quiet "$socket"; then
        systemctl reset-failed "$socket" || failed=yes
      fi
      restored=$(systemctl is-active "$socket" || :)
      [ "$restored" = inactive ] || failed=yes
    fi
    if [ "$enabling" = yes ]; then
      systemctl disable "$socket" || failed=yes
      restored=$(systemctl is-enabled "$socket" 2>/dev/null || :)
      [ "$restored" = disabled ] || failed=yes
    fi
    for target in $replacing; do
      dir=$target.riido-install
      # A failed rename leaves new in place. Record the intent before mv
      # so a signal immediately after a successful rename also rolls back.
      [ ! -e "$dir/new" ] || continue
      if [ -f "$dir/old" ]; then
        ln "$dir/old" "$dir/restore" && mv -fT "$dir/restore" "$target" || failed=yes
      else
        rm -f "$target" || failed=yes
      fi
    done
    if [ "$reloaded" = yes ]; then
      systemctl daemon-reload || failed=yes
    fi
  fi
  if [ "$failed" = no ]; then
    for target in $prepared; do
      rm -rf "$target.riido-install" || failed=yes
    done
  fi
  if [ "$failed" != no ] || ! rm -rf "$journal"; then
    recovery_notice
    exit 1
  fi
  exit "$status"
}
mkdir -m 0700 "$journal"
trap finish EXIT
trap 'exit 1' HUP INT TERM
printf '%s\n' "channel=$1" "enabled=$enabled" "active=$active" > "$journal/state"

stage() {
  target=$3
  dir=$target.riido-install
  parent=${target%/*}
  [ -d "$parent" ] || install -d -m 0755 "$parent"
  if [ -L "$target" ] || { [ -e "$target" ] && [ ! -f "$target" ]; }; then
    echo "Refusing to replace non-regular target: $target" >&2
    exit 1
  fi
  mkdir -m 0700 "$dir"
  prepared="$target $prepared"
  printf '%s\n' "$target" >> "$journal/targets"
  if [ -f "$target" ]; then ln "$target" "$dir/old"; fi
  install -m "$1" "$2" "$dir/new"
}
stage 0755 linux-custody/riido-cli-custody /usr/libexec/riido-cli-custody
stage 0644 linux-custody/riido-cli-open-authorization /usr/libexec/riido-cli-open-authorization
stage 0644 linux-custody/io.riido.cli.custody.policy /usr/share/polkit-1/actions/io.riido.cli.custody.policy
stage 0644 linux-custody/riido-cli-custody.socket /etc/systemd/system/riido-cli-custody.socket
stage 0644 linux-custody/riido-cli-custody@.service /etc/systemd/system/riido-cli-custody@.service
if [ "$1" = staging ]; then
  printf 'staging\n' > INSTALL_CHANNEL
  stage 0644 INSTALL_CHANNEL "$cli_dir/INSTALL_CHANNEL"
fi
stage 0644 VERSION "$cli_dir/VERSION"
stage 0755 riido "$cli_dir/riido"

while IFS= read -r target; do
  replacing="$target $replacing"
  mv -fT "$target.riido-install/new" "$target"
done < "$journal/targets"
reloaded=yes
systemctl daemon-reload
if [ "$enabled" != enabled ]; then
  enabling=yes
  systemctl enable "$socket"
fi
if [ "$active" != active ]; then
  starting=yes
  systemctl start "$socket"
fi
systemctl is-enabled --quiet "$socket"
systemctl is-active --quiet "$socket"
committed=yes
