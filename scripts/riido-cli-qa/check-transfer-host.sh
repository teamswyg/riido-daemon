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
# Match the separately distributed Riido Staging app and its Developer ID
# Application signer, including the Apple Developer ID intermediate.
publisher='=anchor apple generic and identifier "com.riido.staging.app" and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "3PVV8DQPL6"'
for app in "$old_app" "$new_app"; do
  if [ "$(app_field "$app" CFBundleIdentifier)" != com.riido.staging.app ]; then
    echo "STAGING_APP_REQUIRED" >&2
    exit 1
  fi
  if ! /usr/bin/codesign --verify --deep --strict -R "$publisher" "$app"; then
    echo "STAGING_PUBLISHER_REQUIRED" >&2
    exit 1
  fi
done
old_version=$(app_field "$old_app" CFBundleShortVersionString)
new_version=$(app_field "$new_app" CFBundleShortVersionString)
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
