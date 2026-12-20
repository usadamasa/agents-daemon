---------------------------- MODULE TaskLog ----------------------------
(* タスクの記録 (tasklog) を PostToolUse hook が書く手順を写したモデル。

   - TaskCreate の hook はそのタスクの記録を書く (tasklog.go の create)。
   - TaskList の hook は tool_response の一覧で全件を同期し直し、一覧に無い記録のうち、一覧の後に作られたかもしれない
     ものを残して消す (tasklog.go の sync)。
   - SyncMode が "marked" なら今の実装。TaskList の PreToolUse の hook が目印を置き (ListStart)、create の hook は置いてある
     目印の全部に自分のタスクを書き足す。sync は一覧に無い記録のうち、自分の目印に書かれたタスクだけを残す。目印が無い
     (PreToolUse の hook が落ちた) ときの実装は "newest" と同じ。
   - "newest" は目印の無い以前の実装。一覧の最大の id より大きい id の記録だけを残す。Claude Code のタスクの id は
     セッションの中で 1 から順に増える整数なので、それは一覧を取った後に TaskCreate が書いたもの。
   - 本体のタスクは、記録に届く hook 無しに消えることがある (Drop)。TaskUpdate (status=deleted) の hook が落ちたときに
     当たる。
   - 同じターンで並列に呼ばれた tool の hook は順序が決まらない (tasklog.go の package doc はタスクが別なら取り合わないとする)。
   一覧は tool が実行された時点のスナップショットで、hook はその後に動く。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  MaxTasks, \* Claude Code がこのセッションで作るタスクの数の上限 (id は 1..MaxTasks)
  MaxLists, \* TaskList の回数の上限
  SyncMode  \* "newest" | "marked"

ASSUME SyncMode \in {"newest", "marked"}

Tasks == 1..MaxTasks

VARIABLES
  ccTasks,  \* Claude Code 本体が持つタスクの集合
  made,     \* 作ったタスクの数 (次の id は made + 1)
  records,  \* tasks/<session>/ に記録があるタスクの集合
  hooks,    \* まだ動いていない PostToolUse の hook の入力の集合
  marks,    \* 置いてある目印: created は目印の後に create の hook が書いたタスク、ran は tool が実行済みか
  lists,
  gone      \* 補助: 一覧を取る前に本体から消え、届く hook も残っていなかったタスク

vars == <<ccTasks, made, records, hooks, marks, lists, gone>>

HookInput == [kind : {"create"}, task : Tasks] \cup [kind : {"list"}, id : Nat, tasks : SUBSET Tasks]
Mark == [id : Nat, created : SUBSET Tasks, ran : BOOLEAN, stale : SUBSET Tasks]

TypeOK ==
  /\ ccTasks \subseteq Tasks
  /\ made \in 0..MaxTasks
  /\ records \subseteq Tasks
  /\ hooks \subseteq HookInput
  /\ marks \subseteq Mark
  /\ lists \in 0..MaxLists
  /\ gone \subseteq Tasks

Init ==
  /\ ccTasks = {} /\ made = 0 /\ records = {} /\ hooks = {} /\ marks = {} /\ lists = 0 /\ gone = {}

\* 一覧の最大の id。空なら 0 (どの記録も「後から作られた」になる)。
Max(S) == IF S = {} THEN 0 ELSE CHOOSE x \in S : \A y \in S : y <= x

\* 本体から消え、記録へ届く hook (create と、t を載せた一覧) が残っていないタスク。
Settled == {t \in 1..made : t \notin ccTasks /\ ~\E h \in hooks :
              (h.kind = "create" /\ h.task = t) \/ (h.kind = "list" /\ t \in h.tasks)}

\* model が TaskCreate を呼ぶ。id は次の整数。hook の入力はそのタスク。
Create ==
  /\ made < MaxTasks
  /\ LET t == made + 1 IN
       /\ ccTasks' = ccTasks \cup {t}
       /\ hooks' = hooks \cup {[kind |-> "create", task |-> t]}
  /\ made' = made + 1
  /\ UNCHANGED <<records, marks, lists, gone>>

\* 本体のタスクが、記録に届く hook 無しに消える。
Drop(t) ==
  /\ t \in ccTasks
  /\ ccTasks' = ccTasks \ {t}
  /\ UNCHANGED <<made, records, hooks, marks, lists, gone>>

\* newest: 目印を置かずに一覧を取る。
List ==
  /\ SyncMode = "newest" /\ lists < MaxLists
  /\ hooks' = hooks \cup {[kind |-> "list", id |-> lists, tasks |-> ccTasks]}
  /\ gone' = gone \cup Settled
  /\ lists' = lists + 1
  /\ UNCHANGED <<ccTasks, made, records, marks>>

\* marked: TaskList の PreToolUse の hook が目印を置く。この後に tool が実行されないこと (拒否、失敗) もある。
ListStart ==
  /\ SyncMode = "marked" /\ lists < MaxLists
  /\ marks' = marks \cup {[id |-> lists, created |-> {}, ran |-> FALSE, stale |-> Settled]}
  /\ lists' = lists + 1
  /\ UNCHANGED <<ccTasks, made, records, hooks, gone>>

\* marked: 目印を置いた TaskList の tool が一覧を取る。
ListRun(m) ==
  /\ ~m.ran
  /\ hooks' = hooks \cup {[kind |-> "list", id |-> m.id, tasks |-> ccTasks]}
  /\ marks' = (marks \ {m}) \cup {[m EXCEPT !.ran = TRUE]}
  /\ gone' = gone \cup m.stale
  /\ UNCHANGED <<ccTasks, made, records, lists>>

\* create の hook: 記録を書き、置いてある目印の全部に書き足す (同じロックの中)。
RunCreate(h) ==
  /\ h.kind = "create"
  /\ hooks' = hooks \ {h}
  /\ records' = records \cup {h.task}
  /\ marks' = {[m EXCEPT !.created = @ \cup {h.task}] : m \in marks}
  /\ UNCHANGED <<ccTasks, made, lists, gone>>

\* list の hook: 一覧のタスクを書き、一覧に無い記録のうち後から作られたかもしれないものを残す。
RunList(h) ==
  /\ h.kind = "list"
  /\ hooks' = hooks \ {h}
  /\ LET mine == {m \in marks : m.id = h.id}
         kept == IF SyncMode = "marked"
                   THEN records \cap UNION {m.created : m \in mine}
                   ELSE {r \in records : r > Max(h.tasks)}
     IN /\ records' = h.tasks \cup kept
        /\ marks' = marks \ mine
  /\ UNCHANGED <<ccTasks, made, lists, gone>>

Next ==
  \/ Create \/ List \/ ListStart
  \/ \E t \in ccTasks : Drop(t)
  \/ \E m \in marks : ListRun(m)
  \/ \E h \in hooks : RunCreate(h) \/ RunList(h)

Spec == Init /\ [][Next]_vars

Quiet == hooks = {}

\* TaskCreate が書いた記録は失われない: hook が全部動き終わった時点で、本体のタスクは全て記録にある
RecordsComplete == Quiet => ccTasks \subseteq records

\* 一覧を取る前に本体から消えたタスクの記録は、その一覧の hook が動いた後に残らない。一覧を取る前に、そのタスクの
\* hook が全部動き終えていた場合に限る (後から届く create の hook は、一覧の後に作られたタスクと見分けられない)。
UnlistedRemoved == Quiet => gone \cap records = {}

=============================================================================
