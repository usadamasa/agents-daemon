#!/bin/bash
set -euo pipefail
# model-check.sh
# models/ の TLA+ のモデルを TLC で全部回す。`task model-check` が呼ぶ。
# cfg ごとに期待 (holds: 反例なし / violated: 反例が出る) を持ち、期待と違えば exit 1 にする。
# 設計を変えるときは、先にモデルへ写して holds のまま通ることを見てから実装する (models/handoff/README.md)。
#
# TLC は標準モジュールを java.io.tmpdir に展開し、探索の状態を -metadir に書く。どちらも ./tmp 配下にする
# (sandbox の中では /var/folders に書けない)。TLC の exit code は 0 が反例なし、12 が不変条件の違反、13 が
# liveness の性質 (PROPERTIES) の違反。
#
# cfg は MODEL_CHECK_JOBS 個 (既定は CPU の数) ずつ並列に回す。cfg ごとの結果を results/ に書かせ、全部が
# 終わってから run 行と突き合わせる。結果の無い cfg は NG にする。

cd "$(dirname "$0")/.."
self="$PWD/scripts/model-check.sh"
tmp="$PWD/tmp/tlc"
list="$tmp/list"
results="$tmp/results"

# check <dir> <module> <cfg> <holds|violated> [slow]
# cfg を 1 つ回し、期待と突き合わせた結果 (ok か ng、秒数、文面) を results/ に書く。並列の worker が呼ぶ。
check() {
  local dir=$1 module=$2 cfg=$3 expect=$4 rc=0 verdict=ok message
  local log="$tmp/$cfg.log" work="$tmp/work/$cfg" jit=""
  # 探索が数秒の cfg は、C2 の compile に使う CPU のほうが探索より多い (全体の CPU 時間が 342 秒から 261 秒に減る)。
  # 探索の長い cfg は C2 が無いと遅くなる (RexWatch.cfg が 48 秒から 67 秒) ので付けない。
  if [ "${5:-}" != slow ]; then
    jit=" -XX:TieredStopAtLevel=1"
  fi
  # 展開先を cfg ごとに分ける。同じ場所へ展開すると、並列の JVM が展開の途中のファイルを読んで parse に失敗する。
  # TLC が metadir の下に作る時刻の名前のディレクトリも、前回の分をここで消す。
  rm -rf "$work"
  mkdir -p "$work"
  SECONDS=0
  # 既定の GC は CPU の数だけスレッドを持ち、並列の JVM どうしで CPU を取り合う (8 並列で全体が 2 倍遅くなった)。
  JAVA_TOOL_OPTIONS="${JAVA_TOOL_OPTIONS:-} -Djava.io.tmpdir=$work -XX:ParallelGCThreads=1$jit" \
    tlc -metadir "$work/states" -config "$dir/$cfg" "$dir/$module.tla" >"$log" 2>&1 || rc=$?
  case "$expect:$rc" in
    holds:0)
      message="反例なし ($(awk '/^[0-9]+ states generated/ {print $1, "states,", $4, "distinct"}' "$log"))"
      ;;
    violated:12)
      message="反例あり ($(awk '/^Error: Invariant/ {print $3}' "$log")、trace は $log)"
      ;;
    violated:13)
      message="反例あり (liveness、trace は $log)"
      ;;
    *)
      verdict=ng
      message="exit $rc (期待 $expect)。log: $log"
      ;;
  esac
  printf '%s\t%s\t%s\n' "$verdict" "$SECONDS" "$message" >"$results/$cfg"
  printf '==> %s/%s (%s、%ss)\n    %s\n' "$dir" "$cfg" "$expect" "$SECONDS" "$message"
}

if [ "${1:-}" = --check ]; then
  shift
  check "$@"
  exit 0
fi

rm -rf "$results"
mkdir -p "$results"
: >"$list"

# run <dir> <module> <cfg> <holds|violated> [slow]
# 回す cfg を一覧に足す。slow は探索が長い (5 秒以上の) cfg に付ける。付けた cfg は先に起こし
# (後ろで起こすと、ほかが終わった後にその 1 つを待つ)、JIT を C1 で止めない。
run() {
  # slow の無い行は - で埋める。行末が空白だと、xargs -L が次の行とつなげて 1 回の呼び出しにする。
  printf '%s %s %s %s %s\n' "$1" "$2" "$3" "$4" "${5:--}" >>"$list"
}

run models/handoff Handoff Handoff.cfg holds
# 取るのと宛先を書くのを別の park set にすると、宛先の無い handed が見える (HandedHasDestination の反例)。
run models/handoff Handoff HandoffSplit.cfg violated
run models/handoff TaskLog TaskLog.cfg holds
# 目印を置かずに一覧の最大の id で消す記録を決めると、一覧の前に消えたタスクのうち一覧の最大の id より大きいものが残る (UnlistedRemoved の反例)。
run models/handoff TaskLog TaskLogNewest.cfg violated
# 選ぶのと told に足すのを 1 回の update で行い、compact の回数が変わっていれば told を空にする形 (hooks/notice.ts)。
run models/handoff FileNotice FileNotice.cfg holds slow
# told を読んでから別のステップで書くと、並列の Read が同じメモを 2 回添える (AtMostOnce の反例)。
run models/handoff FileNotice FileNoticeRace.cfg violated
# compact の後も told が残ると、compact の前に伝えたメモを model が忘れたまま伝え直さない (Informed の反例)。
run models/handoff FileNotice FileNoticeCompact.cfg violated
# compact の回数の記録が最初の tool の呼び出しに遅れると、その呼び出しは伝え直さない (Informed の反例)。
run models/handoff FileNotice FileNoticeLag.cfg violated
# 1 つの tool の結果に添える知らせを 1 つに絞り、メモを添えたらセッションの知らせを次の結果へ回す形 (hooks/tool-notice.ts)。
run models/handoff NoticeOverlap NoticeOverlap.cfg holds
# 2 つの知らせを別々の hook が添えると、1 つの結果に 2 つ重なる (OneGuide の反例)。
run models/handoff NoticeOverlap NoticeOverlapBoth.cfg violated
# セッションの知らせを先にすると、メモの files を触った呼び出しがメモを伝えずに終わる (MemoNotMissed の反例)。
run models/handoff NoticeOverlap NoticeOverlapPeerFirst.cfg violated
# 両方を選んでから片方を捨てると、捨てた知らせが伝えたことになって伝わらない (ToldIsShown の反例)。
run models/handoff NoticeOverlap NoticeOverlapDrop.cfg violated
# 同じメモを受け取ったセッションの 1 つだけが、直す前に着手を取る形 (parking の Take)。見えないセッションは取れない。
run models/handoff MemoFix MemoFix.cfg holds
# 着手を取らずに直すと、同じメモを受け取った 2 つのセッションが両方とも直す (OneFixer の反例、以前の実装)。
run models/handoff MemoFix MemoFixNoLease.cfg violated
# 終了したセッションの着手を取り直せないと、メモを誰も直せなくなる (NotStuck の反例)。
run models/handoff MemoFix MemoFixNoSteal.cfg violated
# status.json に載らないセッションも着手を取れると、生きたまま取り直される (OneFixer の反例)。
run models/handoff MemoFix MemoFixUnseen.cfg violated
# 着手されたメモをアプリから渡すと、渡した先と着手したセッションが両方とも直す (OneFixer の反例、force で受け入れる形)。
run models/handoff MemoFix MemoFixHand.cfg violated
# 取り直された後に、終了したセッションを resume して続きを直す (OneFixer の反例、受け入れた限界)。
run models/handoff MemoFix MemoFixResume.cfg violated
# 結びつけと edge add / edge rm を edges/.lock の中で読んで書く形 (edge パッケージの Bind、Add、Remove)。
run models/handoff EdgeBind EdgeBind.cfg holds
# lock 無しで edge add が読んでから書くと、間に結びついた端点を名前に戻す (BindOnce の反例)。
run models/handoff EdgeBind EdgeBindRaceAdd.cfg violated
# lock 無しで結びつけが読んでから書くと、間に edge rm で消した辺を作り直す (NoResurrect の反例)。
run models/handoff EdgeBind EdgeBindRaceRemove.cfg violated
# hook と companion が work/.lock の中で読んでから自分の欄だけを書く形 (worklog)。liveness も見る。
run models/work Work Work.cfg holds
# lock 無しで読んだ写しを書くと、人が直した subject を hook が戻す (HumanSubjectKept の反例)。
run models/work Work WorkRace.cfg violated
# 同じく、SessionEnd が書いた ended を遅れた Stop や companion が消す (EndedStays の反例)。
run models/work Work WorkRaceEnded.cfg violated
# 同じく、UserPromptSubmit と Stop が交錯して turns の更新を失う (NoLostUpdate の反例)。
run models/work Work WorkRaceTurns.cfg violated
# 掃除が期限を見てから別のステップで消すと、間に resume した hook が書いた記録ごと消す (WrittenKeptByPrune の反例、以前の実装)。
run models/work Work WorkPruneSplit.cfg violated
# 外部の参照の状態を daemon が gh で引いて写しに書き、依存図が merged / closed を完了にする形 (#416)。
run models/refstate RefState RefState.cfg holds
# gh の失敗を closed として写しに書くと、済んでいない参照を完了と見せる (NoFalseComplete の反例)。
run models/refstate RefState RefStateFailAsClosed.cfg violated
# マージせずに閉じた PR、not planned で閉じた issue を済んだ状態と書くと、届いていない参照を完了と見せる (NoFalseComplete の反例)。
run models/refstate RefState RefStateDroppedAsDone.cfg violated
# 写しが open の参照を引き直さないと、マージされた PR がいつまでも完了にならない (EventuallyCompleted の反例)。
run models/refstate RefState RefStateNoRefetch.cfg violated
# 済んだ状態に変わった引き直しのときだけ辺を消すと、済んだ PR へ後から書いた辺が残り続ける (EdgeRemoved の反例、#422)。
run models/refstate RefState RefStateSweepOnTransition.cfg violated
# rex の全列挙で list_blocks の session_not_found を、list の後に閉じた session として読み飛ばす形 (#302)。
run models/rexlist PaneList PaneList.cfg holds
# session_not_found を全列挙の失敗にすると、session を閉じただけで失敗する (FailOnlyWhenDown の反例)。
run models/rexlist PaneList PaneListNoSkip.cfg violated
# 購読を張ってから全列挙し、全列挙と Fill の後に Sync の seq まで当ててから見せる。liveness も見る。
run models/rexwatch RexWatch RexWatch.cfg holds slow
# rex が Sync の seq までの event を欠くと、cache が rex に追いつかない (CatchesUp の反例)。
run models/rexwatch RexWatch RexWatchLossy.cfg violated
# 同じく、Fill の後の drain が w.mu を持ったまま待ち続ける (MutexReleased の反例)。
run models/rexwatch RexWatch RexWatchLossyStall.cfg violated
# 全列挙の直後に公開すると、全列挙より古い event が公開した cache に当たる (NoRegress の反例)。
run models/rexwatch RexWatch RexWatchNoSnapshotSync.cfg violated
# Fill で埋めてすぐ w.mu を離すと、Fill より古い event が公開した cache に当たる (NoRegress の反例)。
run models/rexwatch RexWatch RexWatchNoFillSync.cfg violated
# 全列挙の後に購読を張ると、間の変化を取りこぼす (CatchesUp の反例)。
run models/rexwatch RexWatch RexWatchSnapshotFirst.cfg violated
# daemon の起動と停止。tick を回す daemon は lock で 1 つに絞られる (lock を取れた process だけが PID ファイルを書く)。
run models/daemonlife DaemonLife DaemonLifeNow.cfg holds slow
# stop が lock の外で PID ファイルを消すと、起動した daemon の PID ファイルを消す (PidFileNamesDaemon の反例)。
run models/daemonlife DaemonLife DaemonLifeStaleRemove.cfg violated
# stop が signal 0 だけで生存を読むと、使い回された pid の process へ SIGTERM を送る (SignalOnlyWriter の反例)。
run models/daemonlife DaemonLife DaemonLifePidReuse.cfg violated
# --ensure と入れ替わりが lock を離してから子を起こすと、その間の stop が成功で返る (StopMeansStopped の反例)。
run models/daemonlife DaemonLife DaemonLifeStopGap.cfg violated
# lock の中で PID ファイルを消し、PID ファイルの process の印を比べ、lock を子へ継がせる手順を全部入れた形。stop の生存の判定と kill の間に pid が使い回されない前提で成り立つ。
run models/daemonlife DaemonLife DaemonLifeFixed.cfg holds slow
# 全部入れた形から、lock の中で PID ファイルを消す手順を外す (PidFileNamesDaemon の反例)。
run models/daemonlife DaemonLife DaemonLifeFixedNoLock.cfg violated
# 同じく、PID ファイルの process の印の比べを外す (SignalOnlyWriter の反例)。
run models/daemonlife DaemonLife DaemonLifeFixedNoToken.cfg violated
# 手順を全部入れても、生存の判定と kill の間に pid が使い回されると別の process へ送る (SignalOnlyWriter の反例、受け入れた限界)。
run models/daemonlife DaemonLife DaemonLifeFixedReuseInGap.cfg violated
# 同じく、入れ替わりの lock の受け渡しを外す (StopMeansStopped の反例)。
run models/daemonlife DaemonLife DaemonLifeFixedNoReplaceHandOver.cfg violated
# 同じく、--ensure の lock の受け渡しを外す (StopMeansStopped の反例)。
run models/daemonlife DaemonLife DaemonLifeFixedNoEnsureHandOver.cfg violated
# 日付のファイルを lock 無しで読んで書き直すと、並行の harvest の record を落とす (NoLostRecord の反例)。
run models/harvest Harvest HarvestRace.cfg violated
# 落とした record は --incremental の LastRunTS より前なので、次の harvest も拾わない (FinalComplete の反例)。
run models/harvest Harvest HarvestRaceStays.cfg violated
# --incremental でなければ次の harvest が拾い直す。
run models/harvest Harvest HarvestRaceFull.cfg holds
# harvest の置き場の lock の中で日付のファイルを読んでから書く。
run models/harvest Harvest HarvestLocked.cfg holds
# 退避先を Stat で見てから Rename すると、並行の書き手の Rename が行を捨てる (NoLostLine の反例)。
run models/logrotate LogRotate LogRotateNow.cfg violated
# 同じく、後の Rename が新しい現行のファイルで退避先を上書きする (RotatedKept の反例)。
run models/logrotate LogRotate LogRotateNowOverwrite.cfg violated
# 退避先が在れば失敗する排他の退避 (hard link と現行の名前の削除) にし、失敗したら開いたファイルへ書く。
run models/logrotate LogRotate LogRotateExcl.cfg holds
# 残骸の lock を片付けて取り直すのを別の lock で守らないと、2 つの build が同じ残骸を片付けて両方が取る (OneBuilder の反例)。
run models/buildlock BuildLock BuildLockStale.cfg violated
# 同じく、mkdir と pid の書き込みの間に覗くと両方が取る (OneBuilder の反例、build-lock.sh が受け入れている二重 build)。
run models/buildlock BuildLock BuildLockPidWindow.cfg violated
# lock の中で stamp を読み直さないと、古い plugin の build が新しい stamp を戻す (StampMonotone の反例)。
run models/buildlock BuildLock BuildLockDowngrade.cfg violated
# lock の中で stamp を読み直し、残骸の片付けを reap の lock の中で行う。
run models/buildlock BuildLock BuildLockFixed.cfg holds
# 同じく、stamp の読み直しを外す (StampMonotone の反例)。
run models/buildlock BuildLock BuildLockFixedNoRecheck.cfg violated
# 同じく、残骸の片付けの lock を外すと、lock が 2 本になり stamp が戻る (StampMonotone の反例)。
run models/buildlock BuildLock BuildLockFixedUnsafeStale.cfg violated
# 終了したセッションの完了タスクを作業の記録が消えるまで掃除しない形 (#483)。カードの状態を実装の式で導く。liveness も見る。
run models/card Card Card.cfg holds
# 完了タスクを 24 時間で消すと、全部終えて終了したセッションが終了のカードで図に戻る (NoResurrectedExited の反例)。
run models/card Card CardNoKeep.cfg violated
# 同じく、そのセッションを待つ辺の上流が完了から終了へ変わる (SatisfiedStays の反例)。
run models/card Card CardNoKeepEdge.cfg violated
# tick で mtime を進めないと、生きているセッションの未完了のタスクが 7 日で消える (LiveTaskKept の反例)。
run models/card Card CardNoTouchTask.cfg violated
# 同じく、生きているセッションの辺が 7 日で消える (LiveEdgeKept の反例)。
run models/card Card CardNoTouchEdge.cfg violated
# 同じく、open の PR の辺が 7 日で消える (OpenRefEdgeKept の反例)。
run models/card Card CardNoTouchRef.cfg violated
# 辺の端点の完了タスクも 24 時間で消すと、辺が残っているのに端点の記録が消える (EndpointTaskKept の反例、#502)。
run models/card Card CardNoKeepEndpoint.cfg violated
# 辺の note の #N を、番号の合う端点の参照の repo で補う形 (#551)。合わなければ辺が触れる repo が 1 つのときだけ補う。
# 参照の repo は ref の文字列から取り、状態を引けたかに依らない。
run models/noterepo NoteRepo NoteRepo.cfg holds
# after の端点の repo で補うと、別 repo の PR を待つ辺で #N が after の repo を指す (RefNoteResolves の反例)。
run models/noterepo NoteRepo NoteRepoAfter.cfg violated
# before の端点で補うと、after の参照の番号を書いた note (daemon が導く sid → pr の辺の「PR #N」) が before の repo を指す (RefNoteResolves の反例)。
run models/noterepo NoteRepo NoteRepoBefore.cfg violated
# 両端の参照が同じ番号で別 repo のとき before を選ぶと、after を指した note を before の repo へ送る (NoWrongLink の反例)。
run models/noterepo NoteRepo NoteRepoPreferBefore.cfg violated
# 番号の合わない #N を before の端点の repo で補うと、書き手の repo の issue を指した note を別 repo へ送る (NoWrongUnmatchedLink の反例)。
run models/noterepo NoteRepo NoteRepoFallbackBefore.cfg violated
# 参照の repo を daemon が引いた状態から取ると、状態を引けない PR の番号を書いた note がリンクにならない (RefNoteResolves の反例)。
run models/noterepo NoteRepo NoteRepoViaState.cfg violated
# PR から、その head branch で動くセッションへの辺を、daemon が掃除の前に導き、マージ後も残す形 (#487)。
# セッションが PR の before にある形 (輪になる) では導かない。
# A の branch は 1 分使い回し、写しが済んだ状態の PR を照合するときだけ引き直す (#577)。
run models/prlink PRLink PRLink.cfg holds
# 掃除が導いた辺も消すと、マージで PR がセッションから外れる (PRKept の反例)。
run models/prlink PRLink PRLinkSweepDerived.cfg violated
# 掃除が tick の始めに読んだ辺で消すと、同じ tick で導いた印を付け直した人の辺を消す (PRKept の反例)。
run models/prlink PRLink PRLinkSweepSnapshot.cfg violated
# 取りやめの PR から導くと、掃除が消した辺を次の tick で導き直す (NoDroppedDerived の反例)。
run models/prlink PRLink PRLinkDeriveDropped.cfg violated
# branch を tick ごとに引く形 (使い回しの無い基準)。
run models/prlink PRLink PRLinkEveryTick.cfg holds
# 使い回しの期限の間は branch を引き直さないと、切り替えた直後に初めて引いた済んだ PR が辺ごと消える (PRKept の反例、#577 の修正前)。
run models/prlink PRLink PRLinkStaleBranch.cfg violated
# 初めて引いた tick と open から済んだ状態へ変わった tick だけ引き直すと、マージ後に書いた辺の PR で同じことが起きる (PRKept の反例)。
run models/prlink PRLink PRLinkRefetchFirst.cfg violated
# 済んだ候補の掃除を 1 tick 遅らせても、使い回しが次の tick まで続くと辺ごと消える (PRKept の反例)。
run models/prlink PRLink PRLinkHoldSweep.cfg violated
# 掃除の後に導くと、初めて引いた時点でマージ済みの PR が辺ごと消え、導く元が無くなる (PRKept の反例)。
run models/prlink PRLink PRLinkSweepFirst.cfg violated
# セッションが PR の before にある辺を見ずに導くと、セッションのタスクと PR の間に待ちの輪を作る (NoDaemonLoop の反例)。
run models/prlink PRLink PRLinkNoSelfWait.cfg violated
# 人が消した pr → sid を記録しないと、次の tick で導き直す (NoRederive の反例、#576 の修正前)。
run models/prlink PRLink PRLinkRederive.cfg violated
# アプリの Unlink だけ記録すると、CLI の edge rm で消した組を導き直す (NoRederive の反例、#576 の候補 2)。
run models/prlink PRLink PRLinkDeclineApp.cfg violated
# アプリが導いた辺に Unlink を出さなくても、CLI の edge rm で消した組を導き直す (NoRederive の反例、#576 の候補 3)。
run models/prlink PRLink PRLinkHideDerived.cfg violated
# 辺を消してから lock の外で記録すると、間の tick が導き直す (NoRederive の反例)。
run models/prlink PRLink PRLinkSplitDecline.cfg violated
# 記録で導きを飛ばす間も保持期間を数え直さないと、記録が期限切れになって導き直す (NoRederive の反例)。
run models/prlink PRLink PRLinkNoTouchDecline.cfg violated
# PR を出した記録で、終了したセッションへも導く形 (#575)。掃除の順序、輪になる形、人が外した組の性質と両立する。
run models/prlink PRLink PRLinkRecord.cfg holds
# PR を出した記録を優先し、記録の無い PR だけ生きているセッションの branch で照合する形 (#575)。liveness も見る。
run models/prlink PRAuthor PRAuthor.cfg holds
# 同じ形で、終了したセッションの記録が保持期間で消えても、記録のある間に掃除される PR は出したセッションにつながる。
run models/prlink PRAuthor PRAuthorExpire.cfg holds
# 記録が保持期間で消えた後に初めて候補になった PR は、branch の照合で別のセッションへ導きうる (NoWrongAnchor の反例、受け入れた限界)。
run models/prlink PRAuthor PRAuthorExpireWrong.cfg violated
# 記録の無い PR (web で作った PR) は、branch の照合で別のセッションへ導きうる (NoWrongAnchor の反例、#575 の修正前と同じ)。
run models/prlink PRAuthor PRAuthorUnrecorded.cfg violated
# 生きているセッションの branch だけで照合すると、出したセッションが終了するか別の branch へ移った PR が辺ごと消える (IssuerKept の反例、#575 の修正前)。
run models/prlink PRAuthor PRAuthorLiveAlone.cfg violated
# 同じく、出したセッションが移った後に同じ branch へ入った別のセッションへ導く (NoWrongAnchor の反例、#575 の修正前)。
run models/prlink PRAuthor PRAuthorLiveShared.cfg violated
# 終了したセッションも最後の hook の branch で照合しても、別の branch へ移った後の hook で照合の相手から外れる (IssuerKept の反例、#575 の候補 1)。
run models/prlink PRAuthor PRAuthorHistory.cfg violated
# 合うセッションが複数のとき 1 つを選ぶと、出していないセッションを選びうる (NoWrongAnchor の反例、#575 の候補 3)。
run models/prlink PRAuthor PRAuthorNearest.cfg violated
# 記録だけで導く形。記録の無い PR は導かない代わりに、どの性質も破らない。
run models/prlink PRAuthor PRAuthorRecordOnly.cfg holds
# 導いた辺の before の repo の鍵を、cwd を書いたときに記録へ残す形 (#606)。cwd が変わったときだけ求め、無くなった cwd では求め直さない。
run models/prlink PRRepoKey PRRepoKey.cfg holds
# 導くときに記録の cwd から求めると、終了後に worktree が消えたセッションで鍵が worktree のパスになる (AnchoredRepo の反例、#606 の修正前)。
run models/prlink PRRepoKey PRRepoKeyAtAnchor.cfg violated
# hook のたびに求め直すと、worktree が消えた後の SessionEnd が鍵を worktree のパスで上書きする (AnchoredRepo の反例)。
run models/prlink PRRepoKey PRRepoKeyEveryHook.cfg violated
# cwd が変わったときだけ求めても、worktree へ入った後の hook が来ないまま消えると、SessionEnd が消えた cwd で求める (AnchoredRepo の反例)。
run models/prlink PRRepoKey PRRepoKeyOnCwd.cfg violated
# 生きているセッションの居る worktree を外から消すと、消えた cwd で初めて記録を作るセッションの鍵はパスになる (AnchoredRepo の反例、受け入れた限界)。
run models/prlink PRRepoKey PRRepoKeyRemoveInside.cfg violated
# 終了したセッションの作業をメモへ移すときに記録の cwd から鍵を求めると、worktree が消えたセッションのメモが worktree のパスの repo に入る (MemoRepo の反例)。
run models/prlink PRRepoKey PRRepoKeyAdoptCwd.cfg violated
# 依存図がノードを置くときに記録の cwd からだけ鍵を求めると、worktree が消えたセッションのノードが worktree のパスの列に入る (PlacedRepo の反例)。
run models/prlink PRRepoKey PRRepoKeyPlaceCwd.cfg violated
# 起こした session を spawned-session close で畳む形 (#596)。rex に無ければ印の有無に依らず成功にし、kill に失敗したら
# 数え直す。包みの c()、reaper、利用者が同じ session を閉じる交錯を含める。liveness も見る。
run models/spawnedclose SpawnedClose SpawnedClose.cfg holds
# 印が無ければ rex を数える前に拒否すると、reaper が印を消した後の close が exit 1 になる (FoldedSpawnedIsOk の反例、#596 の修正前)。
run models/spawnedclose SpawnedClose SpawnedCloseNeedsMark.cfg violated
# kill の失敗を数え直さないと、数えた後に別の主体が閉じた session への close が exit 1 になる (ErrOnlyWhenDownOrRefused の反例)。
run models/spawnedclose SpawnedClose SpawnedCloseNoRecount.cfg violated
# 接続の失敗を target not found と読むと、生きた session を「もう無い」と返す (OkMeansGone の反例)。
run models/spawnedclose SpawnedClose SpawnedCloseDownAsGone.cfg violated
# 印を見ずに閉じると、起こしていない session を閉じる (NoKillUnmarked の反例)。
run models/spawnedclose SpawnedClose SpawnedCloseIgnoreMark.cfg violated
# tell が文面を打った後に Enter を送らずに失敗したら、戻さず handed のまま残す。
run models/handoff HandoffTyped HandoffTyped.cfg holds
# 文面を打った後の失敗も open に戻すと、残った文面の Enter と取り直した送信で 2 回届く (AtMostOneDelivery の反例)。
run models/handoff HandoffTyped HandoffTypedRevert.cfg violated
# update をロックの中で読んで書き、墓標を残し、sync は TaskList の目印の後に更新されたタスクを一覧で置き換えない。
run models/handoff TaskUpdate TaskUpdate.cfg holds slow
# 目印を置かずに一覧の値で置き換えると、古い一覧の sync が後の TaskUpdate の completed を巻き戻す (StatusConverges の反例)。
run models/handoff TaskUpdate TaskUpdateStaleList.cfg violated
# 墓標を残さないと、消したタスクの記録を古い一覧の sync が作り直す (DeletedStays の反例)。
run models/handoff TaskUpdate TaskUpdateResurrect.cfg violated
# 同じタスクへの並列の TaskUpdate がロック無しで読んで書き、片方の blocker を失う (BlockedConverges の反例)。
run models/handoff TaskUpdate TaskUpdateRace.cfg violated
# tasks/ のディレクトリの flock を、hook は MkdirAll から rename まで共有で、掃除は排他で取る。
run models/handoff TaskDir TaskDirLock.cfg holds
# lock を取らないと、MkdirAll と CreateTemp の間に掃除が空のディレクトリを消し、hook が記録を落とす (NoLostWrite の反例)。
run models/handoff TaskDir TaskDirNone.cfg violated
# lock の代わりに ENOENT で 1 回やり直す形 (実装していない) は、1 回の書き込みの間に掃除が 1 回しか走らないときだけ成り立つ。
run models/handoff TaskDir TaskDirRetry.cfg holds
# やり直しの間にもう 1 回掃除が走ると落とす (NoLostWrite の反例、やり直す形の限界)。
run models/handoff TaskDir TaskDirRetryTwice.cfg violated
# 終了を確かめてから記録を消すとき、ロックの中で updated_at が確認のときと同じかを見る。
run models/work Dismiss WorkDismiss.cfg holds
# 確認の後に別のステップで消すと、間の resume の書き込みごと消す (WrittenKept の反例)。
run models/work Dismiss WorkDismissSplit.cfg violated
# resume の後、次の tick と最初の hook の前は、生き返ったセッションの記録も消しうる (LiveNotRemoved の反例、受け入れた限界)。
run models/work Dismiss WorkDismissStale.cfg violated
# daemon の停止と起動を足し、起動後の掃除を最初の tick の後に限る (housekeep は直前の tick が pane を一覧できたときだけ消す)。
run models/card CardRestart CardRestart.cfg holds
# 7 日以上止めた後の起動で、掃除が最初の tick より先に走り、生きているセッションの作業の記録を消す (LiveWorkKept の反例)。
run models/card CardRestart CardRestartPruneFirst.cfg violated
# task dismiss で、済んだ PR の辺を消すのと「導かない」の記録を同じロックの中で行う。
run models/prlink PRDismiss PRDismiss.cfg holds
# 辺を消した後、記録を書く前の tick が、どの辺にも無い PR を出した生きているセッションから導く (NoRederive の反例)。
run models/prlink PRDismiss PRDismissSplit.cfg violated
# c() が数えてから閉じるまでの間に足されたタブごと閉じる (NoKillAddedTab の反例、閉じていない窓)。
run models/reapcount ReapCount ReapCountSplit.cfg violated
# 同じく reaper (NoReaperKillAddedTab の反例、閉じていない窓)。
run models/reapcount ReapCount ReapCountReaper.cfg violated
# タブを足すのが spawn だけでも同じ (NoKillAddedTab の反例、閉じていない窓)。
run models/reapcount ReapCount ReapCountSpawnOnly.cfg violated
# c()、reaper、spawn が同じロックを取る形 (未実装)。spawn の足したタブは巻き込まない。
run models/reapcount ReapCount ReapCountSpawnLock.cfg holds
# ロックを取っても、利用者が rex の画面から足すタブは巻き込む (NoKillAddedTab の反例、ロックで閉じられない窓)。
run models/reapcount ReapCount ReapCountLockUser.cfg violated
# rex が「block の数が今も同じなら閉じる」を 1 回で受ける形 (rex に無い操作)。
run models/reapcount ReapCount ReapCountAtomic.cfg holds
# 作業を渡す操作と系譜の記録、待ちの辺。渡し返しと待ちの輪は防げないので、読む側が見せる。
run models/lineage Lineage Lineage.cfg holds slow
# 生きているセッションへの park hand で、渡した作業が呼んだセッションへ戻る (NoReturn の反例)。
run models/lineage Lineage LineageNoReturn.cfg violated
# 一覧が渡し返した先に印を付けないと、戻ったことが見えない (ReturnShown の反例)。
run models/lineage Lineage LineageUnmarked.cfg violated
# tell は記録を残さないので、tell での渡し返しは一覧に出ない (ToldReturnShown の反例、受け入れた限界)。
run models/lineage Lineage LineageTellBack.cfg violated
# 待ちの辺はセッションが自由に書くので、完了していない輪ができる (NoWaitLoop の反例)。
run models/lineage Lineage LineageNoWaitLoop.cfg violated
# 依存図が輪を止まっていると見せないと、誰も進めないことが見えない (WaitLoopShown の反例)。
run models/lineage Lineage LineageWaitLoopHidden.cfg violated

jobs=${MODEL_CHECK_JOBS:-$(getconf _NPROCESSORS_ONLN)}
failed=0
SECONDS=0
{
  awk '$5 == "slow"' "$list"
  awk '$5 != "slow"' "$list"
} | xargs -P "$jobs" -L 1 "$self" --check || failed=1

elapsed=$SECONDS
total=0
ng=0
times="$tmp/times"
: >"$times"
while read -r dir _ cfg _; do
  total=$((total + 1))
  if [ -e "$results/$cfg" ]; then
    IFS=$'\t' read -r verdict seconds message <"$results/$cfg"
    printf '%s %s\n' "$seconds" "$cfg" >>"$times"
  else
    verdict=ng
    message="結果が無い (worker が途中で終わった)"
  fi
  if [ "$verdict" != ok ]; then
    printf 'NG: %s/%s: %s\n' "$dir" "$cfg" "$message"
    ng=$((ng + 1))
    failed=1
  fi
done <"$list"

# slow を付ける cfg を見直せるよう、時間のかかった cfg を出す。
printf '時間のかかった cfg:\n'
sort -rn "$times" | head -n 5 | awk '{printf "    %ss %s\n", $1, $2}'
printf '%s cfg、NG %s、%ss (並列 %s)\n' "$total" "$ng" "$elapsed" "$jobs"

exit "$failed"
