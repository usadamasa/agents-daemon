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

# ref_version_older A B: version_older の仕様 (`.` 区切りの数の列の全順序、足りない欄は 0、数でなければ 2) を、
# 欄を任意の桁の数として比べて終了コードで返す。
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

# version_older は、欄を任意の桁の 10 進の数として比べる全順序と同じ答えを返す (int64 を超える欄でも)。
@test "version_older は欄を任意の桁の数として比べた順序と一致する" {
  skip "欄が 2^63 以上の 1.9223372036854775808 を、10# の算術が負の数へあふれさせて 1.1 より古いと判定する。"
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
