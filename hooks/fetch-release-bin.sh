#!/bin/bash
# fetch-release-bin.sh NAME DEST
# plugin の版の GitHub Release から、ビルド済みのバイナリ NAME を DEST へ取る。
#
# 取った物は、plugin と一緒に配る release-binaries.sha256 と sha256 が合うときだけ残して 0 で終わる。
# 使えないときは理由を stderr へ 1 行出して 1 で終わり、DEST には何も残さない。呼び手 (build-daemon.sh) は go でビルドする。
#
# 照合の基準を plugin の中に置くのは、Release の物が書き換えられても使わないため。
# release-binaries.sha256 は CI がソースから作り直して突き合わせるので、手元のソースと違う物も合わない。
#
# Release のタグは plugin の版、バイナリの名前は <NAME>-<GOOS>-<GOARCH> (tagpr workflow の release-assets job が載せる)。
# hook から呼ぶので、plugin root は環境変数に頼らず自分の位置から決める。
set -uo pipefail

readonly RELEASE_BASE_URL="https://github.com/usadamasa/agents-daemon/releases/download"

fail() {
  printf 'fetch-release-bin: %s\n' "$1" >&2
  exit 1
}

if [ "$#" -ne 2 ] || [ -z "$1" ] || [ -z "$2" ]; then
  printf 'usage: fetch-release-bin.sh NAME DEST\n' >&2
  exit 2
fi
readonly NAME=$1 DEST=$2

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd) || fail "cannot resolve the script directory"
PLUGIN_ROOT=$(cd "$SCRIPT_DIR/.." && pwd) || fail "cannot resolve the plugin root"
readonly SUMS="$PLUGIN_ROOT/release-binaries.sha256"
readonly MANIFEST="$PLUGIN_ROOT/.claude-plugin/plugin.json"

[ -f "$SUMS" ] || fail "no release-binaries.sha256 in $PLUGIN_ROOT"
command -v curl >/dev/null 2>&1 || fail "curl not found in PATH"

# json_field KEY は plugin.json の先頭の階層にある文字列の値を出す (jq に頼らない)。
json_field() {
  local line re="^[[:space:]]*\"$1\"[[:space:]]*:[[:space:]]*\"([^\"]*)\""
  while IFS= read -r line; do
    if [[ "$line" =~ $re ]]; then
      printf '%s\n' "${BASH_REMATCH[1]}"
      return 0
    fi
  done <"$MANIFEST"
  return 1
}

version=$(json_field version) || fail "cannot read version from $MANIFEST"
[[ "$version" =~ ^[0-9]+(\.[0-9]+)*$ ]] || fail "unexpected plugin version: $version"

os=$(uname -s) || fail "uname failed"
arch=$(uname -m) || fail "uname failed"
case "$os" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "no release binary for $os" ;;
esac
case "$arch" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "no release binary for $arch" ;;
esac
readonly asset="$NAME-$os-$arch"

expected=""
while read -r sum name; do
  if [ "$name" = "$asset" ]; then
    expected=$sum
  fi
done <"$SUMS"
[ -n "$expected" ] || fail "$asset is not listed in $SUMS"

readonly url="$RELEASE_BASE_URL/$version/$asset"
# 取れない環境で SessionStart を待たせないよう、接続と全体の時間を短く切る
if ! err=$(curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
  --connect-timeout 5 --max-time 30 --output "$DEST" "$url" 2>&1); then
  rm -f "$DEST"
  fail "cannot download $url: ${err//$'\n'/ }"
fi

if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$DEST")
elif command -v shasum >/dev/null 2>&1; then
  actual=$(shasum -a 256 "$DEST")
else
  rm -f "$DEST"
  fail "neither sha256sum nor shasum found in PATH"
fi
if [ "${actual%% *}" != "$expected" ]; then
  rm -f "$DEST"
  fail "sha256 of $url does not match release-binaries.sha256"
fi
if ! chmod 755 "$DEST"; then
  rm -f "$DEST"
  fail "chmod failed: $DEST"
fi
