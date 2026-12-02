#!/bin/sh
# Run by the public installer from its private, reverified copy of an archive.
set -eu
[ "$(id -u)" = 0 ] || { echo 'System installation requires administrator privileges.' >&2; exit 1; }
case "$1" in
  staging) cli_dir=/usr/libexec/riido-cli/staging ;;
  latest) cli_dir=/usr/libexec/riido-cli ;;
  *) exit 2 ;;
esac
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 022
command -v systemctl >/dev/null
[ -d /run/systemd/system ] || { echo 'Linux system installation requires systemd.' >&2; exit 1; }
exec 9>/run/riido-cli-install.lock
flock -x 9
# Install each verified regular file with a root-owned temporary sibling so
# running processes retain their image while subsequent starts see the upgrade.
put() {
  [ -d "$(dirname "$3")" ] || install -d -m 0755 "$(dirname "$3")"
  staged="$(mktemp "$3.XXXXXXXX")"
  install -m "$1" "$2" "$staged"
  mv -fT "$staged" "$3"
}
put 0755 linux-custody/riido-cli-custody /usr/libexec/riido-cli-custody
put 0644 linux-custody/riido-cli-open-authorization /usr/libexec/riido-cli-open-authorization
put 0644 linux-custody/io.riido.cli.custody.policy /usr/share/polkit-1/actions/io.riido.cli.custody.policy
put 0644 linux-custody/riido-cli-custody.socket /etc/systemd/system/riido-cli-custody.socket
put 0644 linux-custody/riido-cli-custody@.service /etc/systemd/system/riido-cli-custody@.service
systemctl daemon-reload
systemctl enable --now riido-cli-custody.socket
if [ "$1" = staging ]; then
  printf 'staging\n' > INSTALL_CHANNEL
  put 0644 INSTALL_CHANNEL "$cli_dir/INSTALL_CHANNEL"
fi
put 0644 VERSION "$cli_dir/VERSION"
put 0755 riido "$cli_dir/riido"
