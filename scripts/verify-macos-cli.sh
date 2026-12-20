#!/usr/bin/env bash
# Never execute the downloaded input. Only normalize private copies.
set -euo pipefail
signed="${1:?signed executable required}"
rebuilt="${2:?local build required}"
[[ -f "$signed" && ! -L "$signed" && -f "$rebuilt" && ! -L "$rebuilt" ]] || exit 1
/usr/bin/codesign --verify --strict -R='anchor apple generic and identifier "io.riido.cli" and certificate leaf[subject.OU] = "3PVV8DQPL6" and certificate leaf[field.1.2.840.113635.100.6.1.13] exists' "$signed"
/usr/bin/codesign -dvv "$signed" 2>&1 | grep 'flags=.*(runtime)' >/dev/null
work="$(mktemp -d "${TMPDIR:-/tmp}/riido-compare.XXXXXX")"
trap 'rm -rf "$work"' EXIT
cp "$signed" "$work/a"
cp "$rebuilt" "$work/b"
for executable in "$work/a" "$work/b"; do
  if /usr/bin/codesign -d "$executable" >/dev/null 2>&1; then
    /usr/bin/codesign --remove-signature "$executable"
  fi
  /usr/bin/codesign --force --sign - --identifier io.riido.cli --timestamp=none "$executable"
done
cmp "$work/a" "$work/b" || { echo 'Signed CLI differs from tag build' >&2; exit 1; }
