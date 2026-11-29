--------------------------- MODULE TaskUpdate ---------------------------
(* タスクの記録 (tasklog) を、TaskUpdate と TaskList の PostToolUse hook が書き換える手順を写したモデル。TaskLog が
   見る「作成の取りこぼし」ではなく、作った後のタスクの status、blockedBy、削除を追う。

   - Claude Code の tool は実行された時点で本体のタスクを変え、hook はその後に順序の決まらない形で動く。
   - TaskUpdate の hook (tasklog の update) は、deleted なら記録を消し、それ以外は記録を読んで、入力の欄だけを
     書き換えて書く。UpdateMode が "split" なら今の実装で、読むのと書くのが別のステップ (ロック無し)。"locked" なら
     直し方の案で、セッションのロックの中で読んでから書く。記録が無ければ base から作り直す。
   - TaskList の hook (tasklog の sync) は、一覧 (tool が実行された時点の写し) で記録を書く。一覧に無い記録のうち、
     一覧の最大の id より小さいものを消す。SyncMode が "overwrite" なら今の実装で、一覧の status と blockedBy で
     置き換え、記録が無ければ作り直す。"merge" は直し方の案で、status は進む向きにだけ書き、blockedBy は和を取り、
     消した記録の印 (墓標) を残して作り直さない。sync は 1 ステップ (locked の案では update と同じロックの中)。
   - 本体のタスクはどれも作成済みで記録もある状態から始める。status は pending から completed へ進むだけ、blocker の
     a と b は完了しない (一覧の blockedBy に載り続ける)。merge の案はこの 2 つに頼る (README の前提)。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  MaxTasks,   \* タスクの数 (id は 1..MaxTasks)
  MaxOps,     \* TaskUpdate の回数の上限
  MaxLists,   \* TaskList の回数の上限
  UpdateMode, \* "split" | "locked"
  SyncMode    \* "overwrite" | "merge"

ASSUME UpdateMode \in {"split", "locked"} /\ SyncMode \in {"overwrite", "merge"}

Tasks == 1..MaxTasks
Blockers == {"a", "b"}
Ops == {"complete", "delete"} \cup Blockers
St == {"pending", "completed"}

\* 記録。kind は none (無い) / live / tomb (merge の案の墓標)。
Rec == [kind : {"none", "live", "tomb"}, st : St, blk : SUBSET Blockers]
NoRec == [kind |-> "none", st |-> "pending", blk |-> {}]

VARIABLES
  ccSt,  \* 本体のタスクの status: pending / completed / deleted
  ccBlk, \* 本体のタスクの blockedBy
  rec,   \* 記録
  hooks, \* まだ書き終えていない hook
  ops, lists

vars == <<ccSt, ccBlk, rec, hooks, ops, lists>>

Snap == [Tasks -> [st : St \cup {"deleted"}, blk : SUBSET Blockers]]
Hook ==
  [kind : {"update"}, id : Nat, task : Tasks, op : Ops, pc : {"pending", "read"}, read : Rec]
    \cup [kind : {"list"}, id : Nat, snap : Snap]

TypeOK ==
  /\ ccSt \in [Tasks -> St \cup {"deleted"}]
  /\ ccBlk \in [Tasks -> SUBSET Blockers]
  /\ rec \in [Tasks -> Rec]
  /\ hooks \subseteq Hook
  /\ ops \in 0..MaxOps /\ lists \in 0..MaxLists

Init ==
  /\ ccSt = [t \in Tasks |-> "pending"]
  /\ ccBlk = [t \in Tasks |-> {}]
  /\ rec = [t \in Tasks |-> [kind |-> "live", st |-> "pending", blk |-> {}]]
  /\ hooks = {}
  /\ ops = 0 /\ lists = 0

Live(r) == r.kind = "live"

\* hook の id は、作った順に振る (同じ入力の hook を集合の中で分ける)。
NextId == ops + lists

-----------------------------------------------------------------------------
\* model が tool を呼ぶ。本体は実行の時点で変わる。

Update(t, op) ==
  /\ ops < MaxOps /\ ccSt[t] # "deleted"
  /\ CASE op = "complete" -> ccSt[t] = "pending" /\ ccSt' = [ccSt EXCEPT ![t] = "completed"] /\ UNCHANGED ccBlk
       [] op = "delete" -> ccSt' = [ccSt EXCEPT ![t] = "deleted"] /\ UNCHANGED ccBlk
       [] OTHER -> op \notin ccBlk[t] /\ ccBlk' = [ccBlk EXCEPT ![t] = @ \cup {op}] /\ UNCHANGED ccSt
  /\ hooks' = hooks \cup {[kind |-> "update", id |-> NextId, task |-> t, op |-> op, pc |-> "pending", read |-> NoRec]}
  /\ ops' = ops + 1
  /\ UNCHANGED <<rec, lists>>

List ==
  /\ lists < MaxLists
  /\ hooks' = hooks \cup {[kind |-> "list", id |-> NextId, snap |-> [t \in Tasks |-> [st |-> ccSt[t], blk |-> ccBlk[t]]]]}
  /\ lists' = lists + 1
  /\ UNCHANGED <<ccSt, ccBlk, rec, ops>>

-----------------------------------------------------------------------------
\* TaskUpdate の hook

\* 読んだ記録 r に op を当てた記録。墓標 (merge の案) には当てない。無ければ base から作る。
ApplyOp(r, op) ==
  CASE r.kind = "tomb" -> r
    [] op = "delete" -> IF SyncMode = "merge" THEN [r EXCEPT !.kind = "tomb"] ELSE NoRec
    [] OTHER ->
         LET base == IF Live(r) THEN r ELSE [kind |-> "live", st |-> "pending", blk |-> {}]
         IN IF op = "complete" THEN [base EXCEPT !.st = "completed"] ELSE [base EXCEPT !.blk = @ \cup {op}]

\* locked: 読んでから書くまでを 1 ステップ。deleted は読まずに消す。
UpdateLocked(h) ==
  /\ h.kind = "update" /\ h.pc = "pending"
  /\ UpdateMode = "locked" \/ h.op = "delete"
  /\ rec' = [rec EXCEPT ![h.task] = ApplyOp(rec[h.task], h.op)]
  /\ hooks' = hooks \ {h}
  /\ UNCHANGED <<ccSt, ccBlk, ops, lists>>

\* split: 読む。
UpdateRead(h) ==
  /\ h.kind = "update" /\ h.pc = "pending"
  /\ UpdateMode = "split" /\ h.op # "delete"
  /\ hooks' = (hooks \ {h}) \cup {[h EXCEPT !.pc = "read", !.read = rec[h.task]]}
  /\ UNCHANGED <<ccSt, ccBlk, rec, ops, lists>>

\* split: 読んだ写しに op を当てて書く。
UpdateWrite(h) ==
  /\ h.kind = "update" /\ h.pc = "read"
  /\ rec' = [rec EXCEPT ![h.task] = ApplyOp(h.read, h.op)]
  /\ hooks' = hooks \ {h}
  /\ UNCHANGED <<ccSt, ccBlk, ops, lists>>

-----------------------------------------------------------------------------
\* TaskList の hook

Listed(s) == {t \in Tasks : s[t].st # "deleted"}
Max(S) == IF S = {} THEN 0 ELSE CHOOSE x \in S : \A y \in S : y <= x
Later(st1, st2) == IF st1 = "completed" \/ st2 = "completed" THEN "completed" ELSE "pending"

SyncOne(s, t, r) ==
  IF t \in Listed(s)
    THEN IF SyncMode = "overwrite"
           THEN [kind |-> "live", st |-> s[t].st, blk |-> s[t].blk]
           ELSE CASE r.kind = "tomb" -> r
                  [] r.kind = "live" -> [kind |-> "live", st |-> Later(r.st, s[t].st), blk |-> r.blk \cup s[t].blk]
                  [] OTHER -> [kind |-> "live", st |-> s[t].st, blk |-> s[t].blk]
  ELSE IF t < Max(Listed(s)) /\ Live(r)
    THEN IF SyncMode = "overwrite" THEN NoRec ELSE [r EXCEPT !.kind = "tomb"]
  ELSE r

Sync(h) ==
  /\ h.kind = "list"
  /\ rec' = [t \in Tasks |-> SyncOne(h.snap, t, rec[t])]
  /\ hooks' = hooks \ {h}
  /\ UNCHANGED <<ccSt, ccBlk, ops, lists>>

Next ==
  \/ \E t \in Tasks, op \in Ops : Update(t, op)
  \/ List
  \/ \E h \in hooks : UpdateLocked(h) \/ UpdateRead(h) \/ UpdateWrite(h) \/ Sync(h)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
\* hook が全部動き終わった時点の性質

Quiet == hooks = {}

\* 消していないタスクの記録は、本体と同じ status を持つ (古い一覧が後の TaskUpdate を巻き戻さない)。
StatusConverges == Quiet => \A t \in Tasks : ccSt[t] # "deleted" => (Live(rec[t]) /\ rec[t].st = ccSt[t])

\* 消していないタスクの記録は、本体と同じ blockedBy を持つ (並列の TaskUpdate が互いの blocker を失わない)。
BlockedConverges == Quiet => \A t \in Tasks : (ccSt[t] # "deleted" /\ Live(rec[t])) => rec[t].blk = ccBlk[t]

\* 消したタスクの記録は作り直さない。
DeletedStays == Quiet => \A t \in Tasks : ccSt[t] = "deleted" => ~Live(rec[t])

=============================================================================
