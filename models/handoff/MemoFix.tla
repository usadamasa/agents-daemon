----------------------------- MODULE MemoFix -----------------------------
(* ファイルの通知で同じメモを受け取った複数のセッションが、メモの件を直す手順を写したモデル。

   - 通知 (FileNotice.tla) はセッションごとに 1 回なので、同じ open のメモは複数のセッションに伝わる (Tell)。
   - Lease が TRUE なら、直し始める前に memo_acted の fixing でメモの着手を取る (parking の Take)。parking/.lock の中で
     status.json とメモを読んでから taken_by を書くので、確かめるのと書くのは 1 ステップ。status は open のまま。
     FALSE なら取らずに直し始め、直し終えてから handed にする。
   - 着手したセッションが終了したら、ほかのセッションが取り直せる (Steal)。終了は、動いている daemon の status.json に
     pane が無いことで見る。
   - rex の外のセッションや claude -p は、生きていても status.json に載らない (Unseen)。SeenCheck が TRUE なら、pane の
     見えるセッションだけが着手を取れる。取った後に生きたまま見えなくなることは無いとする。
   - アプリの操作はメモを別のセッションへ渡す (Hand)。HandCheck が TRUE なら、生きているセッションが着手したメモは
     渡さない。渡された側もメモの件に取りかかるので、直すセッションに数える。FALSE は force を付けて渡す形でもある。
   - Resume が TRUE なら、終了したセッションが同じ会話で生き返り、直しかけの続きをする。
   - model は memo_acted の答えに従うとする。答えを待たずに直す model は、この手順では止められない (NoLease と同じ)。
   - 着手したまま直さずに忘れたセッションは、終了するまで着手を持ち続ける。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Sessions,   \* メモを受け取りうるセッション
  None,       \* 着手したセッションが無い
  Unseen,     \* 生きていても status.json に載らないセッション
  Lease,      \* 直す前に着手を取るか
  Steal,      \* 終了したセッションの着手を取り直せるか
  SeenCheck,  \* pane の見えるセッションだけが着手を取れるか
  Hands,      \* 利用者がアプリでメモを渡すか
  HandCheck,  \* 着手されたメモを渡さないか
  Resume      \* 終了したセッションが生き返るか

VARIABLES
  status, \* メモの status
  holder, \* 着手したセッション (taken_by)
  alive,  \* 生きているセッション
  panes,  \* 最後の status.json に pane のあるセッション
  phase   \* セッションの段

vars == <<status, holder, alive, panes, phase>>

TypeOK ==
  /\ status \in {"open", "handed", "discarded"}
  /\ holder \in Sessions \cup {None}
  /\ alive \subseteq Sessions
  /\ panes \subseteq Sessions
  /\ phase \in [Sessions -> {"idle", "told", "fixing", "fixed", "dropped"}]

\* 始まりは、セッションは動いているが daemon がまだ pane を写していない状態。
Init ==
  /\ status = "open"
  /\ holder = None
  /\ alive = Sessions
  /\ panes = {}
  /\ phase = [s \in Sessions |-> "idle"]

\* s が着手を取れるか。
CanTake(s) ==
  /\ status = "open"
  /\ SeenCheck => s \in panes
  /\ holder \in {None, s} \/ (Steal /\ holder \notin panes)

Tell(s) ==
  /\ s \in alive /\ status = "open" /\ phase[s] = "idle"
  /\ phase' = [phase EXCEPT ![s] = "told"]
  /\ UNCHANGED <<status, holder, alive, panes>>

\* 直し始める。Lease なら着手を取れたときだけ。
Start(s) ==
  /\ s \in alive /\ phase[s] = "told"
  /\ IF Lease THEN CanTake(s) /\ holder' = s ELSE UNCHANGED holder
  /\ phase' = [phase EXCEPT ![s] = "fixing"]
  /\ UNCHANGED <<status, alive, panes>>

\* 直し終えて memo_acted の fixed を呼ぶ。着手を失っていれば (捨てられた、取り直された) 片付けない。
Finish(s) ==
  /\ s \in alive /\ phase[s] = "fixing"
  /\ phase' = [phase EXCEPT ![s] = "fixed"]
  /\ status' = IF status = "open" /\ (~Lease \/ holder = s) THEN "handed" ELSE status
  /\ holder' = IF status' = "open" THEN holder ELSE None
  /\ UNCHANGED <<alive, panes>>

\* 直すのをやめて着手を返す (memo_acted の release)。
Release(s) ==
  /\ Lease
  /\ s \in alive /\ phase[s] = "fixing" /\ status = "open" /\ holder = s
  /\ holder' = None
  /\ phase' = [phase EXCEPT ![s] = "dropped"]
  /\ UNCHANGED <<status, alive, panes>>

\* 利用者がアプリでメモを s へ渡し、s が取りかかる。
Hand(s) ==
  /\ Hands
  /\ s \in alive /\ phase[s] # "fixing" /\ status = "open"
  /\ HandCheck => holder \notin panes
  /\ status' = "handed"
  /\ holder' = None
  /\ phase' = [phase EXCEPT ![s] = "fixing"]
  /\ UNCHANGED <<alive, panes>>

Discard ==
  /\ status = "open"
  /\ status' = "discarded"
  /\ holder' = None
  /\ UNCHANGED <<alive, panes, phase>>

Exit(s) ==
  /\ s \in alive
  /\ alive' = alive \ {s}
  /\ UNCHANGED <<status, holder, panes, phase>>

Revive(s) ==
  /\ Resume
  /\ s \notin alive
  /\ alive' = alive \cup {s}
  /\ UNCHANGED <<status, holder, panes, phase>>

\* daemon の tick が status.json を書く。pane を一覧できなかった tick は書かないので、置かなくてよい。
Tick ==
  /\ panes' = alive \ Unseen
  /\ UNCHANGED <<status, holder, alive, phase>>

Next ==
  \/ \E s \in Sessions : Tell(s) \/ Start(s) \/ Finish(s) \/ Release(s) \/ Hand(s) \/ Exit(s) \/ Revive(s)
  \/ Discard
  \/ Tick

Spec == Init /\ [][Next]_vars

\* メモの件を直しているか直し終えたセッションは高々 1 つ。途中で終了したセッションの直しは残らないので数えない。
OneFixer == Cardinality({s \in Sessions : phase[s] = "fixed" \/ (phase[s] = "fixing" /\ s \in alive)}) <= 1

\* 着手したセッションの終了を daemon が写した後は、伝わったセッションがメモを取れる (着手が残って誰も直せなくならない)。
NotStuck ==
  holder # None /\ holder \notin alive /\ holder \notin panes
    => \A s \in alive \cap panes : phase[s] = "told" => CanTake(s)

=============================================================================
