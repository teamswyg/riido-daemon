#!/bin/sh
set -eu

repo="${RIIDO_DAEMON_REPO:-teamswyg/riido-daemon}"
version="${RIIDO_DAEMON_VERSION:-latest}"
channel="${RIIDO_DAEMON_CHANNEL:-}"
cdn_base="${RIIDO_DAEMON_CDN_BASE:-https://cdn.riido.io/releases}"
install_dir="${RIIDO_DAEMON_INSTALL_DIR:-}"
link_dir="${RIIDO_DAEMON_LINK_DIR:-$HOME/.riido-staging/bin}"
# production keeps `riido` in $HOME/.riido/bin. The staging test channel lives
# beside it as `riido-staging` (RIID-6036): package files under
# $HOME/.riido-staging/libexec, a marker so the same binary uses staging
# defaults, and only the riido-staging link on PATH.
command_name="riido"
path_dir=""
channel_marker="INSTALL_CHANNEL"
helper_bundle="RiidoCLIAuthHelper.app"
helper_manifest="CLI_AUTH_HELPER.json"
linux_system_cli=""
fail() { printf '%s\n' "$*" >&2; exit 1; }
need() {
  command -v "$1" >/dev/null 2>&1 || fail "$1 is required"
}
detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux) echo "linux" ;;
    *) fail "unsupported OS: $(uname -s)" ;;
  esac
}
detect_arch() {
  case "$(uname -m)" in
    x86_64 | amd64) echo "amd64" ;;
    arm64 | aarch64) echo "arm64" ;;
    *) fail "unsupported arch: $(uname -m)" ;;
  esac
}
checksum_value() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
    return
  fi
  need shasum
  shasum -a 256 "$1" | awk '{print $1}'
}
sha256_check() {
  file="$1"
  sums="$2"
  asset_name="$(basename "$file")"
  expected="$(grep "  $asset_name\$" "$sums" | awk '{print $1}')"
  [ -n "$expected" ] || fail "checksum for $asset_name is missing"
  [ "$(checksum_value "$file")" = "$expected" ] || fail "checksum mismatch for $asset_name"
}
resolve_version() {
  if [ "$version" != "latest" ]; then
    echo "$version"
    return
  fi
  latest="$(curl -fsSL -H "Accept: application/vnd.github+json" \
    "https://api.github.com/repos/$repo/releases?per_page=1" |
    sed -n 's/^[[:space:]]*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' |
    head -n 1)"
  [ -n "$latest" ] || fail "could not resolve latest riido-daemon release for $repo"
  echo "$latest"
}
# A channel install reads the same verified assets the desktop app uses from
# the CDN instead of GitHub release tags. The legacy latest/staging CDN paths
# are frozen; the active feeds are safe and staging-safe.
cdn_prefix() {
  case "$1" in
    staging) echo "staging-safe" ;;
    latest) echo "safe" ;;
  esac
}
check_channel() {
  case "$channel" in
    "") return ;;
    staging | latest) ;;
    *) fail "RIIDO_DAEMON_CHANNEL must be staging or latest" ;;
  esac
  [ "$version" = "latest" ] || fail "RIIDO_DAEMON_VERSION cannot be combined with RIIDO_DAEMON_CHANNEL"
  case "$cdn_base" in
    https://*) ;;
    *) fail "RIIDO_DAEMON_CDN_BASE must use https" ;;
  esac
}
# The macOS auth helper ships as a pair: the signed bundle and its manifest.
check_helper_pair() {
  if [ -e "$1/$helper_bundle" ] || [ -e "$1/$helper_manifest" ]; then
    [ -d "$1/$helper_bundle" ] && [ -f "$1/$helper_manifest" ] || fail "package has an incomplete $helper_bundle"
  fi
}
copy_tree() {
  if command -v ditto >/dev/null 2>&1; then
    ditto "$1" "$2"
  else
    cp -R "$1" "$2"
  fi
}
# Keep the previous user package on this filesystem until every replacement
# succeeds. The macOS updater uses the same exclusive directory.
install_lock=""
replacing=""
cleanup() {
  result=$?
  trap - EXIT HUP INT TERM
  rm -rf "$tmp_dir" || echo "설치 임시 폴더 정리 실패" >&2
  [ -n "$install_lock" ] || exit "$result"
  if [ "$result" != 0 ]; then
    failed=""
    for name in $replacing; do
      case "$name" in
        riido) rm -f "$install_dir/riido" || failed=yes ;;
        "$helper_bundle") rm -rf "$install_dir/$helper_bundle" || failed=yes ;;
        *) rm -f "$install_dir/$name" || failed=yes ;;
      esac
    done
    for name in riido VERSION "$helper_bundle" "$helper_manifest" "$channel_marker"; do
      if [ -e "$install_lock/$name" ] || [ -L "$install_lock/$name" ]; then
        mv "$install_lock/$name" "$install_dir/$name" || failed=yes
      fi
    done
    if [ -n "$failed" ]; then
      echo "이전 설치 파일을 복구하지 못했습니다. $install_lock 폴더를 보존하고 지원팀에 문의하세요." >&2
      exit "$result"
    fi
  fi
  rm -rf "$install_lock"
  exit "$result"
}

install_user_package() {
  src="$tmp_dir/package"
  mkdir -m 700 "$install_dir/.riido-install.lock" || fail "다른 설치가 진행 중이거나 복구가 필요합니다. .riido-install.lock 폴더를 보존하세요."
  install_lock="$install_dir/.riido-install.lock"
  for file in riido VERSION "$helper_manifest" "$channel_marker"; do
    if [ -d "$install_dir/$file" ] && [ ! -L "$install_dir/$file" ]; then
      fail "설치 파일 위치에 폴더가 있습니다. $install_dir/$file"
    fi
  done
  for name in VERSION "$helper_bundle" "$helper_manifest" "$channel_marker" riido; do
    if [ -e "$install_dir/$name" ] || [ -L "$install_dir/$name" ]; then
      mv "$install_dir/$name" "$install_lock/$name"
    fi
    replacing="$name $replacing"
  done
  if [ -f "$src/VERSION" ]; then
    cp "$src/VERSION" "$install_dir/VERSION"
  fi
  if [ -d "$src/$helper_bundle" ]; then
    copy_tree "$src/$helper_bundle" "$install_dir/$helper_bundle"
    cp "$src/$helper_manifest" "$install_dir/$helper_manifest"
  fi
  write_channel_marker
  install -m 0755 "$src/riido" "$install_dir/riido"
}
install_linux_custody() {
  mode="${RIIDO_DAEMON_LINUX_CUSTODY:-auto}"
  case "$mode" in
    auto) [ -d /run/systemd/system ] && [ -c /dev/tpmrm0 ] || return 0 ;;
    user) return 0 ;;
    system) ;;
    *) fail "RIIDO_DAEMON_LINUX_CUSTODY must be auto, system or user" ;;
  esac
  if [ ! -d "$tmp_dir/package/linux-custody" ]; then
    [ "$mode" != system ] || fail "this release has no Linux custody package"
    return 0
  fi
  as_root=""
  if [ "$(id -u)" != 0 ]; then
    need sudo
    as_root=sudo
  fi
  echo "Linux 개인 로그인을 위해 시스템에 CLI와 인증 서비스를 설치합니다."
  # Copy before rechecking: a privileged process never executes files out of the
  # user-writable extraction directory. Read only the required archive members.
  $as_root /bin/sh -eu -c '
    PATH=/usr/sbin:/usr/bin:/sbin:/bin
    export PATH
    umask 077
    work="$(mktemp -d /var/tmp/riido-cli.XXXXXXXX)"
    trap "rm -rf -- $work" EXIT
    cp -- "$1" "$work/package.tar.gz"
    cd "$work"
    printf "%s  package.tar.gz\n" "$2" | sha256sum -c --status
    mkdir linux-custody
    for member in riido VERSION linux-custody/riido-cli-custody linux-custody/riido-cli-open-authorization linux-custody/riido-cli-custody.socket linux-custody/riido-cli-custody@.service linux-custody/io.riido.cli.custody.policy linux-custody/install-system.sh; do
      tar -xOzf package.tar.gz "./$member" > "$member"
      test -s "$member"
    done
    /bin/sh linux-custody/install-system.sh "$3"
  ' sh "$tmp_dir/$asset" "$expected" "${channel:-latest}"
  linux_system_cli=/usr/libexec/riido-cli/riido
  [ "$channel" != staging ] || linux_system_cli=/usr/libexec/riido-cli/staging/riido
}
profile_file() {
  case "$(basename "${SHELL:-sh}")" in
    zsh) echo "$HOME/.zshrc" ;;
    bash)
      if [ "$(uname -s)" = Darwin ]; then echo "$HOME/.bash_profile"; else echo "$HOME/.bashrc"; fi
      ;;
    fish) echo "$HOME/.config/fish/config.fish" ;;
    *) echo "$HOME/.profile" ;;
  esac
}
# cmd/riido/doctor_path_setup.go shows the same PATH command.
print_next_steps() {
  next_title="다음 단계:"
  case ":${PATH:-}:" in
    *":$path_dir:"*)
      found="$(command -v "$command_name" 2>/dev/null || true)"
      if [ -n "$found" ] && [ "$found" != "$path_dir/$command_name" ]; then
        echo ""
        echo "주의: 터미널에서 먼저 찾는 ${command_name}는 $found 입니다."
        echo "  PATH에서 $path_dir 를 앞쪽으로 옮기거나 오래된 파일을 지우세요."
      fi
      ;;
    *)
      rc="$(profile_file)"
      echo ""
      echo "먼저 아래 명령을 실행해야 ${command_name}를 쓸 수 있어요:"
      case "$rc" in
        *config.fish) echo "  fish_add_path $path_dir" ;;
        *) echo "  echo 'export PATH=\"$path_dir:\$PATH\"' >> $rc && . $rc" ;;
      esac
      next_title="그다음 같은 터미널에서 실행하세요:"
      ;;
  esac
  echo ""
  echo "$next_title"
  echo "  $command_name doctor       설치 상태 확인"
  if [ -d "$install_dir/$helper_bundle" ] || [ -n "$linux_system_cli" ]; then
    echo "  $command_name auth login   브라우저로 로그인"
  fi
  echo "  $command_name help         자주 쓰는 명령 보기"
  if [ "$channel" = staging ]; then
    echo ""
    echo "staging 테스트용 CLI입니다. production은 riido, staging은 $command_name 로 따로 실행됩니다."
  fi
}
# Point the staging command at the installed binary; production has no link.
link_staging_command() {
  [ "$channel" = staging ] || return 0
  mkdir -p "$link_dir"
  if [ -L "$link_dir/$command_name" ] && [ "$(readlink "$link_dir/$command_name")" = "$install_dir/riido" ]; then
    return 0
  fi
  if [ ! -e "$link_dir/$command_name" ] && [ ! -L "$link_dir/$command_name" ]; then
    ln -s "$install_dir/riido" "$link_dir/$command_name"
    return 0
  fi
  link_stage="$(mktemp -d "$link_dir/.riido-link.XXXXXXXX")"
  ln -s "$install_dir/riido" "$link_stage/$command_name"
  if [ "$os" = darwin ]; then
    mv -fh "$link_stage/$command_name" "$link_dir/$command_name"
  else
    mv -fT "$link_stage/$command_name" "$link_dir/$command_name"
  fi
  rmdir "$link_stage"
}
write_channel_marker() {
  if [ "$channel" = staging ]; then
    printf 'staging\n' > "$install_dir/$channel_marker"
  else
    rm -f "$install_dir/$channel_marker"
  fi
}
main() {
  need curl
  need install
  need tar
  check_channel
  if [ "$channel" = staging ]; then
    command_name="riido-staging"
    install_dir="${install_dir:-$HOME/.riido-staging/libexec}"
    path_dir="$link_dir"
  else
    install_dir="${install_dir:-$HOME/.riido/bin}"
    path_dir="$install_dir"
  fi
  os="$(detect_os)"
  arch="$(detect_arch)"
  asset="riido-daemon_${os}_${arch}.tar.gz"
  if [ -n "$channel" ]; then
    base_url="$cdn_base/$(cdn_prefix "$channel")/ai-agent"
  else
    resolved_version="$(resolve_version)"
    base_url="https://github.com/$repo/releases/download/$resolved_version"
  fi
  tmp_dir="$(mktemp -d)"
  trap cleanup EXIT
  trap 'exit 1' HUP INT TERM
  curl -fsSL "$base_url/$asset" -o "$tmp_dir/$asset"
  curl -fsSL "$base_url/SHA256SUMS" -o "$tmp_dir/SHA256SUMS"
  sha256_check "$tmp_dir/$asset" "$tmp_dir/SHA256SUMS"
  mkdir -p "$tmp_dir/package"
  tar -xzf "$tmp_dir/$asset" -C "$tmp_dir/package"
  [ -f "$tmp_dir/package/riido" ] || fail "package is missing riido"
  check_helper_pair "$tmp_dir/package"
  if [ -n "$channel" ]; then
    [ -f "$tmp_dir/package/VERSION" ] || fail "channel package is missing VERSION"
    resolved_version="$(head -n 1 "$tmp_dir/package/VERSION")"
  fi
  mkdir -p "$install_dir"
  # The staging link must name the real directory even for a relative override.
  install_dir="$(cd "$install_dir" && pwd)"
  if [ "$os" = linux ]; then
    install_linux_custody
  fi
  if [ -n "$linux_system_cli" ]; then
    if [ "$install_dir/riido" != "$linux_system_cli" ]; then
      link_stage="$(mktemp -d "$install_dir/.riido-link.XXXXXXXX")"
      ln -s "$linux_system_cli" "$link_stage/riido"
      mv -fT "$link_stage/riido" "$install_dir/riido"
      rmdir "$link_stage"
    fi
  else
    install_user_package
    if [ "$os" = linux ] && [ -d "$tmp_dir/package/linux-custody" ]; then
      echo "사용자 전용 설치입니다. 개인 로그인 설치에는 systemd와 TPM 2.0이 필요합니다."
    fi
  fi
  link_staging_command
  if [ -n "$install_lock" ]; then
    completed_lock="$install_lock"
    install_lock=""
    rm -rf "$completed_lock"
  fi
  echo "riido-daemon installed: $install_dir/riido"
  [ "$channel" != staging ] || echo "riido-staging command: $link_dir/$command_name"
  echo "riido-daemon version: $resolved_version"
  [ -z "$channel" ] || echo "riido-daemon channel: $channel"
  print_next_steps
}
main "$@"
