#!/usr/bin/env bash
set -euo pipefail

mode="${1:-verify}"
evidence_out=""
[ "${2:-}" = "-evidence-out" ] && evidence_out="${3:?evidence path is required}"
dist="${RIIDO_CDN_DIST_DIR:-dist}"
bucket="${RIIDO_CDN_BUCKET:-riido-production}"
prefix="${RIIDO_CDN_PREFIX:-releases/safe/ai-agent}"
distribution="${RIIDO_CLOUDFRONT_DISTRIBUTION_ID:-EWFLNFS69DNTL}"
dry_run="${RIIDO_CDN_DRY_RUN:-false}"
assets="riido-daemon_darwin_arm64.tar.gz riido-daemon_darwin_amd64.tar.gz riido-daemon_linux_arm64.tar.gz riido-daemon_linux_amd64.tar.gz riido-daemon_windows_amd64.zip riido-daemon_windows_arm64.zip SHA256SUMS"

# The checksum manifest belongs to this release tag, including historical replays.
phased=false
if [[ -n ${RIIDO_RELEASE_TAG:-} && ! -e "$dist/riido-daemon_windows_amd64.zip" && ! -e "$dist/riido-daemon_windows_arm64.zip" && -f "$dist/SHA256SUMS" ]] &&
   ! grep -Eq 'riido-daemon_windows_' "$dist/SHA256SUMS"; then
  phased=true
  assets="riido-daemon_darwin_arm64.tar.gz riido-daemon_darwin_amd64.tar.gz riido-daemon_linux_arm64.tar.gz riido-daemon_linux_amd64.tar.gz SHA256SUMS"
fi

fail() { echo "$*" >&2; exit 1; }

sha256_value() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
    return
  fi
  shasum -a 256 "$1" | awk '{print $1}'
}

check_asset() {
  asset="$1"
  path="$(cd "$dist" && pwd)/$asset"
  [ -f "$path" ] || fail "missing CDN asset: $path"
  [ "$asset" = "SHA256SUMS" ] && return
  expected="$(awk -v a="$asset" '$2 == a {print $1}' "$dist/SHA256SUMS")"
  [ -n "$expected" ] || fail "missing checksum for $asset"
  [ "$(sha256_value "$path")" = "$expected" ] || fail "checksum mismatch for $asset"
  case "$asset" in
    *.tar.gz)
      version="$(tar -xOzf "$path" ./VERSION 2>/dev/null || tar -xOzf "$path" VERSION)"
      ;;
    *.zip)
      command -v unzip >/dev/null 2>&1 || fail "unzip is required to verify $asset"
      version="$(unzip -p "$path" VERSION)"
      ;;
    *)
      fail "unsupported CDN asset format: $asset"
      ;;
  esac
  [ -n "$version" ] || fail "missing VERSION in $asset"
  if [ -n "${RIIDO_RELEASE_TAG:-}" ] && [ "$version" != "$RIIDO_RELEASE_TAG" ]; then
    fail "$asset VERSION=$version does not match RIIDO_RELEASE_TAG=$RIIDO_RELEASE_TAG"
  fi
  case "$asset" in
    riido-daemon_darwin_*.tar.gz)
      arch="${asset#riido-daemon_darwin_}"
      arch="${arch%.tar.gz}"
      repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
      (cd "$repo_root" && go run ./tools/clihelperpackage -archive "$path" -version "$version" -arch "$arch" -require-helper)
      ;;
  esac
}

verify_assets() {
  for asset in $assets; do
    check_asset "$asset"
  done
}

publish_assets() (
  local manifest="$dist/SHA256SUMS"
  if [[ "$phased" == true ]]; then
    # Keep the checksums of the Windows packages still served by this CDN.
    local previous merged arch windows_hash
    previous=$(mktemp)
    merged=$(mktemp)
    trap 'rm -f "$previous" "$merged"' EXIT
    aws s3 cp "s3://$bucket/$prefix/SHA256SUMS" "$previous"
    cp "$manifest" "$merged"
    for arch in amd64 arm64; do
      windows_hash=$(awk -v name="riido-daemon_windows_${arch}.zip" '$2 == name { print $1 }' "$previous")
      [[ "$windows_hash" =~ ^[0-9a-f]{64}$ ]] || fail "Missing or invalid previous Windows checksum for $arch"
      if awk -v name="riido-daemon_windows_${arch}.zip" '$2 == name {found=1} END {exit !found}' "$manifest"; then
        fail "Unexpected Windows checksum in phased release"
      fi
      printf '%s  riido-daemon_windows_%s.zip\n' "$windows_hash" "$arch" >> "$merged"
    done
    manifest="$merged"
  fi
  for asset in $assets; do
    local source="$dist/$asset"
    [[ "$asset" != SHA256SUMS ]] || source="$manifest"
    if [ "$dry_run" = "true" ]; then
      aws s3 cp "$source" "s3://$bucket/$prefix/$asset" \
        --cache-control no-cache --dryrun
      continue
    fi
    aws s3 cp "$source" "s3://$bucket/$prefix/$asset" \
      --cache-control no-cache
  done
  if [ "$dry_run" != "true" ] && [ -n "$distribution" ]; then
    aws cloudfront create-invalidation \
      --distribution-id "$distribution" \
      --paths "/$prefix/*"
  fi
)

write_evidence() {
  [ -z "$evidence_out" ] && return
  mkdir -p "$(dirname "$evidence_out")"
  printf '{"schema_version":"riido-cdn-latest-ai-agent.v1","status":"verified","mode":"%s","release_tag":"%s","bucket":"%s","prefix":"%s","dry_run":"%s"}\n' \
    "$mode" "${RIIDO_RELEASE_TAG:-}" "$bucket" "$prefix" "$dry_run" > "$evidence_out"
}

case "$mode" in
  verify) verify_assets ;;
  sync) verify_assets; publish_assets ;;
  *) fail "unsupported mode: $mode" ;;
esac
write_evidence
