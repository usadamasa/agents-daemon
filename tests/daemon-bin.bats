#!/usr/bin/env bats
# hooks/lib/daemon-bin.sh の version_older を検証する。
#
# version は `YYYY.MMDD.N` で、欄ごとに 10 進の数として比べる。0 始まりの欄 (`0926`、`01`) を 8 進と読まず、
# `9` と `10` を文字列順で取り違えない。

bats_require_minimum_version 1.5.0

setup() {
  REPO_ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  SCRIPT_DIR="$REPO_ROOT/hooks"
  # shellcheck disable=SC1091 # Dynamically resolved path
  source "$SCRIPT_DIR/lib/daemon-bin.sh"
}

@test "月日の欄が小さければ古い (0 始まりを 8 進と読まない)" {
  run -0 version_older 2026.0926.01 2026.1102.1
  run -1 version_older 2026.1102.1 2026.0926.01
}

@test "連番の欄は数として比べる (9 は 10 より古い)" {
  run -0 version_older 2026.1018.9 2026.1018.10
  run -1 version_older 2026.1018.10 2026.1018.9
}

@test "0 始まりの 8 と 9 を含む欄も比べられる" {
  run -0 version_older 2026.0809.0 2026.0908.0
  run -1 version_older 2026.0908.0 2026.0809.0
}

@test "同じ version は古くない" {
  run -1 version_older 2026.1106.0 2026.1106.0
  run -1 version_older 2026.0926.01 2026.0926.1
}

@test "欄の数が違えば、足りない欄を 0 として比べる" {
  run -1 version_older 2026.1106 2026.1106.0
  run -1 version_older 2026.1106.0 2026.1106
  run -0 version_older 2026.1106 2026.1106.1
}

@test "どちらかが空か数でなければ 2 (古いとも新しいとも言わない)" {
  run -2 version_older "" 2026.1106.0
  run -2 version_older 2026.1106.0 ""
  run -2 version_older garbage 2026.1106.0
  run -2 version_older 2026..0 2026.1106.0
  run -2 version_older 2026.1106. 2026.1106.0
  run -2 version_older "  " 2026.1106.0
}

@test "前の欄で決まっても、後ろの欄が数でなければ 2" {
  run -2 version_older 1.x 2.0
  run -2 version_older 2.0 1.x
}

@test "int64 を超える欄を持てば 2、収まる最大の欄は比べる" {
  run -2 version_older 1.9223372036854775808 1.1
  run -2 version_older 1.1 1.99999999999999999999
  run -1 version_older 1.9223372036854775807 1.1
  run -0 version_older 1.1 1.0009223372036854775807
}

@test "前後の空白を落として比べ、欄の中の空白は数でないとする" {
  run -0 version_older " 2026.1102.1" $'2026.1106.0 \n'
  run -1 version_older $'\t2026.1106.0 ' 2026.1106.0
  run -2 version_older "2026. 1106.0" 2026.1106.0
}

@test "stamp_current は stamp が無いか古いか読めなければ偽、同じか新しければ真" {
  stamp="$BATS_TEST_TMPDIR/stamp"
  run -1 stamp_current "$stamp" 2026.1106.0
  printf '2026.1102.1\n' >"$stamp"
  run -1 stamp_current "$stamp" 2026.1106.0
  printf 'garbage\n' >"$stamp"
  run -1 stamp_current "$stamp" 2026.1106.0
  printf '2026.1106.0\n' >"$stamp"
  run -0 stamp_current "$stamp" 2026.1106.0
  printf '2026.1107.0\n' >"$stamp"
  run -0 stamp_current "$stamp" 2026.1106.0
}

# places ENV...: ENV だけの環境で hook と同じ `set -euo pipefail` の下に daemon-bin.sh を source し、DAEMON_BIN、
# DAEMON_BUILD_LOG、GUI_APP を 1 行ずつ出す。source が失敗すれば DAEMON_BIN_UNPLACED を stderr に出して 3 で終わる。
places() {
  # shellcheck disable=SC2016 # 子の bash が展開する
  run --separate-stderr env -i "$@" /bin/bash -c 'set -euo pipefail
SCRIPT_DIR="$1"
source "$1/lib/daemon-bin.sh" || { printf "%s\n" "$DAEMON_BIN_UNPLACED" >&2; exit 3; }
printf "%s\n%s\n%s\n" "$DAEMON_BIN" "$DAEMON_BUILD_LOG" "$GUI_APP"' bash "$SCRIPT_DIR"
}

@test "XDG の値が絶対パスならその下、相対か空白だけなら HOME の下に置く" {
  places HOME=/home/u XDG_CACHE_HOME=/xdg/cache XDG_STATE_HOME=/xdg/state
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = /xdg/cache/agents-daemon/bin/agents-daemon ]
  [ "${lines[1]}" = /xdg/state/agents-daemon/logs/build.log ]
  [ "${lines[2]}" = /home/u/Applications/agent-tasks.app ]
  for v in rel/cache ./c " " ""; do
    places HOME=/home/u "XDG_CACHE_HOME=$v" "XDG_STATE_HOME=$v"
    [ "$status" -eq 0 ]
    [ "${lines[0]}" = /home/u/.cache/agents-daemon/bin/agents-daemon ]
    [ "${lines[1]}" = /home/u/.local/state/agents-daemon/logs/build.log ]
  done
}

@test "HOME が空・未設定・相対で XDG_CACHE_HOME も使えなければ、相対パスを返さずに source を失敗にする" {
  for home in "HOME=" "HOME=rel" "HOME= "; do
    places "$home" XDG_CACHE_HOME=rel
    [ "$status" -eq 3 ]
    [[ "$stderr" == *"cannot locate the agents-daemon binary"* ]]
  done
  places
  [ "$status" -eq 3 ]
}

@test "HOME が無くても XDG の値が絶対パスなら決まり、.app の置き場だけ空にする" {
  places XDG_CACHE_HOME=/xdg/cache
  [ "$status" -eq 0 ]
  # run は末尾の改行を落とすので、state と .app の空の行は残らない
  [ "$output" = /xdg/cache/agents-daemon/bin/agents-daemon ]
  places HOME= XDG_CACHE_HOME=/xdg/cache XDG_STATE_HOME=/xdg/state
  [ "$status" -eq 0 ]
  [ "$output" = $'/xdg/cache/agents-daemon/bin/agents-daemon\n/xdg/state/agents-daemon/logs/build.log' ]
}

@test "置き場を決められなければ、バイナリを呼ぶ hook は stdout に何も出さず理由を stderr に出して exit 0" {
  local hook
  for hook in ensure-daemon ingest-work ingest-task ingest-turn-failure ingest-quota-resume prune-worktrees dream-harvest; do
    run --separate-stderr env -i PATH=/usr/bin:/bin /bin/bash "$SCRIPT_DIR/$hook.sh" </dev/null
    [ "$status" -eq 0 ]
    [ -z "$output" ]
    [[ "$stderr" == *"SKIP"*"cannot locate the agents-daemon binary"* ]]
  done
}

@test "build の script は置き場を決められなければ理由を出して失敗する" {
  local script
  for script in build-daemon build-gui; do
    run --separate-stderr env -i PATH=/usr/bin:/bin /bin/bash "$SCRIPT_DIR/$script.sh" </dev/null
    [ "$status" -eq 1 ]
    [[ "$stderr" == *"ERROR"*"cannot locate the agents-daemon binary"* ]]
    run --separate-stderr env -i PATH=/usr/bin:/bin XDG_CACHE_HOME="$BATS_TEST_TMPDIR/cache" /bin/bash "$SCRIPT_DIR/$script.sh" </dev/null
    [ "$status" -eq 1 ]
    [[ "$stderr" == *"ERROR"*"cannot locate the agents-daemon state"* ]]
  done
}

@test "年の欄が先に効く" {
  run -0 version_older 2026.1231.9 2027.0101.0
  run -1 version_older 2027.0101.0 2026.1231.9
}

# ref_field_cmp A B: 10 進の数の文字列 A と B を、先頭の 0 を落としてから桁数と辞書順で比べる (桁があふれない)。
# A < B なら -1、等しければ 0、A > B なら 1 を出す。
ref_field_cmp() {
  local a="$1" b="$2"
  while [[ "$a" == 0?* ]]; do a=${a#0}; done
  while [[ "$b" == 0?* ]]; do b=${b#0}; done
  if [ "${#a}" -ne "${#b}" ]; then
    [ "${#a}" -lt "${#b}" ] && echo -1 || echo 1
  elif [[ "$a" < "$b" ]]; then
    echo -1
  elif [[ "$a" > "$b" ]]; then
    echo 1
  else
    echo 0
  fi
}

# ref_version_older A B: version_older の仕様 (`.` 区切りの数の列の全順序、足りない欄は 0、数でないか int64 を
# 超える欄があれば 2) を、欄を任意の桁の数として比べて終了コードで返す。空白は入力に混ぜない。
ref_version_older() {
  local -a a b
  local i n x y c
  [ -n "$1" ] && [ -n "$2" ] || return 2
  IFS=. read -ra a <<<"$1"
  IFS=. read -ra b <<<"$2"
  n=${#a[@]}
  [ "${#b[@]}" -gt "$n" ] && n=${#b[@]}
  for ((i = 0; i < n; i++)); do
    x=${a[i]-0}
    y=${b[i]-0}
    [[ "$x" =~ ^[0-9]+$ && "$y" =~ ^[0-9]+$ ]] || return 2
    [ "$(ref_field_cmp "$x" 9223372036854775807)" != 1 ] || return 2
    [ "$(ref_field_cmp "$y" 9223372036854775807)" != 1 ] || return 2
  done
  for ((i = 0; i < n; i++)); do
    c=$(ref_field_cmp "${a[i]-0}" "${b[i]-0}")
    [ "$c" = -1 ] && return 0
    [ "$c" = 1 ] && return 1
  done
  return 1
}

# random_version は RANDOM から version を引いて RV に置く (コマンド置換の subshell は RANDOM の種を引き継がないので使わない)。
random_version() {
  local -a pieces=(0 00 1 9 10 0926 2026 9223372036854775807 9223372036854775808 18446744073709551616 99999999999999999999)
  local n=$((1 + RANDOM % 3)) i
  RV=""
  for ((i = 0; i < n; i++)); do
    RV+="${RV:+.}${pieces[RANDOM % ${#pieces[@]}]}"
  done
}

# stamp_current が真になる stamp のファイルと plugin の version の組では、hook が同じファイルを `$(<file)` で読んで渡す
# daemon_bin_serves も真になる (ensure-daemon が建て直さないと決めたバイナリを、ingest の hook が古いとして飛ばさない)。
@test "stamp_current が真なら、同じ stamp を読んだ daemon_bin_serves も真" {
  local seed stamp version content rc
  local -a tails=($'\n' '' $' \n' $'\n\n' ' ')
  local -a broken=(garbage 1..2 '' .1 1.)
  log_skip() { :; }
  stamp="$BATS_TEST_TMPDIR/stamp"
  for ((seed = 0; seed < 300; seed++)); do
    RANDOM=$seed
    random_version
    content=$RV
    if ((RANDOM % 5 == 0)); then
      content=${broken[RANDOM % ${#broken[@]}]}
    fi
    content+=${tails[RANDOM % ${#tails[@]}]}
    random_version
    version=$RV
    printf '%s' "$content" >"$stamp"
    stamp_current "$stamp" "$version" || continue
    rc=0
    daemon_bin_serves "$(<"$stamp")" "$version" || rc=$?
    if [ "$rc" -ne 0 ]; then
      printf 'seed %s: stamp %q と version %s で stamp_current は真、daemon_bin_serves は %s\n' "$seed" "$content" "$version" "$rc" >&2
      return 1
    fi
  done
}

# version_older は、欄を任意の桁の 10 進の数として比べる全順序と同じ答えを返す。int64 を超える欄は、算術であふれさせて
# 順序を取り違えず、比べられない (2) とする (gui/upgrade.go の newer と同じ規則)。
@test "version_older は欄を任意の桁の数として比べた順序と一致し、int64 を超える欄は比べない" {
  local seed a b want got
  for ((seed = 0; seed < 300; seed++)); do
    RANDOM=$seed
    random_version
    a=$RV
    random_version
    b=$RV
    if [ "$seed" -eq 0 ]; then
      a=1.9223372036854775808
      b=1.1
    fi
    want=0
    ref_version_older "$a" "$b" || want=$?
    got=0
    version_older "$a" "$b" || got=$?
    if [ "$got" -ne "$want" ]; then
      printf 'seed %s: version_older %s %s = %s, want %s\n' "$seed" "$a" "$b" "$got" "$want" >&2
      return 1
    fi
  done
}
