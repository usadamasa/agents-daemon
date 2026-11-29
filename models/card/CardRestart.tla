------------------------- MODULE CardRestart -------------------------
(* Card に daemon の停止と起動を足したモデル。Card の状態と動作はそのまま使い、経過の進み方、resume、掃除の順だけを
   daemon の生き死にで広げる。

   - Card の Advance は「生きている間は tick の Touch で経過が 0 のまま」を前提に置く。daemon が止まっている間と、
     起動してから最初の tick (runtime.tick の observeSessions が touchLive を呼ぶ) までは Touch が走らないので、生きている
     セッションの記録も経過が進む (RAdvance)。
   - daemon の起動 (DaemonStart) の後、最初の tick (FirstTick) が生きているセッションの記録の mtime を進める。
   - 今の実装は、起動直後のループで housekeepDue が true (lastHousekeepAt がゼロ) になり、tick より先に掃除を走らせる
     (daemon の Run のループ)。TickFirst が FALSE ならこの順で、掃除は最初の tick を待たない。TRUE なら直し方の案で、
     起動後の掃除は最初の tick の後に限る。
   - resume が経過を 0 にするのは、次の tick の Touch が走るときだけ (Card の Resume は掃除より先に tick が来る前提)。
   - 作業の記録は worklog の Prune が mtime だけで消す。生きているセッションの作業の記録を消したら lostWork を立てる。 *)
EXTENDS Card

CONSTANTS TickFirst  \* 起動後の掃除を最初の tick の後に限るか (直し方の案)

VARIABLES
  daemonUp, \* daemon が動いているか
  ticked,   \* 起動してから tick が 1 回は走ったか
  lostWork  \* 生きているセッションの作業の記録を掃除が消したか

restartVars == <<vars, daemonUp, ticked, lostWork>>
DaemonVars == <<daemonUp, ticked, lostWork>>

RestartTypeOK == TypeOK /\ daemonUp \in BOOLEAN /\ ticked \in BOOLEAN /\ lostWork \in BOOLEAN

RestartInit == Init /\ daemonUp = TRUE /\ ticked = TRUE /\ lostWork = FALSE

\* tick の Touch が走っている状態。
Touching == daemonUp /\ ticked

RAdvance ==
  LET t == Min2(taskAge)
      o == IF alive /\ TouchLive /\ Touching THEN 0 ELSE Min2(openAge)
      w == IF alive /\ Touching THEN 0 ELSE Min2(workAge)
      e == IF alive /\ TouchLive /\ Touching THEN 0 ELSE Min2(edgeAge)
      p == IF prOpen /\ TouchLive /\ Touching THEN 0 ELSE Min2(prAge)
  IN /\ <<t, o, w, e, p>> /= <<taskAge, openAge, workAge, edgeAge, prAge>>
     /\ taskAge' = t /\ openAge' = o /\ workAge' = w /\ edgeAge' = e /\ prAge' = p
     /\ UNCHANGED <<alive, act, tasks, work, edge, taskEdge, prOpen, prEdge, resumes, exitedAllDone, lost>>
     /\ UNCHANGED DaemonVars

RResume ==
  /\ ~alive /\ resumes < MaxResumes
  /\ alive' = TRUE /\ act' = "done"
  /\ resumes' = resumes + 1
  /\ exitedAllDone' = FALSE
  /\ workAge' = 0
  /\ openAge' = IF TouchLive /\ Touching THEN 0 ELSE openAge
  /\ edgeAge' = IF TouchLive /\ Touching THEN 0 ELSE edgeAge
  /\ UNCHANGED <<tasks, work, taskAge, edge, taskEdge, prOpen, prEdge, prAge, lost>>
  /\ UNCHANGED DaemonVars

DaemonStop ==
  /\ daemonUp
  /\ daemonUp' = FALSE /\ ticked' = FALSE
  /\ UNCHANGED <<vars, lostWork>>

DaemonStart ==
  /\ ~daemonUp
  /\ daemonUp' = TRUE
  /\ UNCHANGED <<vars, ticked, lostWork>>

\* 起動後の最初の tick。observeSessions が生きているセッションの記録と open の PR の辺の mtime を進める。
FirstTick ==
  /\ daemonUp /\ ~ticked
  /\ ticked' = TRUE
  /\ openAge' = IF alive /\ TouchLive THEN 0 ELSE openAge
  /\ workAge' = IF alive THEN 0 ELSE workAge
  /\ edgeAge' = IF alive /\ TouchLive THEN 0 ELSE edgeAge
  /\ prAge' = IF prOpen /\ TouchLive THEN 0 ELSE prAge
  /\ UNCHANGED <<alive, act, tasks, work, taskAge, edge, taskEdge, prOpen, prEdge, resumes, exitedAllDone, lost>>
  /\ UNCHANGED <<daemonUp, lostWork>>

\* 掃除は daemon が動いているときだけ。TickFirst なら起動後の最初の tick を待つ。
CanPrune == daemonUp /\ (TickFirst => ticked)

RHousekeep ==
  \/ RAdvance
  \/ /\ CanPrune
     /\ \/ \E t \in Tasks : PruneTask(t) /\ UNCHANGED DaemonVars
        \/ PruneWork /\ lostWork' = (lostWork \/ alive) /\ UNCHANGED <<daemonUp, ticked>>
        \/ (PruneEdge \/ PrunePrEdge \/ Sweep) /\ UNCHANGED DaemonVars

RestartNext ==
  \/ (Prompt \/ Stop \/ Block \/ Approve \/ (\E t \in Tasks : TaskStep(t)) \/ Exit \/ Merge) /\ UNCHANGED DaemonVars
  \/ RResume
  \/ RHousekeep
  \/ DaemonStop \/ DaemonStart \/ FirstTick

RestartSpec == RestartInit /\ [][RestartNext]_restartVars

\* 生きているセッションの作業の記録を保持期間で消さない。
LiveWorkKept == ~lostWork

=============================================================================
