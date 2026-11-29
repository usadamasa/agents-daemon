#!/usr/bin/env bats
# build-daemon.sh の排他と失敗時の後始末を検証する。
#
# 複数セッションの SessionStart が同時に build を起こしても二重に建てない (mkdir の lock)。
# go build が失敗したら cache のバイナリと stamp を触らず、lock も残さない。

bats_require_minimum_version 1.5.0

setup() {
  load lib/hook-test-helpers
  load lib/daemon-fixtures
  setup_daemon_fixture
  BUILD="$REPO_ROOT/hooks/build-daemon.sh"
  install_fake_go
}

teardown() {
  teardown_daemon_fixture
}

@test "生きているプロセスが lock を持っていれば build せずに exit 0 し、その lock を消さない" {
  mkdir -p "$LOCK"
  printf '%s\n' "$$" >"$LOCK/pid"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [[ "$output" == *"another build"* ]]
  [ ! -e "$TEST_TMPDIR/go.calls" ]
  [ ! -e "$BIN" ]
  [ -d "$LOCK" ]
  [ "$(<"$LOCK/pid")" = "$$" ]
}

@test "持ち主が死んだ lock は残骸として消し、build を進める" {
  # 既に終了したプロセスの PID を持ち主にする (SIGKILL で cleanup が走らなかった状態)。
  local dead_pid
  dead_pid=$(bash -c 'printf "%s" "$$"')
  mkdir -p "$LOCK"
  printf '%s\n' "$dead_pid" >"$LOCK/pid"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [[ "$output" == *"stale lock"* ]]
  [ -x "$BIN" ]
  [ "$(<"$STAMP")" = "$PLUGIN_VERSION" ]
  [ ! -d "$LOCK" ]
}

@test "mkdir から時間の経った pid ファイルの無い lock は残骸として扱う" {
  mkdir -p "$LOCK"
  touch -t 202001010000 "$LOCK"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [[ "$output" == *"stale lock"* ]]
  [ -x "$BIN" ]
  [ ! -d "$LOCK" ]
  [ ! -e "$LOCK.reap" ]
  [ ! -e "$LOCK.stale" ]
}

# mkdir と pid の書き込みの間の build の lock を、残骸と読んで消さない。
@test "作ったばかりの pid ファイルの無い lock は残骸とせず、build せずに残す" {
  mkdir -p "$LOCK"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [[ "$output" == *"another build"* ]]
  [ ! -e "$TEST_TMPDIR/go.calls" ]
  [ -d "$LOCK" ]
}

@test "時間の経った reap の lock の残骸は消し、その回は build しない" {
  local dead_pid
  dead_pid=$(bash -c 'printf "%s" "$$"')
  mkdir -p "$LOCK" "$LOCK.reap"
  printf '%s\n' "$dead_pid" >"$LOCK/pid"
  touch -t 202001010000 "$LOCK.reap"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ ! -e "$TEST_TMPDIR/go.calls" ]
  [ ! -e "$LOCK.reap" ]

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ -x "$BIN" ]
  [ ! -d "$LOCK" ]
}

@test "daemon を建てて起動した後に agent-tasks も建てる" {
  require_darwin
  install_fake_gui_toolchain

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ "$(<"$STAMP")" = "$PLUGIN_VERSION" ]
  [ "$(<"$GUI_STAMP")" = "$PLUGIN_VERSION" ]
  [ -x "$GUI_APP/Contents/MacOS/agent-tasks" ]
  # daemon --ensure が gui の build より先
  [ "$(<"$TEST_TMPDIR/daemon.calls")" = "daemon --ensure" ]
  grep -q -- " ./cmd/agents-daemon" "$TEST_TMPDIR/go.calls"
  grep -q -- "build -C $REPO_ROOT/gui " "$TEST_TMPDIR/go.calls"
}

@test "agent-tasks の build が失敗しても、daemon は建てて起動し、exit 0 で ERROR を残す" {
  require_darwin
  install_fake_gui_toolchain
  export CODESIGN_STUB_EXIT=1

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [[ "$output" == *"ERROR"*"agent-tasks build failed"* ]]
  [ "$(<"$STAMP")" = "$PLUGIN_VERSION" ]
  [ "$(<"$TEST_TMPDIR/daemon.calls")" = "daemon --ensure" ]
  [ ! -e "$GUI_STAMP" ]
  [ ! -d "$LOCK" ]
  [ ! -d "$GUI_LOCK" ]
}

@test "toolchain が無ければ daemon だけ建てて、agent-tasks は INFO で飛ばす" {
  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ "$(<"$STAMP")" = "$PLUGIN_VERSION" ]
  [[ "$output" == *"skipping agent-tasks"* ]]
  [ ! -e "$GUI_STAMP" ]
}

@test "go build が失敗したら既存のバイナリと stamp を残し、一時ファイルと lock を片付ける" {
  make_fake_daemon "$TEST_TMPDIR/old-daemon.calls" "$BIN"
  printf '%s\n' "0000.0000.0" >"$STAMP"
  cp "$BIN" "$TEST_TMPDIR/old-bin"
  export GO_STUB_EXIT=1

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -ne 0 ]
  [[ "$output" == *"ERROR"* ]]
  cmp -s "$BIN" "$TEST_TMPDIR/old-bin"
  [ "$(<"$STAMP")" = "0000.0000.0" ]
  [ ! -e "$TEST_TMPDIR/old-daemon.calls" ]
  [ ! -d "$LOCK" ]
  [ -z "$(find "$BIN_DIR" -name '.agents-daemon.*')" ]
}

# セッションを開いたリポジトリの devShell が付けた GOTOOLCHAIN=local を受け継ぐと、PATH の go が go.mod より古いとき
# toolchain を取りに行けずに落ちる。auto は go build にだけ渡し、起動する daemon には渡さない。
@test "受け継いだ GOTOOLCHAIN=local を go build にだけ auto で上書きする" {
  export GOTOOLCHAIN=local

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ "$(<"$TEST_TMPDIR/go.env")" = "GOTOOLCHAIN=auto" ]
  [ "$(<"$TEST_TMPDIR/daemon.env")" = "GOTOOLCHAIN=local" ]
}

@test "go build が失敗したら go の最後の行と建て直すコマンドを失敗印と log に残す" {
  export GO_STUB_OUTPUT=$'go: downloading go1.99.0 (darwin/arm64)\ngo: download go1.99.0 for darwin/arm64: toolchain not available'
  export GO_STUB_EXIT=1

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -ne 0 ]
  [ "$(sed -n 1p "$BUILD_FAILED")" = "go build failed: go: download go1.99.0 for darwin/arm64: toolchain not available" ]
  [[ "$(sed -n 2p "$BUILD_FAILED")" == *"! $REPO_ROOT/hooks/build-daemon.sh"* ]]
  # 失敗したセッションでは systemMessage がまだ出ないので、log (この出力) にも同じ 2 行を残す
  [[ "$output" == *"toolchain not available"* ]]
  [[ "$output" == *"! $REPO_ROOT/hooks/build-daemon.sh"* ]]
  [ -z "$(find "$BIN_DIR" -name '.agents-daemon.*')" ]
}

@test "go build が何も出さずに失敗しても、失敗印の 1 行目は空にしない" {
  export GO_STUB_EXIT=1

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -ne 0 ]
  [ "$(sed -n 1p "$BUILD_FAILED")" = "go build failed" ]
}

# `!` で建て直すとき、toolchain の取得中の表示が go の終了を待たずに見えること。
@test "go build の出力を go の終了を待たずに流す" {
  install_slow_failing_go

  PATH="$FIXTURE_PATH" "$BUILD" >"$TEST_TMPDIR/out" 2>&1 &
  local pid=$!
  wait_until file_contains "$TEST_TMPDIR/out" "downloading go1.99.0" || true
  touch "$TEST_TMPDIR/release"
  wait "$pid" || true
  [[ "$(sed -n 1p "$BUILD_FAILED")" == *"go: released" ]]
}

# cache の stamp の version は下がらない。新しい plugin が建てた cache へ、古い version の checkout から build を打っても、
# バイナリと stamp を古いものへ戻さない。
@test "古い version のソースから建てても cache の stamp の version を下げない" {
  make_fake_daemon "$TEST_TMPDIR/newer-daemon.calls" "$BIN"
  printf '%s\n' "9999.1231.9" >"$STAMP"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$(<"$STAMP")" = "9999.1231.9" ]
  [ "$status" -eq 0 ]
  [ ! -e "$TEST_TMPDIR/go.calls" ]
  [ ! -e "$TEST_TMPDIR/newer-daemon.calls" ]
  [ ! -d "$LOCK" ]
}

# 新しい stamp だけ残ってバイナリが無い cache で、建てずに終えると daemon が起きないまま残る。
@test "stamp が新しくてもバイナリが無ければ建てる" {
  mkdir -p "$BIN_DIR"
  printf '%s\n' "9999.1231.9" >"$STAMP"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ -x "$BIN" ]
  [ "$(<"$STAMP")" = "$PLUGIN_VERSION" ]
}

@test "同じ version の stamp なら建て直す" {
  mkdir -p "$BIN_DIR"
  printf '%s\n' "$PLUGIN_VERSION" >"$STAMP"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ -s "$TEST_TMPDIR/go.calls" ]
  [ "$(<"$STAMP")" = "$PLUGIN_VERSION" ]
}

# wait_file PATH: PATH が現れるまで最大 10 秒待つ。
wait_file() {
  local i
  for ((i = 0; i < 200; i++)); do
    [ -e "$1" ] && return 0
    sleep 0.05
  done
  return 1
}

# claimer ROLE OTHER SYNC DEAD HOOKS LOCK: build-lock.sh の claim_lock を別プロセスで走らせ、取れたら SYNC/ROLE.won を置く。
# lock_is_stale だけを差し替え、相手と揃って残骸 (持ち主 DEAD が死んだ lock) を見た後で、B は A が取り直すまで待つ。
claimer() {
  local role="$1" other="$2" sync="$3" dead="$4" hooks="$5"
  # shellcheck disable=SC2034 # hook-logger.sh と build-lock.sh が読む
  HOOK_NAME="claimer-$role"
  # shellcheck disable=SC1091 # Dynamically resolved path
  source "$hooks/lib/hook-logger.sh"
  # shellcheck disable=SC2034 # build-lock.sh が読む
  BUILD_LOCK="$6"
  # shellcheck disable=SC1091 # Dynamically resolved path
  source "$hooks/lib/build-lock.sh"
  # shellcheck disable=SC2329 # build-lock.sh の claim_lock が呼ぶ
  lock_is_stale() {
    touch "$sync/$role.saw"
    wait_file "$sync/$other.saw" || return 1
    if [ "$role" = B ]; then
      local i
      for ((i = 0; i < 200; i++)); do
        [ -f "$BUILD_LOCK/pid" ] && [ "$(<"$BUILD_LOCK/pid")" != "$dead" ] && break
        sleep 0.05
      done
    fi
    return 0
  }
  if claim_lock; then
    touch "$sync/$role.won"
  fi
}

# 同時の build のうち lock を取れるのは 1 つだけ。2 つの build が同じ残骸の lock を見ても、両方は取れない。
@test "残骸の lock を 2 つの build が同時に見ても、lock を取れるのは 1 つだけ" {
  local dead_pid sync="$TEST_TMPDIR/sync" won
  dead_pid=$(bash -c 'printf "%s" "$$"')
  mkdir -p "$LOCK" "$sync"
  printf '%s\n' "$dead_pid" >"$LOCK/pid"

  local script
  script="$(declare -f wait_file claimer); claimer \"\$@\""
  bash -c "$script" claimer A B "$sync" "$dead_pid" "$REPO_ROOT/hooks" "$LOCK" &
  bash -c "$script" claimer B A "$sync" "$dead_pid" "$REPO_ROOT/hooks" "$LOCK" &
  wait

  won=$(find "$sync" -name '*.won' | wc -l)
  [ "$won" -le 1 ]
}

@test "建てられたら前の失敗印を消す" {
  mkdir -p "$(dirname "$BUILD_FAILED")"
  printf 'go build failed: old\n! /x/hooks/build-daemon.sh\n' >"$BUILD_FAILED"

  PATH="$FIXTURE_PATH" run_hook "$BUILD"
  [ "$status" -eq 0 ]
  [ ! -e "$BUILD_FAILED" ]
}
