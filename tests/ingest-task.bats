#!/usr/bin/env bats
# PostToolUse と PreToolUse の hook (ingest-task.sh) の分岐と配線を検証する。
#
# - TaskList の PreToolUse でも呼ばれる (一覧の目印。無いと古い一覧が後の TaskUpdate を巻き戻す)
# - cache のバイナリか stamp が無ければ何もせず exit 0
# - stamp が plugin の version より古ければ、両方の version を stderr に 1 行出して exit 0 (旧版のバイナリは
#   このサブコマンドを知らないかもしれない)
# - stamp が plugin の version 以上なら `ingest-task` を exec し、stdin をそのまま渡す。記録はバイナリ側の責務
#   (tasklog、depscli/ingest_task_test.go)

bats_require_minimum_version 1.5.0

setup() {
  load lib/hook-test-helpers
  load lib/daemon-fixtures
  setup_daemon_fixture
  HOOK="$REPO_ROOT/hooks/ingest-task.sh"
}

teardown() {
  teardown_daemon_fixture
}

# stamp を plugin の version に揃える (バイナリが今の plugin から建ったことにする)
write_current_stamp() {
  mkdir -p "$BIN_DIR"
  printf '%s\n' "$PLUGIN_VERSION" >"$STAMP"
}

@test "hooks.json が TaskList の PreToolUse と PostToolUse の両方で ingest-task.sh を呼ぶ" {
  local event
  for event in PreToolUse PostToolUse; do
    run jq -e --arg event "$event" \
      '.hooks[$event] | any((.matcher | split("|") | index("TaskList")) and any(.hooks[]; .command | contains("/hooks/ingest-task.sh")))' \
      "$REPO_ROOT/hooks/hooks.json"
    [ "$status" -eq 0 ]
  done
}

@test "バイナリが無ければ何もせず exit 0 (stdout も stderr も空)" {
  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$HOOK"
  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [ -z "$stderr" ]
}

@test "stamp が plugin の version より古ければ旧版のバイナリを呼ばず、両方の version を stderr に出す" {
  make_fake_daemon "$TEST_TMPDIR/daemon.calls" "$BIN"
  printf '0000.0000.0\n' >"$STAMP"

  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$HOOK" <<<'{"tool_name": "TaskCreate"}'
  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [ ! -f "$TEST_TMPDIR/daemon.calls" ]
  [[ "$stderr" == *"0000.0000.0"* ]]
  [[ "$stderr" == *"$PLUGIN_VERSION"* ]]
}

@test "stamp が plugin の version より新しければ ingest-task を exec する (update 後も起動中のセッションが記録を続ける)" {
  make_fake_daemon "$TEST_TMPDIR/daemon.calls" "$BIN"
  printf '9999.9999.9\n' >"$STAMP"

  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$HOOK" <<<'{"tool_name": "TaskCreate"}'
  [ "$status" -eq 0 ]
  [ -z "$stderr" ]
  [ "$(<"$TEST_TMPDIR/daemon.calls")" = "ingest-task" ]
}

@test "stamp が読めなければバイナリを呼ばず、cannot compare を stderr に出す" {
  make_fake_daemon "$TEST_TMPDIR/daemon.calls" "$BIN"
  printf 'garbage\n' >"$STAMP"

  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$HOOK" <<<'{"tool_name": "TaskCreate"}'
  [ "$status" -eq 0 ]
  [ ! -f "$TEST_TMPDIR/daemon.calls" ]
  [[ "$stderr" == *"cannot compare"* ]]
}

@test "stamp が無ければ何もせず exit 0" {
  make_fake_daemon "$TEST_TMPDIR/daemon.calls" "$BIN"

  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$HOOK" <<<'{"tool_name": "TaskCreate"}'
  [ "$status" -eq 0 ]
  [ ! -f "$TEST_TMPDIR/daemon.calls" ]
}

@test "バイナリと stamp がそろっていれば ingest-task を exec する" {
  make_fake_daemon "$TEST_TMPDIR/daemon.calls" "$BIN"
  write_current_stamp

  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$HOOK" <<<'{"tool_name": "TaskCreate"}'
  [ "$status" -eq 0 ]
  [ "$(<"$TEST_TMPDIR/daemon.calls")" = "ingest-task" ]
}

@test "stdin の hook 入力をバイナリにそのまま渡す" {
  write_current_stamp
  # FIXTURE_PATH に cat は無いので builtin の read で 1 行受ける
  printf '#!/bin/bash\nIFS= read -r line; printf "%%s\\n" "$line" >"%s"\n' "$TEST_TMPDIR/daemon.stdin" >"$BIN"
  chmod +x "$BIN"

  PATH="$FIXTURE_PATH" run_hook --separate-stderr "$HOOK" <<<'{"tool_name": "TaskUpdate"}'
  [ "$status" -eq 0 ]
  [ "$(<"$TEST_TMPDIR/daemon.stdin")" = '{"tool_name": "TaskUpdate"}' ]
}
