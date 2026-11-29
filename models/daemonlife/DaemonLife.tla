---------------------------- MODULE DaemonLife ----------------------------
(* daemon の起動と停止を写したモデル。`daemon --ensure`、daemon の起動 (`RunForeground`)、実行ファイルの差し替えでの
   入れ替わり (`replaceSelf`)、`stop` (`daemonstate.Stop`)、SIGKILL やクラッシュ、PID の使い回しを交錯させる。

   - 起動の排他は daemon.lock の flock (`daemonstate.AcquireLock`)。lock を取れた process だけが PID ファイルを書いて
     tick を回す。取れなければ ErrAlreadyRunning で終わる。
   - `--ensure` は lock を試し、取れたら離してから子を起こす。入れ替わりは後始末 (自分の PID ファイルを消す) の後に
     lock を離し、新しい版を起こして終わる。EnsureHandOver と ReplaceHandOver が TRUE なら、それぞれ lock を離さずに
     子へ渡す (直し方の案、未実装)。
   - SIGTERM は signal.Notify の後は保留の印になり、select のループでだけ読まれる。Notify の前 (lock を取る前後) に
     受けると既定の動作で死ぬ。
   - `stop` は PID ファイルを読み、生きていれば SIGTERM を送り、その pid が死ぬのを待つ。生きていなければ PID ファイルを
     消して「起動していない」で返る。どちらも成功 (exit 0)。
     StopLock が TRUE なら、PID ファイルを消すのは lock を取れたときだけにする (直し方の案)。
     PidToken が TRUE なら、PID ファイルに pid と一緒に process の印 (起動時刻など) を書き、生存の判定で印も比べる
     (直し方の案)。ReuseInGap が FALSE なら、生存の判定と kill の間に pid が使い回されないことを前提にする。
     lock を渡す案のどちらかが TRUE なら (StopChase)、stop は送った相手が終わった後に lock を試し、取れるまで
     PID ファイルを読み直して後継にも送る。
   - process の印は Procs の要素 (起動のたびに新しい要素を使う)。pid は Pids の要素で、空いた pid は別の daemon にも
     daemon でない process (other) にも使い回される。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  NumProcs,     \* daemon の process の数の上限 (起動のたびに 1 つ使う)
  Pids,         \* pid の値
  MaxEnsure,    \* `--ensure` を打つ回数
  MaxReplace,   \* 実行ファイルの差し替えに気づく回数
  MaxCrash,     \* SIGKILL やクラッシュの回数
  MaxReuse,     \* 空いた pid を daemon でない process が使う回数
  StopLock,     \* stop は lock を取れたときだけ PID ファイルを消すか
  PidToken,     \* PID ファイルに process の印を書き、stop の生存の判定で比べるか
  ReuseInGap,   \* stop の生存の判定と kill の間に pid が使い回されうるか
  EnsureHandOver,  \* `--ensure` が lock を離さずに子へ渡すか
  ReplaceHandOver  \* 入れ替わりが lock を離さずに新しい版へ渡すか

\* stop は lock が空くまで後継を追う (lock を渡す案と組で入れる)。
StopChase == EnsureHandOver \/ ReplaceHandOver

Procs == 1..NumProcs
None == 0
\* owner と lock の Procs 以外の値。比べる相手と型をそろえるため数にする。
Free == 0
EnsHolder == NumProcs + 1
Other == NumProcs + 2
NoPid == "nopid"

Phases == {"none", "spawned", "locked", "running", "replacing", "released", "exiting", "exited"}
Alive == {"spawned", "locked", "running", "replacing", "released", "exiting"}

VARIABLES
  phase,     \* daemon の process の段
  pidOf,     \* process の pid
  lineage,   \* process の由来 (`--ensure` が起こした process。入れ替わりの子は親の由来を継ぐ)
  sig,       \* 保留の SIGTERM
  owner,     \* pid を今使っている process (free / other / Procs の要素)
  lock,      \* daemon.lock の持ち主 (free / ensure / Procs の要素)
  pidfile,   \* PID ファイル: [pid, by]。by は書いた process (PidToken なら印として読める)
  ens,       \* `--ensure` の段: idle / held / released
  counts,    \* [ensure, replace, crash, reuse] の回数
  stop,      \* stop の段: idle / read / check / kill / wait / trylock / final / done
  spid,      \* stop が読んだ PID ファイル
  target,    \* stop が SIGTERM を送った process
  signaled,  \* stop が SIGTERM を送ったか
  stopLin,   \* stop を打った時点で生きていた process の由来
  result,    \* stop の結果: none / ok / notrunning / error
  badSignal  \* stop が PID ファイルを書いた daemon でない process へ SIGTERM を送った

vars == <<phase, pidOf, lineage, sig, owner, lock, pidfile, ens, counts, stop, spid, target, signaled, stopLin, result, badSignal>>

NoFile == [pid |-> NoPid, by |-> None]

TypeOK ==
  /\ phase \in [Procs -> Phases]
  /\ pidOf \in [Procs -> Pids \cup {NoPid}]
  /\ lineage \in [Procs -> Procs \cup {None}]
  /\ sig \in [Procs -> BOOLEAN]
  /\ owner \in [Pids -> Procs \cup {Free, Other}]
  /\ lock \in Procs \cup {Free, EnsHolder}
  /\ pidfile \in [pid : Pids \cup {NoPid}, by : Procs \cup {None}]
  /\ ens \in {"idle", "held", "released"}
  /\ stop \in {"idle", "read", "check", "kill", "wait", "trylock", "final", "done"}
  /\ result \in {"none", "ok", "notrunning", "error"}
  /\ badSignal \in BOOLEAN

Init ==
  /\ phase = [p \in Procs |-> "none"]
  /\ pidOf = [p \in Procs |-> NoPid]
  /\ lineage = [p \in Procs |-> None]
  /\ sig = [p \in Procs |-> FALSE]
  /\ owner = [d \in Pids |-> Free]
  /\ lock = Free
  /\ pidfile = NoFile
  /\ ens = "idle"
  /\ counts = [ensure |-> 0, replace |-> 0, crash |-> 0, reuse |-> 0]
  /\ stop = "idle"
  /\ spid = NoFile
  /\ target = None
  /\ signaled = FALSE
  /\ stopLin = {}
  /\ result = "none"
  /\ badSignal = FALSE

StopVars == <<stop, spid, target, signaled, stopLin, result, badSignal>>

\* process p が終わる。pid を空け、lock を持っていれば OS が外す。
Die(p) ==
  /\ phase' = [phase EXCEPT ![p] = "exited"]
  /\ owner' = [owner EXCEPT ![pidOf[p]] = Free]
  /\ lock' = IF lock = p THEN Free ELSE lock

\* ReuseInGap でなければ、stop が生存を確かめてから kill するまでの間の pid は、daemon にも daemon でない process にも
\* 使い回さない。
InGap(d) == ~ReuseInGap /\ stop = "kill" /\ spid.pid = d

\* 新しい daemon の process を空いた pid で起こす (`spawnDetached`)。lin は由来 (None なら自分)、hand は lock を渡すか、
\* parent は起こした後に終わりへ向かう親 (None なら無し)。起こせる process か pid が無ければ起こさない (探索の大きさの上限)。
Spawn(lin, hand, parent) ==
  \E d \in Pids :
    /\ owner[d] = Free
    /\ ~InGap(d)
    /\ \E q \in Procs :
         /\ phase[q] = "none"
         /\ \A r \in Procs : r < q => phase[r] /= "none"
         /\ phase' = IF parent = None THEN [phase EXCEPT ![q] = "spawned"]
                     ELSE [phase EXCEPT ![q] = "spawned", ![parent] = "exiting"]
         /\ pidOf' = [pidOf EXCEPT ![q] = d]
         /\ owner' = [owner EXCEPT ![d] = q]
         /\ lineage' = [lineage EXCEPT ![q] = IF lin = None THEN q ELSE lin]
         /\ lock' = IF hand THEN q ELSE lock

CanSpawn == (\E d \in Pids : owner[d] = Free) /\ (\E q \in Procs : phase[q] = "none")

--------------------------------------------------------------------------------
\* daemon (`RunForeground`)

\* `AcquireLock`。渡された lock ならそのまま持つ。
Acquire(p) ==
  /\ phase[p] = "spawned"
  /\ IF lock = p \/ lock = Free
       THEN /\ phase' = [phase EXCEPT ![p] = "locked"]
            /\ lock' = p
            /\ UNCHANGED owner
       ELSE Die(p)
  /\ UNCHANGED <<pidOf, lineage, sig, pidfile, ens, counts>> /\ UNCHANGED StopVars

\* 設定と rex の確認の後の `WritePIDFile` と signal.Notify。
Start(p) ==
  /\ phase[p] = "locked"
  /\ pidfile' = [pid |-> pidOf[p], by |-> p]
  /\ phase' = [phase EXCEPT ![p] = "running"]
  /\ UNCHANGED <<pidOf, lineage, sig, owner, lock, ens, counts>> /\ UNCHANGED StopVars

\* `RemoveOwnPIDFile`: PID ファイルが自分の pid のときだけ消す。
RemoveOwn(p) == pidfile' = IF pidfile.pid = pidOf[p] THEN NoFile ELSE pidfile

\* select で SIGTERM を読むか、アイドルで自己終了する。cleanup の後に return し、defer で lock を離して終わる。
Shutdown(p) ==
  /\ phase[p] = "running"
  /\ RemoveOwn(p)
  /\ phase' = [phase EXCEPT ![p] = "exiting"]
  /\ UNCHANGED <<pidOf, lineage, sig, owner, lock, ens, counts>> /\ UNCHANGED StopVars

\* select の time.After で実行ファイルの差し替えに気づき、cleanup する。SIGTERM が保留でも Go の select はどちらも選びうる。
NoticeUpdate(p) ==
  /\ phase[p] = "running" /\ counts.replace < MaxReplace
  /\ RemoveOwn(p)
  /\ phase' = [phase EXCEPT ![p] = "replacing"]
  /\ counts' = [counts EXCEPT !.replace = @ + 1]
  /\ UNCHANGED <<pidOf, lineage, sig, owner, lock, ens>> /\ UNCHANGED StopVars

\* `replaceSelf` の lock.Close (ReplaceHandOver でないとき)。
CloseLock(p) ==
  /\ phase[p] = "replacing" /\ ~ReplaceHandOver
  /\ lock' = Free
  /\ phase' = [phase EXCEPT ![p] = "released"]
  /\ UNCHANGED <<pidOf, lineage, sig, owner, pidfile, ens, counts>> /\ UNCHANGED StopVars

\* `replaceSelf` の spawnDetached。新しい版は由来を継ぐ。ReplaceHandOver なら lock を子へ渡す。
SpawnNext(p) ==
  /\ \/ phase[p] = "released"
     \/ phase[p] = "replacing" /\ ReplaceHandOver
  /\ Spawn(lineage[p], ReplaceHandOver, p)
  /\ UNCHANGED <<sig, pidfile, ens, counts>> /\ UNCHANGED StopVars

\* return と defer の後に process が終わる。
Exit(p) ==
  /\ phase[p] = "exiting"
  /\ Die(p)
  /\ UNCHANGED <<pidOf, lineage, sig, pidfile, ens, counts>> /\ UNCHANGED StopVars

\* SIGKILL、panic、起動時の設定や rex の失敗。PID ファイルは残る。
Crash(p) ==
  /\ phase[p] \in {"locked", "running", "replacing", "released", "exiting"}
  /\ counts.crash < MaxCrash
  /\ Die(p)
  /\ counts' = [counts EXCEPT !.crash = @ + 1]
  /\ UNCHANGED <<pidOf, lineage, sig, pidfile, ens>> /\ UNCHANGED StopVars

DaemonStep ==
  \E p \in Procs :
    \/ Acquire(p) \/ Start(p) \/ Shutdown(p) \/ NoticeUpdate(p)
    \/ CloseLock(p) \/ SpawnNext(p) \/ Exit(p) \/ Crash(p)

--------------------------------------------------------------------------------
\* `daemon --ensure` (`ensureDaemon`)

EnsTry ==
  /\ ens = "idle" /\ counts.ensure < MaxEnsure
  /\ counts' = [counts EXCEPT !.ensure = @ + 1]
  /\ IF lock = Free
       THEN /\ lock' = EnsHolder
            /\ ens' = "held"
       ELSE UNCHANGED <<lock, ens>>
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, pidfile>> /\ UNCHANGED StopVars

\* lock.Close (EnsureHandOver でないとき)。
EnsRelease ==
  /\ ens = "held" /\ ~EnsureHandOver
  /\ lock' = Free
  /\ ens' = "released"
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, pidfile, counts>> /\ UNCHANGED StopVars

\* spawnDetached。EnsureHandOver なら lock を子へ渡す。
EnsSpawn ==
  /\ \/ ens = "released"
     \/ ens = "held" /\ EnsureHandOver
  /\ IF CanSpawn THEN Spawn(None, EnsureHandOver, None)
     ELSE /\ lock' = IF lock = EnsHolder THEN Free ELSE lock
          /\ UNCHANGED <<phase, pidOf, owner, lineage>>
  /\ ens' = "idle"
  /\ UNCHANGED <<sig, pidfile, counts>> /\ UNCHANGED StopVars

--------------------------------------------------------------------------------
\* 空いた pid を daemon でない process が使う。
Reuse ==
  /\ counts.reuse < MaxReuse
  /\ \E d \in Pids :
       /\ owner[d] = Free
       /\ ~InGap(d)
       /\ owner' = [owner EXCEPT ![d] = Other]
  /\ counts' = [counts EXCEPT !.reuse = @ + 1]
  /\ UNCHANGED <<phase, pidOf, lineage, sig, lock, pidfile, ens>> /\ UNCHANGED StopVars

--------------------------------------------------------------------------------
\* `stop` (`daemonstate.Stop`)

StopVarsExcept == <<phase, pidOf, lineage, sig, owner, lock, ens, counts>>

\* stop を打つ。この時点で生きている process の由来を覚える。
StopBegin ==
  /\ stop = "idle"
  /\ stopLin' = {lineage[p] : p \in {q \in Procs : phase[q] \in Alive}}
  /\ stop' = "read"
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, lock, pidfile, ens, counts, spid, target, signaled, result, badSignal>>

\* `ReadPIDFile`。
StopRead ==
  /\ stop = "read"
  /\ spid' = pidfile
  /\ stop' = "check"
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, lock, pidfile, ens, counts, target, signaled, stopLin, result, badSignal>>

\* `PIDAlive` (signal 0)。PidToken なら、pid を使っている process が PID ファイルを書いた process かも比べる。
Live(f) ==
  /\ f.pid /= NoPid
  /\ IF PidToken THEN owner[f.pid] = f.by ELSE owner[f.pid] /= Free

\* 生きていなければ PID ファイルを消して返る (StopLock なら lock を試す)。生きていれば kill へ。
StopCheck ==
  /\ stop = "check"
  /\ IF Live(spid)
       THEN /\ stop' = "kill"
            /\ UNCHANGED pidfile
       ELSE IF StopLock
              THEN /\ stop' = "trylock"
                   /\ UNCHANGED pidfile
              ELSE /\ pidfile' = NoFile
                   /\ stop' = IF StopChase THEN "trylock" ELSE "final"
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, lock, ens, counts, spid, target, signaled, stopLin, result, badSignal>>

\* `syscall.Kill(pid, SIGTERM)`。今その pid を使っている process に届く。空いていれば ESRCH で失敗。
StopKill ==
  /\ stop = "kill"
  /\ LET o == owner[spid.pid] IN
       IF o = Free
         THEN /\ stop' = "done"
              /\ result' = "error"
              /\ UNCHANGED <<phase, owner, lock, sig, target, signaled, badSignal>>
         ELSE /\ badSignal' = (badSignal \/ o /= spid.by)
              /\ signaled' = TRUE
              /\ stop' = "wait"
              /\ UNCHANGED result
              /\ IF o = Other
                   THEN /\ target' = None
                        /\ UNCHANGED <<phase, owner, lock, sig>>
                   ELSE /\ target' = o
                        /\ IF phase[o] \in {"spawned", "locked"}
                             THEN /\ Die(o)
                                  /\ UNCHANGED sig
                             ELSE /\ sig' = [sig EXCEPT ![o] = TRUE]
                                  /\ UNCHANGED <<phase, owner, lock>>
  /\ UNCHANGED <<pidOf, lineage, pidfile, ens, counts, spid, stopLin>>

\* 終了を待つ。StopChase でなければ pid が空くまで (`PIDAlive`)。StopChase なら送った process が終わったら lock を試す。
StopWait ==
  /\ stop = "wait"
  /\ IF StopChase
       THEN /\ target = None \/ phase[target] = "exited"
            /\ stop' = "trylock"
       ELSE /\ owner[spid.pid] = Free
            /\ stop' = "final"
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, lock, pidfile, ens, counts, spid, target, signaled, stopLin, result, badSignal>>

\* lock を試す (StopLock か StopChase)。取れたら PID ファイルを消して離し、返る。取れなければ PID ファイルを読み直す。
StopTryLock ==
  /\ stop = "trylock"
  /\ IF lock = Free
       THEN /\ pidfile' = NoFile
            /\ stop' = "done"
            /\ result' = IF signaled THEN "ok" ELSE "notrunning"
       ELSE /\ stop' = "read"
            /\ UNCHANGED <<pidfile, result>>
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, lock, ens, counts, spid, target, signaled, stopLin, badSignal>>

\* 返る。SIGTERM を送っていれば WasRunning、送っていなければ「起動していない」。
StopFinal ==
  /\ stop = "final"
  /\ stop' = "done"
  /\ result' = IF signaled THEN "ok" ELSE "notrunning"
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, lock, pidfile, ens, counts, spid, target, signaled, stopLin, badSignal>>

\* StopTimeout で諦める (error)。
StopTimeout ==
  /\ stop \in {"read", "check", "wait", "trylock"}
  /\ stop' = "done"
  /\ result' = "error"
  /\ UNCHANGED <<phase, pidOf, lineage, sig, owner, lock, pidfile, ens, counts, spid, target, signaled, stopLin, badSignal>>

StopStep == StopBegin \/ StopRead \/ StopCheck \/ StopKill \/ StopWait \/ StopTryLock \/ StopFinal \/ StopTimeout

Next == DaemonStep \/ EnsTry \/ EnsRelease \/ EnsSpawn \/ Reuse \/ StopStep

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
\* 不変条件

\* tick を回す daemon は高々 1 つ。
OneDaemon == Cardinality({p \in Procs : phase[p] = "running"}) <= 1

\* tick を回している daemon が居れば、PID ファイルはその daemon の pid を指す。
PidFileNamesDaemon == \A p \in Procs : phase[p] = "running" => pidfile.pid = pidOf[p]

\* stop が SIGTERM を送る相手は、読んだ PID ファイルを書いた daemon だけ。
SignalOnlyWriter == ~badSignal

\* stop が成功で返ったら、stop を打った時点で生きていた daemon とその入れ替わりの後継は残っていない。後始末を終えて
\* return した process (exiting) は、もう tick を回さず後継も起こさないので数えない。
StopMeansStopped ==
  result \in {"ok", "notrunning"} =>
    \A p \in Procs : lineage[p] \in stopLin => phase[p] \notin Alive \ {"exiting"}

=============================================================================
