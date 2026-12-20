#!/bin/bash
# daemon-bin.sh
# hook と build の script が共有する、daemon バイナリの置き場、plugin version の解決、stamp との比較。
# source して使う (実行はしない)。source 前に SCRIPT_DIR (hooks/) を設定しておく。
# バイナリの置き場を決められなければ、理由を DAEMON_BIN_UNPLACED に置いて source を非 0 で終える。呼び手は
# `source ... || { log_skip "$DAEMON_BIN_UNPLACED"; exit 0; }` のように受ける。

# shellcheck disable=SC2034
# 以下の定数は source した外部スクリプトから参照される。

# xdg_base NAME FALLBACK: 環境変数 NAME が絶対パスならその値、そうでなければ (未設定、空、空白だけ、相対) $HOME/FALLBACK を
# stdout に出す。$HOME も絶対パスでなければ非 0 (相対パスを返さない)。gui/service.go、hooks/daemon-bin.ts と同じ規則。
xdg_base() {
  local value="${!1-}"
  if [[ "$value" == /* ]]; then
    printf '%s\n' "$value"
    return 0
  fi
  [[ "${HOME-}" == /* ]] || return 1
  printf '%s/%s\n' "$HOME" "$2"
}

# plugin の root。hooks.json は ${CLAUDE_PLUGIN_ROOT} で hook を呼ぶが、hook 自身は
# 環境変数に頼らず自分の位置から解決する (bats から直接呼んでも同じ値になる)。
PLUGIN_ROOT=$(cd "$SCRIPT_DIR/.." && pwd)

# plugin の install 先はバージョンごとに変わるため、バイナリはその外の XDG cache に置く。
# 動作中の daemon は自分の実行ファイルの差し替えを検知して入れ替わるので、置き場は固定にする。
if ! _daemon_cache=$(xdg_base XDG_CACHE_HOME .cache); then
  DAEMON_BIN_UNPLACED="cannot locate the agents-daemon binary: neither XDG_CACHE_HOME nor HOME is an absolute path (HOME='${HOME-}')"
  return 1
fi
DAEMON_BIN_DIR="$_daemon_cache/agents-daemon/bin"
DAEMON_BIN="$DAEMON_BIN_DIR/agents-daemon"
# どの plugin version のソースから建てたかを記録する。plugin を更新したら建て直す合図になる。
DAEMON_STAMP="$DAEMON_BIN_DIR/agents-daemon.version"
# 同時に起きた SessionStart が二重に build しないための lock (mkdir の原子性を使う)。
DAEMON_BUILD_LOCK="$DAEMON_BIN_DIR/.build.lock"
# 以下の state と .app の置き場は、決められなければ空にする。バイナリを呼ぶだけの hook は使わないので、
# source は失敗にせず、使う build の script と ensure-daemon.sh が空を見て止まる。
DAEMON_STATE_DIR=""
if _daemon_state=$(xdg_base XDG_STATE_HOME .local/state); then
  DAEMON_STATE_DIR="$_daemon_state/agents-daemon"
fi
DAEMON_BUILD_LOG="${DAEMON_STATE_DIR:+$DAEMON_STATE_DIR/logs/build.log}"
# go build の失敗印。1 行目が原因、2 行目が建て直すコマンド。次の SessionStart が systemMessage に載せ、
# 建てられたら build の script が消す (go-build.sh)。
DAEMON_BUILD_FAILED="${DAEMON_STATE_DIR:+$DAEMON_STATE_DIR/build.failed}"
GUI_BUILD_FAILED="${DAEMON_STATE_DIR:+$DAEMON_STATE_DIR/build-gui.failed}"

# 依存図のアプリ (gui/、agent-tasks)。バイナリは daemon と同じ cache に置き、起動用の .app は ~/Applications に組む。
# stamp と lock は daemon と別 (macOS 以外や toolchain の無い環境では gui だけ建たない)。
GUI_BIN="$DAEMON_BIN_DIR/agent-tasks"
GUI_STAMP="$DAEMON_BIN_DIR/agent-tasks.version"
GUI_BUILD_LOCK="$DAEMON_BIN_DIR/.build-gui.lock"
GUI_APP=""
if [[ "${HOME-}" == /* ]]; then
  GUI_APP="$HOME/Applications/agent-tasks.app"
fi

# require_state_dir: build の log と失敗印の置き場が決まっていれば 0。決まらなければ理由を DAEMON_BIN_UNPLACED に置いて 1。
require_state_dir() {
  [ -n "$DAEMON_STATE_DIR" ] && return 0
  DAEMON_BIN_UNPLACED="cannot locate the agents-daemon state: neither XDG_STATE_HOME nor HOME is an absolute path (HOME='${HOME-}')"
  return 1
}

# plugin.json の version を stdout に出す。読めなければ非 0。
plugin_version() {
  jq -er '.version' "$PLUGIN_ROOT/.claude-plugin/plugin.json"
}

# trim_space S: S の前後の空白を落として stdout に出す。
trim_space() {
  local s="$1"
  s="${s#"${s%%[![:space:]]*}"}"
  s="${s%"${s##*[![:space:]]}"}"
  printf '%s' "$s"
}

# version_field_ok F: F が 10 進の数で、int64 に収まれば 0。桁あふれは算術にかけず、先頭の 0 を落とした桁数と文字列で見る。
version_field_ok() {
  local f="$1" max=9223372036854775807
  [[ "$f" =~ ^[0-9]+$ ]] || return 1
  while [[ "$f" == 0?* ]]; do f=${f#0}; done
  [ "${#f}" -lt "${#max}" ] && return 0
  # 桁数が同じなら文字列の順が数の順になる。算術の -gt は int64 を超えた値を比べられない。
  # shellcheck disable=SC2071
  [ "${#f}" -eq "${#max}" ] && [[ ! "$f" > "$max" ]]
}

# version_older A B: A が B より古ければ 0、同じか新しければ 1、比べられなければ 2。前後の空白を落とし、欄ごとに 10 進の
# 数として比べる (`0926` を 8 進と読まず、`9` と `10` を文字列順で比べない)。数でない欄か int64 に収まらない欄を
# どちらかが持てば比べられない (gui/upgrade.go の newer と同じ規則)。
version_older() {
  local -a a b
  local i x y n
  local va vb
  va=$(trim_space "$1")
  vb=$(trim_space "$2")
  [ -n "$va" ] && [ -n "$vb" ] || return 2
  IFS=. read -ra a <<<"$va"
  IFS=. read -ra b <<<"$vb"
  # 末尾の `.` (`1.`) は read が空の欄を落とすので、欄の数で弾く。
  [[ "$va" == *. || "$vb" == *. ]] && return 2
  n=${#a[@]}
  [ "${#b[@]}" -gt "$n" ] && n=${#b[@]}
  [ "$n" -gt 0 ] || return 2
  # 比べる前に両方の全部の欄を確かめる (先の欄で決まっても、後ろの欄が数でなければ比べられない)。
  for ((i = 0; i < ${#a[@]}; i++)); do
    version_field_ok "${a[i]}" || return 2
  done
  for ((i = 0; i < ${#b[@]}; i++)); do
    version_field_ok "${b[i]}" || return 2
  done
  for ((i = 0; i < n; i++)); do
    # 欄の数が違うときだけ足りない欄を 0 にする。空の欄 (`2026..0`) は上で数でないとして弾いている。
    x=${a[i]-0}
    y=${b[i]-0}
    if ((10#$x < 10#$y)); then
      return 0
    fi
    if ((10#$x > 10#$y)); then
      return 1
    fi
  done
  return 1
}

# stamp_current FILE VERSION: stamp file があり、その version が VERSION 以上なら 0。無い・古い・読めないなら 1。
# 建て直すかの判断に使う。新しい stamp を古い plugin のソースで上書きしない (update 後に旧 plugin のセッションが
# compact や clear で SessionStart を起こしても、バイナリを古いものへ戻さない)。
stamp_current() {
  local rc=0
  [ -f "$1" ] || return 1
  version_older "$(<"$1")" "$2" || rc=$?
  [ "$rc" -eq 1 ]
}

# daemon_bin_serves STAMP VERSION: cache のバイナリ (STAMP の version から建った) に plugin (VERSION) の hook の
# サブコマンドを渡してよければ 0。stamp が plugin より古いか読めなければ、理由を stderr に 1 行出して 1。
# 古いバイナリはサブコマンドを知らず `unknown command` で exit 1 になりうる。新しいバイナリは知っているので通す
# (update の後も、旧 plugin のまま起動中のセッションの記録を止めない)。log_skip を使うので hook-logger.sh も source する。
# 機能の廃止で hook から呼ぶサブコマンドを消すと、旧 plugin のまま起動中のセッションの hook は、開き直すまで
# `unknown command` の exit 1 になる。廃止でなければサブコマンドと引数は変えずに足すだけにする。
daemon_bin_serves() {
  local stamp="$1" version="$2" rc=0
  version_older "$stamp" "$version" || rc=$?
  case "$rc" in
    1) return 0 ;;
    0) log_skip "binary $stamp is older than plugin $version; waiting for ensure-daemon.sh to rebuild" ;;
    *) log_skip "cannot compare binary stamp '$stamp' with plugin $version" ;;
  esac
  return 1
}
