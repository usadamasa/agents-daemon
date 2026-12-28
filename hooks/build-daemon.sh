#!/bin/bash
# agents-daemon のバイナリを XDG cache の固定パスへ置いて起動する。plugin の版の GitHub Release にあるビルド済みの物を
# 取り、取れなければ plugin のソースから go build する。
# ensure-daemon.sh (SessionStart hook) が detach して呼ぶ。出力は build.log へ流れる。
#
# - 同時に起きた build は mkdir の lock で 1 本に絞る。持ち主が生きていれば「ビルド中」として終わり、
#   死んでいれば残骸として消して取り直す (build-lock.sh)
# - lock を取った後に stamp を読み直し、cache の stamp より古い version のソースからは建てずに終わる
# - 建てたバイナリは同一ディレクトリの一時ファイルから mv で差し替える。動作中の daemon は
#   実行ファイルの差し替えを検知して自分で入れ替わるので、ここでは止めない
# - Release の物は、plugin と一緒に配る release-binaries.sha256 と sha256 が合うときだけ使う (fetch-release-bin.sh)。
#   Release がまだ無い・network に出られない・sha256 が合わないときは go build へ進む。
#   AGENTS_DAEMON_BUILD_FROM_SOURCE が空でなければ Release を見ずに go build する (task install。手元で変えたソースを
#   release-binaries.sha256 を更新する前に建てると、Release の古い物が照合を通ってしまう)
# - バイナリに version は埋めない。バイナリは隣の stamp (agents-daemon.version) を読んで名乗る。埋めると version ごとに
#   byte 列が変わり、sha256 を照合できなくなる
# - go build へ進んで go が無ければエラー終了する。PATH に何が居るかは仮定しない (入れ方は README)
# - go build は GOTOOLCHAIN=auto で走らせる。失敗したら原因と建て直すコマンドを build.failed に書き、
#   次の SessionStart が systemMessage で利用者へ伝える (go-build.sh)
# - 最後に build-gui.sh を呼び、依存図のアプリも同じ version で建て直す
#
# --artifact-only (scripts/plugin-build.sh が付ける) は、終了コードをバイナリがそろったかだけで決める。ほかの build が
# lock を持っていれば待ってから建て、daemon の起動の失敗はログに出すだけにし、build-gui.sh は呼ばない。

set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
HOOK_NAME="build-daemon"

if [ ! -f "$SCRIPT_DIR/lib/hook-logger.sh" ]; then
  printf 'ERROR: [%s] hook-logger.sh not found at %s\n' "$HOOK_NAME" "$SCRIPT_DIR/lib/hook-logger.sh" >&2
  exit 1
fi
# shellcheck disable=SC1091 # Dynamically resolved path
source "$SCRIPT_DIR/lib/hook-logger.sh"
# shellcheck disable=SC1091 # Dynamically resolved path
source "$SCRIPT_DIR/lib/daemon-bin.sh" || { log_error "$DAEMON_BIN_UNPLACED"; exit 1; }
require_state_dir || { log_error "$DAEMON_BIN_UNPLACED"; exit 1; }
# shellcheck disable=SC2034 # build-lock.sh が読む
BUILD_LOCK="$DAEMON_BUILD_LOCK"
# shellcheck disable=SC1091 # Dynamically resolved path
source "$SCRIPT_DIR/lib/build-lock.sh"
# shellcheck disable=SC1091 # Dynamically resolved path
source "$SCRIPT_DIR/lib/go-build.sh"
ARTIFACT_ONLY=$(parse_artifact_only "$@") || exit 2
readonly ARTIFACT_ONLY

if ! mkdir -p "$DAEMON_BIN_DIR"; then
  log_error "mkdir failed: $DAEMON_BIN_DIR"
  exit 1
fi

if [ -n "$ARTIFACT_ONLY" ]; then
  wait_lock || exit 1
else
  claim_lock || exit 0
fi

tmp_bin=""
tmp_out=""
tmp_stamp=""
cleanup() {
  if [ -n "$tmp_bin" ] && [ -e "$tmp_bin" ]; then
    rm -f "$tmp_bin" || log_error "rm failed: $tmp_bin"
  fi
  if [ -n "$tmp_out" ] && [ -e "$tmp_out" ]; then
    rm -f "$tmp_out" || log_error "rm failed: $tmp_out"
  fi
  if [ -n "$tmp_stamp" ] && [ -e "$tmp_stamp" ]; then
    rm -f "$tmp_stamp" || log_error "rm failed: $tmp_stamp"
  fi
  release_lock
}
# lock を取った後で trap を張る。先に張ると、lock を取れずに抜ける経路が他の build の lock を消す。
trap cleanup EXIT
trap 'exit 1' INT TERM

if ! version=$(plugin_version); then
  log_error "cannot read version from $PLUGIN_ROOT/.claude-plugin/plugin.json"
  exit 1
fi

# lock の下で stamp を読み直し、cache より古い version のソースからは建てない。hook が stamp を比べた後に新しい
# build が建て終えていることがある。同じ version と読めない stamp、バイナリの無い cache は建て直す。
if [ -x "$DAEMON_BIN" ] && [ -f "$DAEMON_STAMP" ] && version_older "$version" "$(<"$DAEMON_STAMP")"; then
  log_info "cache has agents-daemon $(<"$DAEMON_STAMP"), newer than $version from $PLUGIN_ROOT; not building"
  exit 0
fi

log_info "$(date '+%Y-%m-%dT%H:%M:%S%z') preparing agents-daemon $version from $PLUGIN_ROOT"

if ! tmp_bin=$(mktemp "$DAEMON_BIN_DIR/.agents-daemon.XXXXXX"); then
  log_error "mktemp failed in $DAEMON_BIN_DIR"
  exit 1
fi
if ! tmp_out=$(mktemp "$DAEMON_BIN_DIR/.agents-daemon.go-build.XXXXXX"); then
  log_error "mktemp failed in $DAEMON_BIN_DIR"
  exit 1
fi
if [ -n "${AGENTS_DAEMON_BUILD_FROM_SOURCE:-}" ]; then
  fetch_err="AGENTS_DAEMON_BUILD_FROM_SOURCE is set"
  fetched=""
elif fetch_err=$("$SCRIPT_DIR/fetch-release-bin.sh" agents-daemon "$tmp_bin" 2>&1); then
  fetched=1
else
  fetched=""
fi
if [ -n "$fetched" ]; then
  log_info "fetched agents-daemon $version from the GitHub Release"
else
  log_info "no release binary (${fetch_err//$'\n'/ }); building from source"
  if ! command -v go >/dev/null 2>&1; then
    log_error "go not found in PATH; install the Go toolchain to build agents-daemon (see README)"
    exit 1
  fi
  # fetch-release-bin.sh は失敗すると置き先を消す。go build の前に lock の下の一時ファイルを作り直す
  if [ ! -e "$tmp_bin" ] && ! : >"$tmp_bin"; then
    log_error "cannot recreate $tmp_bin"
    exit 1
  fi
  if ! go_build "$tmp_out" -C "$PLUGIN_ROOT" -o "$tmp_bin" ./cmd/agents-daemon; then
    record_build_failure "$DAEMON_BUILD_FAILED" "$tmp_out" "$SCRIPT_DIR/build-daemon.sh"
    exit 1
  fi
fi
if ! mv "$tmp_bin" "$DAEMON_BIN"; then
  log_error "mv failed: $tmp_bin -> $DAEMON_BIN"
  exit 1
fi
tmp_bin=""

# stamp はバイナリを置いた後に書く。逆順だと、途中で落ちたとき古いバイナリが新しい version を名乗る。
if ! tmp_stamp=$(mktemp "$DAEMON_BIN_DIR/.agents-daemon.version.XXXXXX"); then
  log_error "mktemp failed in $DAEMON_BIN_DIR"
  exit 1
fi
if ! printf '%s\n' "$version" >"$tmp_stamp"; then
  log_error "write failed: $tmp_stamp"
  exit 1
fi
if ! mv "$tmp_stamp" "$DAEMON_STAMP"; then
  log_error "mv failed: $tmp_stamp -> $DAEMON_STAMP"
  exit 1
fi
tmp_stamp=""
clear_build_failure "$DAEMON_BUILD_FAILED"

log_info "placed $DAEMON_BIN ($version)"

# lock を持つ間に来た SessionStart hook は、建てずに抜けて起動をここに任せるので、--artifact-only でも起こす。
if ! "$DAEMON_BIN" daemon --ensure; then
  log_error "$DAEMON_BIN daemon --ensure failed"
  if [ -z "$ARTIFACT_ONLY" ]; then
    exit 1
  fi
fi
if [ -n "$ARTIFACT_ONLY" ]; then
  exit 0
fi

# 依存図のアプリも同じ version で建て直す (macOS 以外や toolchain の無い環境では build-gui.sh が飛ばす)。
# daemon の後に回すのは、daemon の起動を cgo の link で待たせないため。アプリが建たなくても daemon は建って
# 起きているので、失敗にしない (task install と agents-daemon update もここを通る)。
if ! "$SCRIPT_DIR/build-gui.sh"; then
  log_error "agent-tasks build failed; agents-daemon itself is built and running"
fi
