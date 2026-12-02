#!/bin/sh
set -eu

if [ "$#" -ne 3 ] || [ "$(uname -s)" != Darwin ]; then
  echo "Usage on macOS: check-transfer-host.sh QA_USER OLD_STAGING_APP NEW_STAGING_APP" >&2
  exit 2
fi
qa_user=$1
old_app=$2
new_app=$3
app_field() {
  /usr/libexec/PlistBuddy -c "Print $2" "$1/Contents/Info.plist"
}
for app in "$old_app" "$new_app"; do
  /usr/bin/codesign --verify --deep --strict "$app"
done
old_id=$(app_field "$old_app" CFBundleIdentifier)
new_id=$(app_field "$new_app" CFBundleIdentifier)
old_version=$(app_field "$old_app" CFBundleShortVersionString)
new_version=$(app_field "$new_app" CFBundleShortVersionString)
if [ "$old_id" != "$new_id" ]; then
  echo "APP_ID_MISMATCH" >&2
  exit 1
fi
case "$old_id" in
  *staging*) ;;
  *) echo "STAGING_APP_REQUIRED" >&2; exit 1 ;;
esac
if ! awk -v old="$old_version" -v new="$new_version" 'BEGIN {
  if (old !~ /^[0-9]+([.][0-9]+)*$/ || new !~ /^[0-9]+([.][0-9]+)*$/) exit 1
  n = split(old, a, "[.]"); m = split(new, b, "[.]")
  for (i = 1; i <= n || i <= m; i++) {
    if (a[i]+0 != b[i]+0) exit !(a[i]+0 < b[i]+0)
  }
  exit 1
}'; then
  echo "UPGRADE_VERSION_REQUIRED" >&2
  exit 1
fi
echo "Verified staged apps $old_version -> $new_version"
if [ "$(id -un)" != "$qa_user" ] || [ "$(stat -f '%Su' /dev/console)" != "$qa_user" ]; then
  echo "ISOLATED_QA_CONSOLE_REQUIRED" >&2
  exit 1
fi
echo "QA_CONSOLE_READY"
