---------------------------- MODULE BuildLock ----------------------------
(* daemon のバイナリを建てる build (`hooks/build-daemon.sh`) の、mkdir の lock (`hooks/lib/build-lock.sh`) と、バイナリと
   stamp の置き換えを、並行に走る build で写したモデル。build は SessionStart の hook (`hooks/ensure-daemon.sh`) が
   stamp を plugin の version と比べて古いときに起こす。update の直後に古い plugin のまま動くセッションの hook は、古い
   version の build を起こす。

   - lock は mkdir の原子性で取り、取れたら中に pid を書く (2 手)。PidWindow が FALSE なら、この 2 手を 1 ステップにして
     build-lock.sh のコメントが受け入れている窓 (mkdir と pid の間に覗くと残骸と読む) を外す。
   - 取れなければ pid を読み、pid が無いか死んでいれば残骸として rm と rmdir で消して (2 手)、もう 1 度 mkdir する。
     lock を離すのも rm と rmdir (持ち主を確かめない)。
   - SafeStale が TRUE なら、残骸の片付けを別の mkdir の lock (reap) の中で 1 つだけが行い、その中で残骸かを読み直す。
     pid の無い lock は、mkdir した build が死んでいるときだけ残骸とする (実装では mkdir からの経過時間で判定する想定)
     (直し方の案、未実装)。
   - build は lock の中でバイナリを置き、続けて stamp を置く。Recheck が TRUE なら、lock を取った後に stamp を読み直し、
     自分の version より新しければ建てずに離す (直し方の案、未実装)。
   - InitStale が TRUE なら、はじめに死んだ build の lock (pid 入り) が残っている。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  OldBuilds,   \* 古い plugin (version 1) から起きる build
  NewBuilds,   \* 新しい plugin (version 2) から起きる build
  PidWindow,   \* mkdir と pid の書き込みを別のステップにするか
  InitStale,   \* はじめに残骸の lock があるか
  SafeStale,   \* 残骸の片付けを reap の lock の中で読み直して行うか
  Recheck      \* lock を取った後に stamp を読み直すか

Builds == OldBuilds \cup NewBuilds
Ver(b) == IF b \in OldBuilds THEN 1 ELSE 2
Ghost == "ghost"
NoPid == "nopid"

VARIABLES
  dir,       \* lock のディレクトリがあるか
  pidf,      \* lock の中の pid ファイル (NoPid なら無い)
  owner,     \* 今の lock のディレクトリを mkdir した build (ghost: はじめの残骸)
  reap,      \* reap の lock のディレクトリがあるか (SafeStale)
  alive,     \* build の process が生きているか
  pc,        \* build の段
  holding,   \* lock を取ったと思って build を進めている
  stamp,     \* cache の stamp の version
  binVer,    \* cache のバイナリを建てた version
  peak       \* これまでに書いた stamp の最大

vars == <<dir, pidf, owner, reap, alive, pc, holding, stamp, binVer, peak>>

Pcs == {"check", "mk1", "wpid1", "read", "rmpid", "rmdir", "reapmk", "reapchk", "mk2", "wpid2",
        "recheck", "mvbin", "mvstamp", "rel1", "rel2", "done"}

TypeOK ==
  /\ dir \in BOOLEAN
  /\ pidf \in Builds \cup {Ghost, NoPid}
  /\ owner \in Builds \cup {Ghost}
  /\ reap \in BOOLEAN
  /\ alive \in [Builds -> BOOLEAN]
  /\ pc \in [Builds -> Pcs]
  /\ holding \in [Builds -> BOOLEAN]
  /\ stamp \in 0..2 /\ binVer \in 0..2 /\ peak \in 0..2

Init ==
  /\ dir = InitStale
  /\ pidf = IF InitStale THEN Ghost ELSE NoPid
  /\ owner = Ghost
  /\ reap = FALSE
  /\ alive = [b \in Builds |-> TRUE]
  /\ pc = [b \in Builds |-> "check"]
  /\ holding = [b \in Builds |-> FALSE]
  /\ stamp = 0 /\ binVer = 0 /\ peak = 0

Live(x) == x \in Builds /\ alive[x]

\* lock_is_stale。今の実装は pid が無いか死んでいれば残骸。SafeStale は pid の無い lock を、mkdir した build が死んで
\* いるときだけ残骸とする。
Stale ==
  IF SafeStale
    THEN IF pidf = NoPid THEN ~Live(owner) ELSE ~Live(pidf)
    ELSE pidf = NoPid \/ ~Live(pidf)

Goto(b, s) == pc' = [pc EXCEPT ![b] = s]

\* build を終える (exit)。
Finish(b) ==
  /\ pc' = [pc EXCEPT ![b] = "done"]
  /\ alive' = [alive EXCEPT ![b] = FALSE]
  /\ holding' = [holding EXCEPT ![b] = FALSE]

--------------------------------------------------------------------------------
\* ensure-daemon.sh: stamp が plugin の version 以上なら build を起こさない (stamp_current)。
Check(b) ==
  /\ pc[b] = "check"
  /\ IF stamp >= Ver(b) THEN Finish(b) ELSE /\ Goto(b, "mk1") /\ UNCHANGED <<alive, holding>>
  /\ UNCHANGED <<dir, pidf, owner, reap, stamp, binVer, peak>>

\* take_lock の mkdir。PidWindow でなければ pid も同じステップで書く。取れなければ持ち主を読む。
Mkdir(b, from, wpid, after) ==
  /\ pc[b] = from
  /\ IF ~dir
       THEN /\ dir' = TRUE
            /\ owner' = b
            /\ IF PidWindow
                 THEN /\ pidf' = NoPid
                      /\ Goto(b, wpid)
                      /\ UNCHANGED holding
                 ELSE /\ pidf' = b
                      /\ Goto(b, "recheck")
                      /\ holding' = [holding EXCEPT ![b] = TRUE]
            /\ UNCHANGED alive
       ELSE /\ IF after = "skip" THEN Finish(b) ELSE /\ Goto(b, after) /\ UNCHANGED <<alive, holding>>
            /\ UNCHANGED <<dir, owner, pidf>>
  /\ UNCHANGED <<reap, stamp, binVer, peak>>

\* take_lock の pid の書き込み。今ある lock のディレクトリへ書く。
WritePid(b, from) ==
  /\ pc[b] = from
  /\ IF dir THEN pidf' = b ELSE UNCHANGED pidf
  /\ holding' = [holding EXCEPT ![b] = TRUE]
  /\ Goto(b, "recheck")
  /\ UNCHANGED <<dir, owner, reap, alive, stamp, binVer, peak>>

\* lock_is_stale。生きた持ち主なら「ビルド中」として抜ける。
ReadPid(b) ==
  /\ pc[b] = "read"
  /\ IF Stale
       THEN /\ Goto(b, IF SafeStale THEN "reapmk" ELSE "rmpid")
            /\ UNCHANGED <<alive, holding>>
       ELSE Finish(b)
  /\ UNCHANGED <<dir, pidf, owner, reap, stamp, binVer, peak>>

\* release_lock の rm -f pid (今の実装の残骸の片付け)。
RmPid(b) ==
  /\ pc[b] = "rmpid"
  /\ pidf' = NoPid
  /\ Goto(b, "rmdir")
  /\ UNCHANGED <<dir, owner, reap, alive, holding, stamp, binVer, peak>>

\* release_lock の rmdir。中に pid があれば失敗する (ログに残して続ける)。
RmDir(b) ==
  /\ pc[b] = "rmdir"
  /\ dir' = (dir /\ pidf /= NoPid)
  /\ Goto(b, "mk2")
  /\ UNCHANGED <<pidf, owner, reap, alive, holding, stamp, binVer, peak>>

\* SafeStale: reap の lock を mkdir で取る。取れなければ別の build が片付けているので抜ける。
ReapMk(b) ==
  /\ pc[b] = "reapmk"
  /\ IF ~reap
       THEN /\ reap' = TRUE
            /\ Goto(b, "reapchk")
            /\ UNCHANGED <<alive, holding>>
       ELSE /\ Finish(b)
            /\ UNCHANGED reap
  /\ UNCHANGED <<dir, pidf, owner, stamp, binVer, peak>>

\* SafeStale: reap の lock の中で残骸かを読み直し、残骸なら消す。reap の lock を離して mkdir へ。
\* 残骸の持ち主は死んでいて、ほかの片付けは reap の lock で外れ、新しい mkdir はディレクトリがある間は失敗するので、
\* 読み直しから消すまでの間に lock は変わらない。
ReapChk(b) ==
  /\ pc[b] = "reapchk"
  /\ IF dir /\ Stale
       THEN /\ dir' = FALSE
            /\ pidf' = NoPid
       ELSE UNCHANGED <<dir, pidf>>
  /\ reap' = FALSE
  /\ Goto(b, "mk2")
  /\ UNCHANGED <<owner, alive, holding, stamp, binVer, peak>>

--------------------------------------------------------------------------------
\* lock の中の build

\* Recheck: stamp が自分の version より新しければ建てずに離す。同じ version は建て直す (`task install`)。
ReCheck(b) ==
  /\ pc[b] = "recheck"
  /\ Goto(b, IF Recheck /\ stamp > Ver(b) THEN "rel1" ELSE "mvbin")
  /\ UNCHANGED <<dir, pidf, owner, reap, alive, holding, stamp, binVer, peak>>

\* mv "$tmp_bin" "$DAEMON_BIN"。
MvBin(b) ==
  /\ pc[b] = "mvbin"
  /\ binVer' = Ver(b)
  /\ Goto(b, "mvstamp")
  /\ UNCHANGED <<dir, pidf, owner, reap, alive, holding, stamp, peak>>

\* mv "$tmp_stamp" "$DAEMON_STAMP"。
MvStamp(b) ==
  /\ pc[b] = "mvstamp"
  /\ stamp' = Ver(b)
  /\ peak' = IF Ver(b) > peak THEN Ver(b) ELSE peak
  /\ Goto(b, "rel1")
  /\ UNCHANGED <<dir, pidf, owner, reap, alive, holding, binVer>>

\* cleanup の release_lock: rm -f pid。持ち主を確かめない。
Rel1(b) ==
  /\ pc[b] = "rel1"
  /\ pidf' = NoPid
  /\ Goto(b, "rel2")
  /\ UNCHANGED <<dir, owner, reap, alive, holding, stamp, binVer, peak>>

\* cleanup の release_lock: rmdir して終える。
Rel2(b) ==
  /\ pc[b] = "rel2"
  /\ dir' = (dir /\ pidf /= NoPid)
  /\ Finish(b)
  /\ UNCHANGED <<pidf, owner, reap, stamp, binVer, peak>>

Step(b) ==
  \/ Check(b)
  \/ Mkdir(b, "mk1", "wpid1", "read") \/ WritePid(b, "wpid1")
  \/ ReadPid(b) \/ RmPid(b) \/ RmDir(b) \/ ReapMk(b) \/ ReapChk(b)
  \/ Mkdir(b, "mk2", "wpid2", "skip") \/ WritePid(b, "wpid2")
  \/ ReCheck(b) \/ MvBin(b) \/ MvStamp(b) \/ Rel1(b) \/ Rel2(b)

Next == \E b \in Builds : Step(b)

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
\* lock を取ったと思って build を進めているのは高々 1 つ。
OneBuilder == Cardinality({b \in Builds : holding[b]}) <= 1

\* stamp の version は下がらない。
StampMonotone == stamp = peak

\* stamp はバイナリより新しい version を名乗らない (新しい hook のサブコマンドを古いバイナリへ渡さない)。
StampNotAhead == stamp <= binVer

=============================================================================
