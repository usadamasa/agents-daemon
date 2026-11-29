---------------------------- MODULE Dismiss ----------------------------
(* 終了したセッションの記録を、終了を確かめてから消す手順 (worklog の Dismiss) と、同じセッションの resume の書き込みの
   交錯を写したモデル。parking の AdoptWork (作業の記録) も同じ形。parking の Adopt と tasklog の Dismiss は記録をタスク
   1 つのファイルにした形で、確認はそのタスクの updated_at と比べ、消すのもそのファイルだけ。tasklog の書き込みは
   ロックを取らないので、タスクの経路で "cas" の案を取るには tasklog の書き込みにもロックが要る。

   - hook は記録を書くたびに updated_at を今の時刻にする (Write)。時刻は clock の整数で写す。
   - daemon の tick は status.json に、書いた時刻と、そのとき pane の見えているセッションを書く (Tick)。
   - 終了の確認 (daemonstate の SessionExited) は、status.json が記録の updated_at より後に書かれていて、そこにセッションの
     pane が無いときに通す (DCheck)。確認は記録のロックの外で行う。
   - Mode が "split" なら今の実装で、確認の後に別のステップで記録を消す (DRemove)。"cas" なら直し方の案で、消すときに
     ロックの中で記録を読み直し、updated_at が確認のときと同じときだけ消す。
   - resume は終了したセッションを生き返らせる。生き返った後の hook の書き込みは Write。 *)
EXTENDS Naturals

CONSTANTS
  Mode,       \* "split" (今の実装) | "cas" (直し方の案)
  MaxWrites,  \* hook の書き込みの回数の上限
  MaxTicks,   \* daemon の tick の回数の上限
  MaxResumes  \* resume の回数の上限

ASSUME Mode \in {"split", "cas"}

VARIABLES
  alive,    \* セッションが生きているか
  rec,      \* 記録があるか
  recAt,    \* 記録の updated_at
  status,   \* status.json: [at, pane]
  clock,    \* 時刻
  writes, ticks, resumes,
  dpc,      \* 消す手順の段: idle / checked / done
  dAt,      \* 確認のときに見た記録の updated_at
  mustKeep, \* 生きている間に hook が書いてから、まだ終了していないか
  removedLive \* 生きているセッションの記録を消したか

vars == <<alive, rec, recAt, status, clock, writes, ticks, resumes, dpc, dAt, mustKeep, removedLive>>

TypeOK ==
  /\ alive \in BOOLEAN /\ rec \in BOOLEAN
  /\ recAt \in Nat /\ clock \in Nat /\ dAt \in Nat
  /\ status \in [at : Nat, pane : BOOLEAN]
  /\ writes \in 0..MaxWrites /\ ticks \in 0..MaxTicks /\ resumes \in 0..MaxResumes
  /\ dpc \in {"idle", "checked", "done"}
  /\ mustKeep \in BOOLEAN /\ removedLive \in BOOLEAN

\* 記録を書いたセッションが終了し、SessionEnd の hook が記録を書いた (時刻 1) 後。status.json はその前 (時刻 0) のもの。
Init ==
  /\ alive = FALSE /\ rec = TRUE /\ recAt = 1
  /\ status = [at |-> 0, pane |-> TRUE]
  /\ clock = 2
  /\ writes = 0 /\ ticks = 0 /\ resumes = 0
  /\ dpc = "idle" /\ dAt = 0
  /\ mustKeep = FALSE /\ removedLive = FALSE

Resume ==
  /\ ~alive /\ resumes < MaxResumes
  /\ alive' = TRUE /\ resumes' = resumes + 1
  /\ UNCHANGED <<rec, recAt, status, clock, writes, ticks, dpc, dAt, mustKeep, removedLive>>

\* 生きているセッションの hook (UserPromptSubmit、Stop、resume の SessionStart) が記録を書く。
Write ==
  /\ alive /\ writes < MaxWrites
  /\ rec' = TRUE /\ recAt' = clock /\ clock' = clock + 1
  /\ writes' = writes + 1
  /\ mustKeep' = TRUE
  /\ UNCHANGED <<alive, status, ticks, resumes, dpc, dAt, removedLive>>

\* 終了する。SessionEnd の hook が記録を書く (記録があるとき)。
Exit ==
  /\ alive
  /\ alive' = FALSE
  /\ IF rec THEN recAt' = clock /\ clock' = clock + 1 ELSE UNCHANGED <<recAt, clock>>
  /\ mustKeep' = FALSE
  /\ UNCHANGED <<rec, status, writes, ticks, resumes, dpc, dAt, removedLive>>

Tick ==
  /\ ticks < MaxTicks
  /\ status' = [at |-> clock, pane |-> alive] /\ clock' = clock + 1
  /\ ticks' = ticks + 1
  /\ UNCHANGED <<alive, rec, recAt, writes, resumes, dpc, dAt, mustKeep, removedLive>>

\* 終了の確認。記録を読み、status.json と見比べる。通らなければ何も消さずに終える。
DCheck ==
  /\ dpc = "idle" /\ rec
  /\ IF status.at > recAt /\ ~status.pane
       THEN dpc' = "checked" /\ dAt' = recAt
       ELSE dpc' = "done" /\ UNCHANGED dAt
  /\ UNCHANGED <<alive, rec, recAt, status, clock, writes, ticks, resumes, mustKeep, removedLive>>

DRemove ==
  /\ dpc = "checked"
  /\ dpc' = "done"
  /\ IF Mode = "split" \/ (rec /\ recAt = dAt)
       THEN rec' = FALSE /\ removedLive' = (removedLive \/ alive)
       ELSE UNCHANGED <<rec, removedLive>>
  /\ UNCHANGED <<alive, recAt, status, clock, writes, ticks, resumes, dAt, mustKeep>>

Next == Resume \/ Write \/ Exit \/ Tick \/ DCheck \/ DRemove

Spec == Init /\ [][Next]_vars

\* 生きているセッションが書いた記録は、そのセッションが終了するまで消えない。
WrittenKept == mustKeep => rec

\* 生きているセッションの記録を消さない。
LiveNotRemoved == ~removedLive

=============================================================================
