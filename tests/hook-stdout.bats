#!/usr/bin/env bats
# stdin をバイナリへ渡すだけの hook (ingest-*.sh、dream-harvest.sh) が、どの状態でも自分では stdout に何も出さないことを検証する。
#
# SessionStart と UserPromptSubmit の hook の stdout は会話の context に入る。バイナリが stdout に出さないことは
# バイナリ側のテスト (cmd/agents-daemon の fuzz) が確かめるので、ここではバイナリを stdout に何も出さない代役にし、
# hook 自身の分岐とログが stdout を汚さないことだけを見る。

bats_require_minimum_version 1.5.0

setup() {
  load lib/hook-test-helpers
  load lib/daemon-fixtures
  setup_daemon_fixture
}

teardown() {
  teardown_daemon_fixture
}

# バイナリ、stamp、stdin の組のどれでも、hook は exit 0 で戻り、stdout は空。
@test "ingest と dream-harvest の hook は、バイナリと stamp と stdin のどの組でも stdout に何も出さず exit 0" {
  local -a hooks=(ingest-work ingest-task ingest-turn-failure ingest-quota-resume dream-harvest)
  local -a stamps=(none old current newer garbage empty)
  local -a inputs=('' 'not json' '{' '{"hook_event_name":"UserPromptSubmit","session_id":"s","prompt":"x"}' '[1,2]' $'\x01\x02')
  local seed hook has_bin st input state
  for ((seed = 0; seed < 120; seed++)); do
    RANDOM=$seed
    hook=${hooks[RANDOM % ${#hooks[@]}]}
    has_bin=$((RANDOM % 2))
    st=${stamps[RANDOM % ${#stamps[@]}]}
    input=${inputs[RANDOM % ${#inputs[@]}]}
    state="seed=$seed hook=$hook bin=$has_bin stamp=$st stdin=$(printf '%q' "$input")"

    rm -rf "$BIN_DIR"
    mkdir -p "$BIN_DIR"
    if [ "$has_bin" -eq 1 ]; then
      # stdin を読み切り、引数だけを記録する (stdout には何も出さない)。
      printf '#!/bin/bash\nwhile IFS= read -r _; do :; done\nprintf "%%s\\n" "$*" >>"%s"\n' "$TEST_TMPDIR/daemon.calls" >"$BIN"
      chmod +x "$BIN"
    fi
    case "$st" in
      old) printf '0000.0000.0\n' >"$STAMP" ;;
      current) printf '%s\n' "$PLUGIN_VERSION" >"$STAMP" ;;
      newer) printf '9999.9999.9\n' >"$STAMP" ;;
      garbage) printf 'garbage\n' >"$STAMP" ;;
      empty) : >"$STAMP" ;;
    esac

    PATH="$FIXTURE_PATH" run_hook --separate-stderr "$REPO_ROOT/hooks/$hook.sh" <<<"$input"
    if [ "$status" -ne 0 ] || [ -n "$output" ]; then
      printf '%s: status=%s stdout=%q\n%s\n' "$state" "$status" "$output" "$stderr" >&2
      return 1
    fi
  done
}
