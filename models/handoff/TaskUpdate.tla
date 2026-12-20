--------------------------- MODULE TaskUpdate ---------------------------
(* タスクの記録 (tasklog) を、TaskUpdate と TaskList の hook が書き換える手順を写したモデル。TaskLog が見る「作成の
   取りこぼし」ではなく、作った後のタスクの status、blockedBy、削除を追う。

   - Claude Code の tool は実行された時点で本体のタスクを変え、PostToolUse の hook はその後に順序の決まらない形で動く。
     PreToolUse の hook は tool の実行より前に済む。
   - TaskUpdate の hook (tasklog の update) は、deleted なら記録を消し、それ以外は記録を読んで、入力の欄だけを
     書き換えて書く。UpdateMode が "locked" なら今の実装で、セッションのロックの中で読んでから書く。"split" は以前の
     実装で、読むのと書くのが別のステップ (ロック無し)。記録が無ければ base から作り直す。
   - TaskList の hook (tasklog の sync) は、一覧 (tool が実行された時点の写し) の status と blockedBy で記録を置き換える。
     1 ステップ (update と同じロックの中)。
   - SyncMode が "marked" なら今の実装。TaskList の PreToolUse の hook が目印を置き (ListStart)、update の hook は置いてある
     目印の全部に自分のタスクを書き足す。sync は自分の目印に書かれたタスクを一覧で置き換えない。一覧に無い記録は消す
     (このモデルにはタスクの作成が無いので、目印の後に作られた記録を残す規則は TaskLog が持つ)。消した記録の墓標も残し、
     作り直さない。"overwrite" は目印も墓標も無い以前の実装で、一覧に無い記録のうち一覧の最大の id より小さいものを消す。
   - 本体のタスクはどれも作成済みで記録もある状態から始める。status は pending から completed へ進むだけ、blocker の
     a と b は完了しない (一覧の blockedBy に載り続ける)。README の前提。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  MaxTasks,   \* タスクの数 (id は 1..MaxTasks)
  MaxOps,     \* TaskUpdate の回数の上限
  MaxLists,   \* TaskList の回数の上限
  UpdateMode, \* "split" | "locked"
  SyncMode    \* "overwrite" | "marked"

ASSUME UpdateMode \in {"split", "locked"} /\ SyncMode \in {"overwrite", "marked"}

Tasks == 1..MaxTasks
Blockers == {"a", "b"}
Ops == {"complete", "delete"} \cup Blockers
St == {"pending", "completed"}

\* 記録。kind は none (無い) / live / tomb (墓標)。
Rec == [kind : {"none", "live", "tomb"}, st : St, blk : SUBSET Blockers]
NoRec == [kind |-> "none", st |-> "pending", blk |-> {}]

VARIABLES
  ccSt,  \* 本体のタスクの status: pending / completed / deleted
  ccBlk, \* 本体のタスクの blockedBy
  rec,   \* 記録
  hooks, \* まだ書き終えていない PostToolUse の hook
  marks, \* 置いてある目印: id は TaskList の呼び出し、touched は目印の後に update の hook が書いたタスク、ran は tool が実行済みか
  ops, lists

vars == <<ccSt, ccBlk, rec, hooks, marks, ops, lists>>

Snap == [Tasks -> [st : St \cup {"deleted"}, blk : SUBSET Blockers]]
Hook ==
  [kind : {"update"}, id : Nat, task : Tasks, op : Ops, pc : {"pending", "read"}, read : Rec]
    \cup [kind : {"list"}, id : Nat, snap : Snap]
Mark == [id : Nat, touched : SUBSET Tasks, ran : BOOLEAN]

TypeOK ==
  /\ ccSt \in [Tasks -> St \cup {"deleted"}]
  /\ ccBlk \in [Tasks -> SUBSET Blockers]
  /\ rec \in [Tasks -> Rec]
  /\ hooks \subseteq Hook
  /\ marks \subseteq Mark
  /\ ops \in 0..MaxOps /\ lists \in 0..MaxLists

Init ==
  /\ ccSt = [t \in Tasks |-> "pending"]
  /\ ccBlk = [t \in Tasks |-> {}]
  /\ rec = [t \in Tasks |-> [kind |-> "live", st |-> "pending", blk |-> {}]]
  /\ hooks = {} /\ marks = {}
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
  /\ UNCHANGED <<rec, marks, lists>>

Taken(id) == [kind |-> "list", id |-> id, snap |-> [t \in Tasks |-> [st |-> ccSt[t], blk |-> ccBlk[t]]]]

\* overwrite: 目印を置かずに一覧を取る。
List ==
  /\ SyncMode = "overwrite" /\ lists < MaxLists
  /\ hooks' = hooks \cup {Taken(NextId)}
  /\ lists' = lists + 1
  /\ UNCHANGED <<ccSt, ccBlk, rec, marks, ops>>

\* marked: TaskList の PreToolUse の hook が目印を置く。この後に tool が実行されないこと (拒否、失敗) もある。
ListStart ==
  /\ SyncMode = "marked" /\ lists < MaxLists
  /\ marks' = marks \cup {[id |-> NextId, touched |-> {}, ran |-> FALSE]}
  /\ lists' = lists + 1
  /\ UNCHANGED <<ccSt, ccBlk, rec, hooks, ops>>

\* marked: 目印を置いた TaskList の tool が一覧を取る。
ListRun(m) ==
  /\ ~m.ran
  /\ hooks' = hooks \cup {Taken(m.id)}
  /\ marks' = (marks \ {m}) \cup {[m EXCEPT !.ran = TRUE]}
  /\ UNCHANGED <<ccSt, ccBlk, rec, ops, lists>>

-----------------------------------------------------------------------------
\* TaskUpdate の hook

\* 読んだ記録 r に op を当てた記録。墓標には当てない。無ければ base から作る。
ApplyOp(r, op) ==
  CASE r.kind = "tomb" -> r
    [] op = "delete" -> IF SyncMode = "marked" THEN [r EXCEPT !.kind = "tomb"] ELSE NoRec
    [] OTHER ->
         LET base == IF Live(r) THEN r ELSE [kind |-> "live", st |-> "pending", blk |-> {}]
         IN IF op = "complete" THEN [base EXCEPT !.st = "completed"] ELSE [base EXCEPT !.blk = @ \cup {op}]

\* 記録を書いたタスクを、置いてある目印の全部に書き足す (記録を書くのと同じロックの中)。
Touch(t) == marks' = {[m EXCEPT !.touched = @ \cup {t}] : m \in marks}

\* locked: 読んでから書くまでを 1 ステップ。deleted は読まずに消す。
UpdateLocked(h) ==
  /\ h.kind = "update" /\ h.pc = "pending"
  /\ UpdateMode = "locked" \/ h.op = "delete"
  /\ rec' = [rec EXCEPT ![h.task] = ApplyOp(rec[h.task], h.op)]
  /\ hooks' = hooks \ {h}
  /\ Touch(h.task)
  /\ UNCHANGED <<ccSt, ccBlk, ops, lists>>

\* split: 読む。
UpdateRead(h) ==
  /\ h.kind = "update" /\ h.pc = "pending"
  /\ UpdateMode = "split" /\ h.op # "delete"
  /\ hooks' = (hooks \ {h}) \cup {[h EXCEPT !.pc = "read", !.read = rec[h.task]]}
  /\ UNCHANGED <<ccSt, ccBlk, rec, marks, ops, lists>>

\* split: 読んだ写しに op を当てて書く。
UpdateWrite(h) ==
  /\ h.kind = "update" /\ h.pc = "read"
  /\ rec' = [rec EXCEPT ![h.task] = ApplyOp(h.read, h.op)]
  /\ hooks' = hooks \ {h}
  /\ Touch(h.task)
  /\ UNCHANGED <<ccSt, ccBlk, ops, lists>>

-----------------------------------------------------------------------------
\* TaskList の hook

Listed(s) == {t \in Tasks : s[t].st # "deleted"}
Max(S) == IF S = {} THEN 0 ELSE CHOOSE x \in S : \A y \in S : y <= x

\* 一覧 s で、タスク t の記録 r を書き換えた結果。touched は目印の後に update の hook が書いたタスク。
SyncOne(s, touched, t, r) ==
  IF t \in Listed(s)
    THEN IF r.kind = "tomb" \/ (Live(r) /\ t \in touched)
           THEN r
           ELSE [kind |-> "live", st |-> s[t].st, blk |-> s[t].blk]
  ELSE IF Live(r) /\ (SyncMode = "marked" \/ t < Max(Listed(s))) THEN NoRec
  ELSE r

Sync(h) ==
  /\ h.kind = "list"
  /\ LET mine == {m \in marks : m.id = h.id}
     IN /\ rec' = [t \in Tasks |-> SyncOne(h.snap, UNION {m.touched : m \in mine}, t, rec[t])]
        /\ marks' = marks \ mine
  /\ hooks' = hooks \ {h}
  /\ UNCHANGED <<ccSt, ccBlk, ops, lists>>

Next ==
  \/ \E t \in Tasks, op \in Ops : Update(t, op)
  \/ List \/ ListStart
  \/ \E m \in marks : ListRun(m)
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
