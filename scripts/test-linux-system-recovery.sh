#!/usr/bin/env bash
# Exercise the real installer in an unprivileged, throwaway filesystem.
# Rewrite only the fixture copy. The shipped root script has no path overrides.
set -euo pipefail
installer=packaging/linux-cli-custody/install-system.sh
root="$(mktemp -d)"
trap '[[ -n "$root" && -f "$root/installer" ]] && rm -r -- "$root"' EXIT
sed -e 's|^PATH=.*|PATH="$PWD/bin:/usr/bin:/bin"|' \
    -e 's|/usr/libexec/|./usr/libexec/|g' -e 's|/usr/share/|./usr/share/|g' \
    -e 's|/etc/systemd/|./etc/systemd/|g' -e 's|/run/|./run/|g' \
    -e 's|/var/lib/|./var/lib/|g' "$installer" > "$root/installer"
cd "$root"
mkdir bin linux-custody run run/systemd run/systemd/system var var/lib
printf '#!/bin/sh\necho 0\n' >bin/id
printf '#!/bin/sh\nexit 0\n' >bin/flock
cat >bin/mv <<'SH'
#!/bin/sh
set -eu
[ "$1" = -fT ]
case "$2" in
  */new) n=$(($(cat count)+1)); echo "$n" >count
    if [ "$FAIL" = "rename$n" ]; then touch hit; exit 74; fi ;;
  */restore) if [ "$FAIL" = recovery ]; then touch hit; exit 75; fi ;;
esac
/bin/mv -f "$2" "$3"
if [ "$FAIL" = signal ] && [ "${2##*/}" = new ]; then touch hit; kill -TERM "$PPID"; fi
SH
cat >bin/systemctl <<'SH'
#!/bin/sh
set -eu
case "$1" in
 is-enabled) cat enabled; grep -qx enabled enabled ;;
 is-active) cat active; grep -qx active active ;;
 enable) echo enabled > enabled ;;
 disable) echo disabled > enabled ;;
 start) if [ "$FAIL" = start ]; then echo failed > active; else echo active > active; fi ;;
 stop) if ! grep -qx failed active; then echo inactive > active; fi ;;
 is-failed) grep -qx failed active ;;
 reset-failed) grep -qx failed active; echo inactive > active ;;
 daemon-reload) ;;
 *) exit 2 ;;
esac
if [ ! -f hit ] && { [ "$FAIL" = "$1" ] || { [ "$FAIL" = recovery ] && [ "$1" = daemon-reload ]; }; }; then
  touch hit; exit 73
fi
SH
chmod +x bin/*
shared=(usr/libexec/riido-cli-custody usr/libexec/riido-cli-open-authorization
  usr/share/polkit-1/actions/io.riido.cli.custody.policy
  etc/systemd/system/riido-cli-custody.socket etc/systemd/system/riido-cli-custody@.service)
journal=var/lib/riido-cli-install.rollback
files=("${shared[@]}" usr/libexec/riido-cli/{VERSION,riido} usr/libexec/riido-cli/staging/{INSTALL_CHANNEL,VERSION,riido})
package() {
  for file in "${shared[@]}"; do echo "$1-${file##*/}" >"linux-custody/${file##*/}"; done
  echo "$1" >VERSION
  echo "$1-cli" >riido
}
run() {
  if [[ -f hit ]]; then unlink hit; fi
  echo 0 >count
  FAIL="$1" /bin/sh installer "$2"
}
snapshot() {
  for file in "${files[@]}" enabled active; do
    if [ -f "$file" ]; then ls -ind "$file" | awk '{print $1, $2, $3, $4, $5}'; cat "$file"
    else echo "missing $file"; fi
  done
}
reject() {
  if run "$1" "$2"; then echo "unexpected success: $*" >&2; exit 1; fi
  [[ -f hit ]]
  snapshot >after
  diff -u before after
  [[ ! -e "$journal" && -z "$(find usr etc -name '*.riido-install' -print)" ]]
  echo "restored $*"
}
echo disabled >enabled
echo inactive >active
package first
snapshot >before
reject start latest
run none latest
package second
run none staging
[[ "$(cat usr/libexec/riido-cli/riido)" = first-cli && "$(cat usr/libexec/riido-cli/staging/riido)" = second-cli ]]
[[ "$(cat usr/libexec/riido-cli/staging/INSTALL_CHANNEL)" = staging && ! -e usr/libexec/riido-cli/INSTALL_CHANNEL ]]
package third
snapshot >before
for n in {1..8}; do reject "rename$n" staging; done
reject signal latest
reject daemon-reload latest
echo disabled >enabled
echo inactive >active
snapshot >before
reject enable staging
reject start latest
if run recovery staging; then exit 1; fi
[[ -f hit && -s "$journal/state" && -s "$journal/targets" ]]
backup=usr/libexec/riido-cli/staging/riido.riido-install/old
[[ "$(cat "$backup")" = second-cli ]]
if run none latest; then exit 1; fi
[[ "$(cat "$backup")" = second-cli && "$(cat count)" = 0 ]]
echo 'incomplete recovery preserved and further installation blocked'
