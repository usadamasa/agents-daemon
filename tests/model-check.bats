#!/usr/bin/env bats
# model-check.sh が cfg を並列に回しても、期待と違う cfg と結果を残さなかった cfg を落とすことを検証する。
#
# tlc は代役 (fixtures/fake-tlc) に差し替え、script を $TEST_TMPDIR へ写して回す (script は自分の位置の 1 つ上を
# 作業の root にするので、log と結果が repo の tmp/ に出ない)。cfg の一覧は script の run 行から読む。

bats_require_minimum_version 1.5.0

setup() {
  load lib/hook-test-helpers
  REPO_ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  export TEST_TMPDIR="$BATS_TEST_TMPDIR"
  ROOT="$TEST_TMPDIR/root"
  mkdir -p "$ROOT/scripts" "$TEST_TMPDIR/bin" "$TEST_TMPDIR/tlc.rc" "$TEST_TMPDIR/tlc.wait" "$TEST_TMPDIR/tlc.kill"
  cp "$REPO_ROOT/scripts/model-check.sh" "$ROOT/scripts/model-check.sh"
  ln -s "$REPO_ROOT/tests/fixtures/fake-tlc" "$TEST_TMPDIR/bin/tlc"
  FIXTURE_PATH="$TEST_TMPDIR/bin:$PATH"

  # 既定では、どの cfg も期待どおりの exit code を返す。
  local cfg expect
  while read -r cfg expect; do
    case "$expect" in
      holds) printf '0\n' >"$TEST_TMPDIR/tlc.rc/$cfg" ;;
      violated) printf '12\n' >"$TEST_TMPDIR/tlc.rc/$cfg" ;;
    esac
  done < <(awk '/^run / {print $4, $5}' "$ROOT/scripts/model-check.sh")
  TOTAL=$(awk '/^run /' "$ROOT/scripts/model-check.sh" | wc -l | tr -d ' ')
}

model_check() {
  PATH="$FIXTURE_PATH" run_hook "$ROOT/scripts/model-check.sh" "$@"
}

@test "どの cfg も期待どおりなら、全部を 1 回ずつ回して exit 0" {
  model_check
  [ "$status" -eq 0 ]
  [ "$(sort "$TEST_TMPDIR/tlc.started" | uniq | wc -l | tr -d ' ')" -eq "$TOTAL" ]
  [ "$(wc -l <"$TEST_TMPDIR/tlc.started" | tr -d ' ')" -eq "$TOTAL" ]
  [[ "$output" == *"$TOTAL cfg、NG 0"* ]]
}

@test "holds の cfg に反例が出たら、その cfg を NG に挙げて exit 1" {
  printf '12\n' >"$TEST_TMPDIR/tlc.rc/Handoff.cfg"
  model_check
  [ "$status" -eq 1 ]
  [[ "$output" == *"NG: models/handoff/Handoff.cfg"* ]]
  [[ "$output" == *"$TOTAL cfg、NG 1"* ]]
}

@test "violated の cfg に反例が出なければ、その cfg を NG に挙げて exit 1" {
  printf '0\n' >"$TEST_TMPDIR/tlc.rc/HandoffSplit.cfg"
  model_check
  [ "$status" -eq 1 ]
  [[ "$output" == *"NG: models/handoff/HandoffSplit.cfg"* ]]
}

@test "結果を残さずに終わった cfg を NG に挙げて exit 1" {
  : >"$TEST_TMPDIR/tlc.kill/TaskLog.cfg"
  model_check
  [ "$status" -eq 1 ]
  [[ "$output" == *"NG: models/handoff/TaskLog.cfg"* ]]
}

@test "cfg を並列に回す" {
  # 互いに相手の起動を待つので、順に 1 つずつ回す形では exit 99 になる。
  printf 'HandoffSplit.cfg\n' >"$TEST_TMPDIR/tlc.wait/Handoff.cfg"
  printf 'Handoff.cfg\n' >"$TEST_TMPDIR/tlc.wait/HandoffSplit.cfg"
  MODEL_CHECK_JOBS=2 model_check
  [ "$status" -eq 0 ]
}

@test "標準モジュールの展開先 (java.io.tmpdir) を cfg ごとに分ける" {
  MODEL_CHECK_JOBS=4 model_check
  [ "$status" -eq 0 ]
  local dirs
  dirs=$(cat "$TEST_TMPDIR"/tlc.env/* | tr ' ' '\n' | awk '/^-Djava.io.tmpdir=/' | sort | uniq | wc -l | tr -d ' ')
  [ "$dirs" -eq "$TOTAL" ]
}

@test "slow を付けた cfg を先に起こす" {
  local slow
  slow=$(awk '/^run / && $6 == "slow" {print $4}' "$ROOT/scripts/model-check.sh" | sort)
  [ -n "$slow" ]
  MODEL_CHECK_JOBS=1 model_check
  [ "$status" -eq 0 ]
  local count
  count=$(printf '%s\n' "$slow" | wc -l | tr -d ' ')
  [ "$(head -n "$count" "$TEST_TMPDIR/tlc.started" | sort)" = "$slow" ]
}

@test "JIT を C1 で止める flag は、slow の無い cfg にだけ付ける" {
  model_check
  [ "$status" -eq 0 ]
  local cfg mark
  while read -r cfg mark; do
    if [ "$mark" = slow ]; then
      [[ "$(<"$TEST_TMPDIR/tlc.env/$cfg")" != *"-XX:TieredStopAtLevel=1"* ]]
    else
      [[ "$(<"$TEST_TMPDIR/tlc.env/$cfg")" == *"-XX:TieredStopAtLevel=1"* ]]
    fi
  done < <(awk '/^run / {print $4, $6}' "$ROOT/scripts/model-check.sh")
}

@test "NG の一覧は、終わった順ではなく run 行の順に並べる" {
  local last
  last=$(awk '/^run / {cfg = $4} END {print cfg}' "$ROOT/scripts/model-check.sh")
  printf '12\n' >"$TEST_TMPDIR/tlc.rc/Handoff.cfg"
  printf '1\n' >"$TEST_TMPDIR/tlc.rc/$last"
  # 先頭の cfg を最後の cfg の起動まで待たせ、終わる順を run 行の順と逆にする。
  printf '%s\n' "$last" >"$TEST_TMPDIR/tlc.wait/Handoff.cfg"
  MODEL_CHECK_JOBS=4 model_check
  [ "$status" -eq 1 ]
  local ng
  ng=$(printf '%s\n' "$output" | awk '/^NG: / {print $2}')
  [ "$(printf '%s\n' "$ng" | head -n 1)" = "models/handoff/Handoff.cfg:" ]
  [ "$(printf '%s\n' "$ng" | wc -l | tr -d ' ')" -eq 2 ]
}
