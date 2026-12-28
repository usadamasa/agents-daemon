#!/bin/bash
# build-lock.sh
# build-daemon.sh と build-gui.sh が共有する、同時の build を 1 本に絞る lock。source して使う (実行はしない)。
# source 前に BUILD_LOCK (lock に使うディレクトリ) を設定し、hook-logger.sh を source しておく。
#
# lock は mkdir の原子性で取り、持ち主の PID を中に置く。取れなかったときは持ち主が生きているかで「ビルド中」と
# 「残骸」を分ける。pid の無い lock は mkdir と pid の書き込みの間の build のものでありうるので、mkdir から
# LOCK_STALE_MINUTES 分を過ぎたときだけ残骸とする。
# 残骸 (SIGKILL 等で cleanup が走らなかった) の片付けは、別の mkdir の lock (`$BUILD_LOCK.reap`) を取った 1 つの build
# だけが行う。その中で持ち主が最初に覗いたときと同じかを読み直し、同じときだけ lock を `$BUILD_LOCK.stale` へ rename で
# 退かして消し、取り直す。違えば別の build が片付けて取り直した後なので、取らずに抜ける。

# pid の無い lock と reap の lock を残骸とみなすまでの分。どちらも持ち主が数 ms で抜ける区間の印で、
# 2 分を超えて残るのは持ち主が死んだときだけ。
LOCK_STALE_MINUTES=2

# wait_lock が待つ上限の秒。toolchain の取得と冷えた cache の go build が収まる長さにし、
# 持ち主の PID が別のプロセスに使い回されたときに待ち続けないようにする。
LOCK_WAIT_SECONDS=600

# parse_artifact_only ARGS...: build の script の引数を読み、--artifact-only (lock を待つ) なら 1、引数が無ければ
# (lock を取れなければ諦める) 空を stdout に出す。ほかの引数は ERROR にする。黙って読み捨てると、綴りを誤った呼び手が、
# 建っていなくても 0 を受け取る。
parse_artifact_only() {
  case "$*" in
    "") ;;
    --artifact-only) printf '1\n' ;;
    *)
      log_error "unknown arguments: $*"
      return 1
      ;;
  esac
}

take_lock() {
  mkdir "$BUILD_LOCK" 2>/dev/null || return 1
  if ! printf '%s\n' "$$" >"$BUILD_LOCK/pid"; then
    log_error "write failed: $BUILD_LOCK/pid"
    release_lock
    return 1
  fi
}

release_lock() {
  rm -f "$BUILD_LOCK/pid" || log_error "rm failed: $BUILD_LOCK/pid"
  rmdir "$BUILD_LOCK" || log_error "rmdir failed: $BUILD_LOCK"
}

# lock の持ち主の PID を stdout に出す。pid ファイルが無いか形が不正なら空。
lock_holder() {
  local pid=""
  [ -f "$BUILD_LOCK/pid" ] && pid=$(<"$BUILD_LOCK/pid")
  [[ "$pid" =~ ^[0-9]+$ ]] && printf '%s\n' "$pid"
}

# dir_is_old DIR: DIR の mtime から LOCK_STALE_MINUTES 分を過ぎていれば 0。DIR が無ければ 1。
dir_is_old() {
  [ -n "$(find "$1" -maxdepth 0 -mmin "+$LOCK_STALE_MINUTES" 2>/dev/null)" ]
}

lock_is_stale() {
  local pid
  pid=$(lock_holder)
  if [ -z "$pid" ]; then
    dir_is_old "$BUILD_LOCK"
    return
  fi
  ! kill -0 "$pid" 2>/dev/null
}

# reap_and_take SEEN: reap の lock の下で、持ち主が SEEN のままの残骸の lock を片付けて取り直す。取れたら 0。
reap_and_take() {
  local seen="$1" reap="$BUILD_LOCK.reap" grave="$BUILD_LOCK.stale" rc=0
  if ! mkdir "$reap" 2>/dev/null; then
    # reap の lock の残骸は消すだけにして、取り直しは次の build に任せる。
    if dir_is_old "$reap"; then
      log_info "stale $reap; removing it"
      rmdir "$reap" || log_error "rmdir failed: $reap"
    fi
    log_info "another build is removing the stale $BUILD_LOCK; skipping"
    return 1
  fi
  if [ -d "$BUILD_LOCK" ]; then
    if [ "$(lock_holder)" != "$seen" ] || ! lock_is_stale; then
      log_info "another build took $BUILD_LOCK first; skipping"
      rc=1
    elif ! rm -rf "$grave" || ! mv "$BUILD_LOCK" "$grave"; then
      log_error "cannot move $BUILD_LOCK to $grave"
      rc=1
    else
      rm -rf "$grave" || log_error "rm failed: $grave"
    fi
  fi
  if [ "$rc" -eq 0 ] && ! take_lock; then
    log_info "another build took $BUILD_LOCK first; skipping"
    rc=1
  fi
  rmdir "$reap" || log_error "rmdir failed: $reap"
  return "$rc"
}

# lock を取る。別の build が持っていれば INFO を出して非 0 を返す (呼び手は exit 0 で抜ける)。
claim_lock() {
  local seen
  take_lock && return 0
  seen=$(lock_holder)
  if ! lock_is_stale; then
    log_info "another build (pid $(lock_holder)) holds $BUILD_LOCK; skipping"
    return 1
  fi
  log_info "stale lock $BUILD_LOCK (holder pid '$seen' is gone); removing it"
  reap_and_take "$seen"
}

# wait_lock: 別の build が持っていれば、離されるのを待って lock を取る。取れなければ ERROR を出して非 0 を返す。
wait_lock() {
  local -r deadline=$((SECONDS + LOCK_WAIT_SECONDS))
  local missing=0
  take_lock && return 0
  log_info "waiting for another build (pid $(lock_holder)) to release $BUILD_LOCK"
  while [ "$SECONDS" -lt "$deadline" ]; do
    if take_lock || { lock_is_stale && claim_lock; }; then
      return 0
    fi
    # mkdir の直後に持ち主が離したときも lock は無いので、続けて 3 回作れなかったときだけ置き場の問題とみなす。
    if [ -d "$BUILD_LOCK" ]; then
      missing=0
    elif [ $((missing += 1)) -ge 3 ]; then
      log_error "cannot create $BUILD_LOCK"
      return 1
    fi
    sleep 0.2
  done
  log_error "gave up waiting for $BUILD_LOCK (pid $(lock_holder)) after ${LOCK_WAIT_SECONDS}s"
  return 1
}
