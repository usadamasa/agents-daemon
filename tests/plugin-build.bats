#!/usr/bin/env bats
# scripts/plugin-build.sh (plugin 共通の名前のビルドの入口) を検証する。
#
# 0 で戻ったら daemon と依存図のアプリがそろっていて、そろわなければ非 0 で理由を stderr に出す。
# CI の bats は Linux で回るので、uname と plutil も代役にして、アプリのビルドの失敗を CI でも検知できるようにする。

bats_require_minimum_version 1.5.0

setup() {
  load lib/hook-test-helpers
  load lib/daemon-fixtures
  setup_daemon_fixture
  ENTRY="$REPO_ROOT/scripts/plugin-build.sh"
  install_fake_go
  install_fake_gui_toolchain
  # symlink の先の本物へ書き込まないよう、消してから置く
  rm -f "$FIXTURE_PATH/uname" "$FIXTURE_PATH/plutil"
  printf '#!/bin/bash\nprintf "Darwin\\n"\n' >"$FIXTURE_PATH/uname"
  printf '#!/bin/bash\nexit 0\n' >"$FIXTURE_PATH/plutil"
  chmod +x "$FIXTURE_PATH/uname" "$FIXTURE_PATH/plutil"
  # 呼ぶ側の cwd は plugin の root とは限らない
  cd "$TEST_TMPDIR" || return
}

teardown() {
  teardown_daemon_fixture
}

# 入口をパスで直接実行する (実行ビットも確かめるため)。
run_entry() {
  run --separate-stderr env PATH="$FIXTURE_PATH" "$ENTRY"
}

daemon_is_built() {
  [ -x "$BIN" ] && stamp_is_current
}

app_is_built() {
  [ -x "$GUI_APP/Contents/MacOS/agent-tasks" ] && gui_stamp_is_current
}

@test "plugin-build: daemon とアプリを 1 回ずつ建てて 0 で終わる" {
  run_entry

  [ "$status" -eq 0 ]
  daemon_is_built
  app_is_built
  [ "$(wc -l <"$TEST_TMPDIR/go.calls")" -eq 2 ]
}

# 入口が lock を持つ間に来た SessionStart hook は、建てずに抜けて daemon の起動を lock の持ち主に任せる。
@test "plugin-build: daemon を起こし、起こせなくても成果物がそろえば理由を stderr に出して 0 で終わる" {
  export DAEMON_STUB_EXIT=1

  run_entry
  [ "$status" -eq 0 ]
  daemon_ensured
  [[ "$stderr" == *"ERROR"*"daemon --ensure failed"* ]]
  daemon_is_built
  app_is_built
}

@test "plugin-build: どちらかのビルドが失敗したら、もう片方は建てて、非 0 で終わり理由を stderr に出す" {
  export GO_STUB_EXIT=1 GO_STUB_OUTPUT="stub build error"

  GO_STUB_FAIL_ARG=./cmd/agents-daemon run_entry
  [ "$status" -ne 0 ]
  [[ "$stderr" == *"[build-daemon] ERROR"*"stub build error"* ]]
  [ ! -e "$BIN" ]
  app_is_built

  GO_STUB_FAIL_ARG="$REPO_ROOT/gui" run_entry
  [ "$status" -ne 0 ]
  [[ "$stderr" == *"[build-gui] ERROR"*"stub build error"* ]]
  daemon_is_built
}

@test "plugin-build: go が無ければ、非 0 で終わり理由を stderr に出す" {
  rm "$FIXTURE_PATH/go"

  run_entry
  [ "$status" -ne 0 ]
  [[ "$stderr" == *"go not found in PATH"* ]]
}

@test "plugin-build: アプリのビルドに要る cc が無ければ、アプリを飛ばして 0 で終わる" {
  rm "$FIXTURE_PATH/cc"

  run_entry
  [ "$status" -eq 0 ]
  daemon_is_built
  [ ! -e "$GUI_STAMP" ]
}

# 先のビルドは失敗したり、古い version のソースから建てたりしうる。終わるのを待つだけでは成果物は今の version にならない。
@test "plugin-build: ほかのビルドが lock を持っていれば、離されるのを待って自分で建てる" {
  local lock pid
  for lock in "$LOCK" "$GUI_LOCK"; do
    mkdir -p "$lock"
    printf '%s\n' "$$" >"$lock/pid"
  done

  PATH="$FIXTURE_PATH" "$ENTRY" 2>"$TEST_TMPDIR/err" 3>&- &
  pid=$!
  for lock in "$LOCK" "$GUI_LOCK"; do
    wait_until file_contains "$TEST_TMPDIR/err" "waiting for another build (pid $$) to release $lock"
    kill -0 "$pid"
    rm -r "$lock"
  done

  wait "$pid"
  daemon_is_built
  app_is_built
}

# run_wait_lock LOCK SECONDS: build-lock.sh の wait_lock を、待つ上限を SECONDS にして走らせる。
run_wait_lock() {
  # shellcheck disable=SC2016 # 展開するのは子の bash
  run_hook -c 'HOOK_NAME=wait-lock; source "$1/lib/hook-logger.sh"; BUILD_LOCK="$2"; source "$1/lib/build-lock.sh"
    LOCK_WAIT_SECONDS="$3"; wait_lock' bash "$REPO_ROOT/hooks" "$1" "$2"
}

@test "wait_lock: 上限まで待っても lock が離されなければ、理由を出して非 0 を返す" {
  mkdir -p "$LOCK"
  printf '%s\n' "$$" >"$LOCK/pid"

  run_wait_lock "$LOCK" 0
  [ "$status" -ne 0 ]
  [[ "$output" == *"ERROR"*"gave up waiting"* ]]
  [ -d "$LOCK" ]
}

@test "wait_lock: lock を作れない置き場なら、上限まで待たずに非 0 を返す" {
  run_wait_lock "$TEST_TMPDIR/none/lock" 5
  [ "$status" -ne 0 ]
  [[ "$output" == *"ERROR"*"cannot create"* ]]
}

@test "wait_lock: 持ち主の死んだ lock は片付けて取る" {
  mkdir -p "$LOCK"
  bash -c 'printf "%s\n" "$$"' >"$LOCK/pid"

  run_wait_lock "$LOCK" 5
  [ "$status" -eq 0 ]
}
