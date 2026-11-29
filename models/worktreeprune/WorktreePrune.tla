---------------------------- MODULE WorktreePrune ----------------------------
(* SessionStart の worktree の回収 (`worktree.Run`) と、同じ名前の worktree に入る新しいセッションの交錯を写したモデル。
   worktree は 1 つで、はじめは終わったセッションの lock (PID が死んでいる) が付いている。

   - 回収は `git worktree list` で lock を読み、PID が死んでいれば、最終更新と未コミットの変更を見てから
     `git worktree unlock`、`git worktree remove` を別々に打つ。unlock はそのときの lock を理由に関わらず外す
     (lock が無ければ失敗して回収をやめる)。remove は lock か未コミットの変更があれば拒む (Force でないとき)。
   - 新しいセッション (Claude Code) は worktree に入って使い始め (cwd を置く)、自分の PID で lock を付ける。
     使い始めと lock の順、死んだ lock が付いているときに取り替えるかは Claude Code の挙動で、ここでは確かめていない。
     UseBeforeLock が TRUE なら lock より先に使い始めうる。TakeOver が TRUE なら死んだ lock を自分の lock に取り替える。
     どちらも FALSE なら、lock を付けられたときだけ使い始め、付けられなければ使わない。 *)
EXTENDS Naturals

CONSTANTS
  UseBeforeLock,  \* セッションが lock より先に worktree を使い始めうるか
  TakeOver        \* セッションが死んだ lock を自分の lock に取り替えるか

VARIABLES
  exists,   \* worktree があるか
  lock,     \* lock: none / dead (終わったセッション) / live (動いているセッション)
  dirty,    \* 未コミットの変更があるか
  inUse,    \* 動いているセッションが使っているか
  spc,      \* セッションの段: idle / entered / done
  slocked,  \* セッションが自分の lock を付けたか
  ppc,      \* 回収の段: list / inspect / unlock / remove / done
  removed   \* 回収が remove した

vars == <<exists, lock, dirty, inUse, spc, slocked, ppc, removed>>

TypeOK ==
  /\ exists \in BOOLEAN
  /\ lock \in {"none", "dead", "live"}
  /\ dirty \in BOOLEAN /\ inUse \in BOOLEAN
  /\ spc \in {"idle", "entered", "done"}
  /\ slocked \in BOOLEAN
  /\ ppc \in {"list", "inspect", "unlock", "remove", "done"}
  /\ removed \in BOOLEAN

Init ==
  /\ exists = TRUE
  /\ lock = "dead"
  /\ dirty = FALSE
  /\ inUse = FALSE
  /\ spc = "idle"
  /\ slocked = FALSE
  /\ ppc = "list"
  /\ removed = FALSE

--------------------------------------------------------------------------------
\* 新しいセッション (Claude Code の --worktree で同じ名前に入る)

\* 自分の lock を付ける。lock が無ければ付く。死んだ lock は TakeOver なら取り替え、そうでなければ付けられない。
\* 付けられなければ、使い始めていないセッションは使わずに終わる。
SessLock ==
  /\ spc \in {"idle", "entered"} /\ ~slocked /\ exists
  /\ IF lock = "none" \/ (lock = "dead" /\ TakeOver)
       THEN /\ lock' = "live"
            /\ slocked' = TRUE
            /\ spc' = spc
       ELSE /\ UNCHANGED <<lock, slocked>>
            /\ spc' = IF spc = "idle" THEN "done" ELSE spc
  /\ UNCHANGED <<exists, dirty, inUse, ppc, removed>>

\* worktree を使い始める (cwd を置く)。UseBeforeLock でなければ自分の lock を付けた後だけ。
SessUse ==
  /\ spc = "idle" /\ exists
  /\ slocked \/ UseBeforeLock
  /\ inUse' = TRUE
  /\ spc' = "entered"
  /\ UNCHANGED <<exists, lock, dirty, slocked, ppc, removed>>

\* 使っている worktree に変更を書く。
SessEdit ==
  /\ inUse /\ exists /\ ~dirty
  /\ dirty' = TRUE
  /\ UNCHANGED <<exists, lock, inUse, spc, slocked, ppc, removed>>

--------------------------------------------------------------------------------
\* 回収 (`worktree.Run` の `handle` と `reclaim`)

\* `git worktree list` と PID の生存の判定。動いているセッションの lock なら触らない。
List ==
  /\ ppc = "list"
  /\ ppc' = IF lock = "live" THEN "done" ELSE "inspect"
  /\ UNCHANGED <<exists, lock, dirty, inUse, spc, slocked, removed>>

\* 最終更新と `isDirty`。未コミットの変更があれば残す。最終更新はしきい値を過ぎているとする。
Inspect ==
  /\ ppc = "inspect"
  /\ ppc' = IF dirty THEN "done" ELSE "unlock"
  /\ UNCHANGED <<exists, lock, dirty, inUse, spc, slocked, removed>>

\* `git worktree unlock`。そのときの lock を理由に関わらず外す。lock が無ければ失敗して回収をやめる。
Unlock ==
  /\ ppc = "unlock"
  /\ IF lock = "none"
       THEN /\ ppc' = "done"
            /\ UNCHANGED lock
       ELSE /\ lock' = "none"
            /\ ppc' = "remove"
  /\ UNCHANGED <<exists, dirty, inUse, spc, slocked, removed>>

\* `git worktree remove`。lock か未コミットの変更があれば拒む。
Remove ==
  /\ ppc = "remove"
  /\ IF lock = "none" /\ ~dirty
       THEN /\ exists' = FALSE
            /\ removed' = TRUE
       ELSE UNCHANGED <<exists, removed>>
  /\ ppc' = "done"
  /\ UNCHANGED <<lock, dirty, inUse, spc, slocked>>

Next == SessLock \/ SessUse \/ SessEdit \/ List \/ Inspect \/ Unlock \/ Remove

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
\* 動いているセッションが使っている worktree を消さない。
InUseKept == inUse => exists

=============================================================================
