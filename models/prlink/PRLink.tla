----------------------------- MODULE PRLink -----------------------------
(* PR を出したセッションと、その PR の参照のノードを結ぶ辺 (pr:P → sid:A) を daemon が導く手順を写したモデル (#487)。
   辺は「P が済まないと A の作業を終えられない」を表し、依存図では A の最後のタスクへつながる。

   - PR P の参照は、渡す側が書く辺 pr:P → task:H/1 (prTask) の端点に出る。H は渡した側のセッション。
   - A は P の head branch で作業するセッション。A 自身が P のマージを待つタスクを持つと、辺 pr:P → task:A/1
     (prOwn) が書かれうる。向きは導く辺と同じなので輪にならない。
   - A (sid:A か A のタスク) を before、P を after に持つ辺 (selfBefore) は、導く辺と輪になる。以前の手順で
     人が書いた sid:A → pr:P がこの形になる。
   - daemon の tick の引き直し (refpoll の Refresh) を 1 ステップにする。写しが無いか open なら gh で引き直し
     (状態と head branch を一緒に写す)、導き (Anchor) と、輪になった導いた辺の除去 (Unanchor) と、済んだ参照を
     before に持つ辺の掃除 (Sweep) をこの順に行う。gh の失敗と写しの保持期間は models/refstate が持つので、ここでは
     引き直しはいつも成功する。
   - 導きは、写しが head branch を持ち (写しがある)、P がどこかの辺の端点にあり、生きているセッションのうち repo と
     branch の合うものが A だけで、selfBefore が無いとき pr:P → sid:A を書く (印 derived 付き)。人が書いた同じ組の
     辺 (manual) があれば印を付け直す。edges/.lock の中で読んで書くので、`edge add` との交錯は 1 ステップで足りる。
   - 掃除は、P が済んだら P を before に持つ辺を消す。KeepDerived が TRUE なら導いた辺は残す (マージ後も P が A に
     つながったまま残る)。FALSE の変種は導いた辺も消す (性質を破る壊れたモデル)。SweepLocked が TRUE なら掃除は
     edges/.lock の中で辺を読み直してから消す。FALSE の変種は tick の始めに読んだ辺で消し、同じ tick で印を付け直した
     辺を人の辺として消す (性質を破る壊れたモデル)。
   - P がマージされずに閉じられる (取りやめ、closed) と、掃除は tick の始めに読んだ辺のうち導いた辺だけを消す
     (人の辺は付け替えるか外すまで残す)。SkipDropped が TRUE なら取りやめの P からは導かない。FALSE の変種は
     導いては次の tick で消すのを繰り返す (性質を破る壊れたモデル)。
   - daemon が見る A の branch は、git で引いた結果 (seen) を使い回した値になりうる (#577)。引くのは導く候補の PR が
     あり A が生きている tick だけ。使い回しの期限 (locateTTL) が切れるのは Expire、ほかの PR の照合で A の cwd を
     引くのは OtherLocate。Locate が引き直す時期を決める。
       "tick":  tick ごとに引く (使い回さない)。
       "ttl":   期限が切れたときだけ引く (#577 の修正前の実装)。
       "first": 加えて、P を初めて引いた tick と open から済んだ状態へ変わった tick に引く (issue の候補 1)。
       "done":  加えて、写しが済んだ状態の P を照合する tick に引く (掃除される直前の照合)。
   - HoldSweep が TRUE の変種は、写しが済んだ状態の P が導く候補の間、掃除を 1 tick 遅らせる (issue の候補 2)。
   - DeriveFirst が FALSE の変種は、掃除の後に導く (性質を破る壊れたモデル)。
   - CheckSelfWait が FALSE の変種は、selfBefore を見ずに導き、導いた辺も消さない (性質を破る壊れたモデル)。
   - 人 (渡す側、A 自身) は辺をいつでも書き消しうる。pr:P → sid:A を消す経路は CLI の `edge rm` とアプリの Unlink
     (中身は同じ `edge rm`) の 2 つ (#576)。Decline に入る経路で消すと、その組を「導かない」と記録し (declined)、
     導きは記録のある組を飛ばす。人が同じ組を `edge add` すると記録を外す。
       Decline = {}:             記録しない (#576 の修正前。条件が揃えば次の tick で導き直す)。
       Decline = {"app"}:        アプリの Unlink だけ記録する (issue の候補 2)。
       Decline = {"cli", "app"}: どちらの経路でも記録する (issue の候補 1)。
   - HideDerived が TRUE の変種は、アプリが導いた辺に Unlink を出さない (issue の候補 3)。
   - SplitDecline が TRUE の変種は、辺を消してから別のステップで記録する (lock の外で記録する壊れたモデル)。
   - 記録は保持期間で消える (ForgetDecline)。TouchDecline が TRUE なら、導きが記録で飛ばした tick に保持期間を
     数え直すので、導く条件が揃っている間は消えない。FALSE の変種はいつでも消える (性質を破る壊れたモデル)。
   - ByRecord が TRUE の変種は、A が P を出した記録で導く (#575)。A の branch も生きているかも問わない。記録の
     保持期間と、記録の無い PR の照合の相手は PRAuthor が持つ。加えて、P がどの辺にも無くても、A が生きている間は
     写しを待たずに導く (#610)。終了した A からは、辺に無い P へ導かない。 *)
EXTENDS Naturals

CONSTANTS
  DeriveFirst,    \* 掃除の前に導くか
  CheckSelfWait,  \* 輪になる辺 (selfBefore) を見るか
  KeepDerived,    \* 掃除で導いた辺を残すか
  SweepLocked,    \* 掃除が edges/.lock の中で辺を読み直すか
  SkipDropped,    \* 取りやめの P から導かないか
  Locate,         \* A の branch を引き直す時期 ("tick" / "ttl" / "first" / "done")
  HoldSweep,      \* 済んだ候補の掃除を 1 tick 遅らせるか
  Decline,        \* 「導かない」を記録する、人が辺を消す経路 ({"cli", "app"} の部分集合)
  HideDerived,    \* アプリが導いた辺に Unlink を出さないか
  SplitDecline,   \* 辺を消すのと記録を別のステップで行うか
  TouchDecline,   \* 記録で導きを飛ばした tick に記録の保持期間を数え直すか
  ByRecord,       \* A が P を出した記録で導くか (#575、照合の相手の選び方は PRAuthor が持つ)
  MaxOps          \* 人の操作の回数

ASSUME Locate \in {"tick", "ttl", "first", "done"}
ASSUME Decline \subseteq {"cli", "app"}

None == "none"
Done == {"merged"}
Dropped == "closed"

VARIABLES
  remote,     \* GitHub の側の P の状態
  cache,      \* refs/ の写し (状態と head branch)。無ければ None
  live,       \* A が生きているか
  onBranch,   \* A の cwd が P の head branch か
  seen,       \* daemon が前に引いた A の branch が P の head branch か
  fresh,      \* seen が使い回しの期限内か
  held,       \* 前の tick で済んだ候補の掃除を遅らせたか
  prTask,     \* 辺 pr:P → task:H/1
  prOwn,      \* 辺 pr:P → task:A/1
  selfBefore, \* A を before、P を after に持つ辺 (sid:A → pr:P か task:A/x → pr:P)
  prSid,      \* 辺 pr:P → sid:A。none / derived (daemon が導いた) / manual (人が書いた)
  ops,        \* 人の操作の数
  chance,     \* 掃除する tick の始めに導く条件が揃ったことがあるか (履歴)
  humanRm,    \* 人が pr:P → sid:A を消したことがあるか (履歴)
  loopSeen,   \* selfBefore が書かれたことがあるか (履歴)
  daemonLoop, \* tick の終わりに、導いた辺が selfBefore と輪を作っていたことがあるか (履歴)
  declined,   \* 組 (pr:P, sid:A) の「導かない」の記録があるか
  pending,    \* 辺を消した後、記録をまだ書いていないか (SplitDecline の変種だけ)
  rmHeld      \* 人が pr:P → sid:A を消してから、同じ組を書き直しも記録の期限切れも無いか (履歴)

vars == <<remote, cache, live, onBranch, seen, fresh, held, prTask, prOwn, selfBefore, prSid, ops, chance, humanRm,
          loopSeen, daemonLoop, declined, pending, rmHeld>>

Decl == <<declined, pending, rmHeld>>

TypeOK ==
  /\ remote \in {"open", "merged", Dropped}
  /\ cache \in {None, "open", "merged", Dropped}
  /\ live \in BOOLEAN
  /\ onBranch \in BOOLEAN
  /\ seen \in BOOLEAN
  /\ fresh \in BOOLEAN
  /\ held \in BOOLEAN
  /\ prTask \in BOOLEAN
  /\ prOwn \in BOOLEAN
  /\ selfBefore \in BOOLEAN
  /\ prSid \in {None, "derived", "manual"}
  /\ ops \in 0..MaxOps
  /\ chance \in BOOLEAN
  /\ humanRm \in BOOLEAN
  /\ loopSeen \in BOOLEAN
  /\ daemonLoop \in BOOLEAN
  /\ declined \in BOOLEAN
  /\ pending \in BOOLEAN
  /\ rmHeld \in BOOLEAN

\* 渡す側が pr:P → task:H/1 を書いた時点。A は P の branch で動いている。daemon はまだ引いていない。
\* daemon は A の cwd をまだ引いていない (fresh が FALSE)。前に引いた値の使い回しは OtherLocate と Switch で作る。
Init ==
  /\ remote = "open"
  /\ cache = None
  /\ live = TRUE
  /\ onBranch = TRUE
  /\ seen = FALSE
  /\ fresh = FALSE
  /\ held = FALSE
  /\ prTask = TRUE
  /\ prOwn = FALSE
  /\ selfBefore = FALSE
  /\ prSid = None
  /\ ops = 0
  /\ chance = FALSE
  /\ humanRm = FALSE
  /\ loopSeen = FALSE
  /\ daemonLoop = FALSE
  /\ declined = FALSE
  /\ pending = FALSE
  /\ rmHeld = FALSE

\* P が辺の端点にあるか。t、o、s はその時点の pr:P → task:H/1、pr:P → task:A/1、pr:P → sid:A。
OnEdge(t, o, s) == t \/ o \/ selfBefore \/ s # None

\* 記録で導くとき、P がどの辺にも無ければ A が生きている間だけ導く (Alone)。
Alone(t, o, s) == ByRecord /\ live /\ ~OnEdge(t, o, s)

\* 記録を見ない導く条件。c は引き直した後の写し、b は daemon が見る A の branch。
Derivable(c, t, o, s, b) ==
  /\ \/ c # None /\ OnEdge(t, o, s) /\ (ByRecord \/ (live /\ b))
     \/ Alone(t, o, s)
  /\ s # "derived"
  /\ (SkipDropped => c # Dropped)
  /\ (CheckSelfWait => ~selfBefore)

\* 導く条件。「導かない」の記録のある組は飛ばす。
CanAnchor(c, t, o, s, b) == Derivable(c, t, o, s, b) /\ ~declined

\* daemon の tick。引き直し、導き、導いた辺の除去、掃除。
Tick ==
  LET c == IF cache \in {None, "open"} THEN remote ELSE cache
      \* 導く候補か (写しが head branch を持ち、P が辺の端点にあり、P から導いた辺が無い。または記録で導く P が
      \* どの辺にも無く、A が生きている)。導く前の辺で決める。
      cand == prSid # "derived" /\ ((c # None /\ OnEdge(prTask, prOwn, prSid)) \/ Alone(prTask, prOwn, prSid))
      \* A の cwd を照合するか (候補があり A が生きているときだけ place を呼ぶ)。記録で導くなら A が終了していても導く。
      look == cand /\ (live \/ ByRecord)
      reread == CASE Locate = "tick" -> TRUE
                  [] Locate = "ttl" -> ~fresh
                  [] Locate = "first" -> ~fresh \/ cache = None \/ (cache = "open" /\ c \in Done)
                  [] Locate = "done" -> ~fresh \/ c \in Done
      b == IF reread THEN onBranch ELSE seen
      hold == HoldSweep /\ c \in Done /\ cand /\ ~held
      sweeping == c \in Done /\ ~hold
      swept(x) == x /\ ~sweeping
      \* 掃除が消すか。導いた辺は KeepDerived なら残す。
      sweptSid(s) == IF sweeping /\ (s = "manual" \/ (s = "derived" /\ ~KeepDerived)) THEN None ELSE s
      \* 掃除の前の辺 (DeriveFirst) か後の辺で導く。
      t1 == IF DeriveFirst THEN prTask ELSE swept(prTask)
      o1 == IF DeriveFirst THEN prOwn ELSE swept(prOwn)
      s0 == IF DeriveFirst THEN prSid ELSE sweptSid(prSid)
      s1 == IF look /\ CanAnchor(c, t1, o1, s0, b) THEN "derived" ELSE s0
      s2 == IF CheckSelfWait /\ s1 = "derived" /\ selfBefore THEN None ELSE s1
      \* 掃除。SweepLocked でなければ tick の始めに読んだ辺 (人の辺) のまま消す。取りやめの P は、tick の始めに
      \* 読んだ辺のうち導いた辺だけを消す (この tick で導いた辺は読んだ辺に無い)。
      s3 == CASE c = Dropped /\ prSid = "derived" /\ s2 = "derived" -> None
              [] ~DeriveFirst -> s2
              [] ~SweepLocked /\ sweeping /\ prSid = "manual" -> None
              [] OTHER -> sweptSid(s2)
  IN
  /\ cache' = c
  /\ seen' = IF look /\ reread THEN onBranch ELSE seen
  /\ fresh' = IF look /\ reread THEN TRUE ELSE fresh
  /\ held' = hold
  /\ prSid' = s3
  /\ prTask' = swept(prTask)
  /\ prOwn' = swept(prOwn)
  /\ chance' = (chance \/ (c \in Done /\ CanAnchor(c, prTask, prOwn, prSid, onBranch)))
  /\ daemonLoop' = (daemonLoop \/ (s3 = "derived" /\ selfBefore))
  /\ UNCHANGED <<remote, live, onBranch, selfBefore, ops, humanRm, loopSeen>>
  /\ UNCHANGED Decl

\* 使い回しの期限 (locateTTL) が切れる。
Expire ==
  /\ Locate # "tick"
  /\ fresh
  /\ fresh' = FALSE
  /\ UNCHANGED <<remote, cache, live, onBranch, seen, held, prTask, prOwn, selfBefore, prSid, ops, chance, humanRm,
                 loopSeen, daemonLoop>>
  /\ UNCHANGED Decl

\* ほかの PR を照合する tick で、daemon が A の cwd の branch を引く。
OtherLocate ==
  /\ Locate # "tick"
  /\ live /\ ~fresh
  /\ seen' = onBranch
  /\ fresh' = TRUE
  /\ UNCHANGED <<remote, cache, live, onBranch, held, prTask, prOwn, selfBefore, prSid, ops, chance, humanRm, loopSeen,
                 daemonLoop>>
  /\ UNCHANGED Decl

\* SplitDecline の変種で、消した後の別のステップで記録を書く。
WriteDecline ==
  /\ pending
  /\ declined' = TRUE
  /\ pending' = FALSE
  /\ UNCHANGED <<remote, cache, live, onBranch, seen, fresh, held, prTask, prOwn, selfBefore, prSid, ops, chance,
                 humanRm, loopSeen, daemonLoop, rmHeld>>

\* 記録が保持期間 (housekeeping の Prune) で消える。時刻は持たず、いつ起きてもよい動作にする。TouchDecline なら
\* 記録で導きを飛ばす tick に保持期間を数え直すので、記録が無ければ導く状態 (A の今の branch でも daemon が
\* 前に引いた branch でも) の間は消えない。導く条件が途切れてから消えた記録は、人の判断の期限切れとして
\* 履歴 rmHeld を下ろす (条件が揃い直したら導いてよい)。
Quiet == ~(Derivable(cache, prTask, prOwn, prSid, onBranch) \/ Derivable(cache, prTask, prOwn, prSid, seen))

ForgetDecline ==
  /\ declined
  /\ TouchDecline => Quiet
  /\ declined' = FALSE
  /\ rmHeld' = (rmHeld /\ ~Quiet)
  /\ UNCHANGED <<remote, cache, live, onBranch, seen, fresh, held, prTask, prOwn, selfBefore, prSid, ops, chance,
                 humanRm, loopSeen, daemonLoop, pending>>

Human(change) ==
  /\ ops < MaxOps
  /\ ops' = ops + 1
  /\ change

Daemon == <<seen, fresh, held>>

\* PR がマージされる。
Merge ==
  /\ remote = "open"
  /\ remote' = "merged"
  /\ UNCHANGED <<cache, live, onBranch, prTask, prOwn, selfBefore, prSid, ops, chance, humanRm, loopSeen, daemonLoop>>
  /\ UNCHANGED Daemon
  /\ UNCHANGED Decl

\* PR がマージされずに閉じられる (取りやめ)。
Close ==
  /\ remote = "open"
  /\ remote' = Dropped
  /\ UNCHANGED <<cache, live, onBranch, prTask, prOwn, selfBefore, prSid, ops, chance, humanRm, loopSeen, daemonLoop>>
  /\ UNCHANGED Daemon
  /\ UNCHANGED Decl

\* A が終わる (起き直さない)。
End ==
  /\ live
  /\ live' = FALSE
  /\ UNCHANGED <<remote, cache, onBranch, prTask, prOwn, selfBefore, prSid, ops, chance, humanRm, loopSeen, daemonLoop>>
  /\ UNCHANGED Daemon
  /\ UNCHANGED Decl

\* A が branch を切り替える・戻す。
Switch ==
  Human(/\ onBranch' = ~onBranch
        /\ UNCHANGED <<remote, cache, live, prTask, prOwn, selfBefore, prSid, chance, humanRm, loopSeen, daemonLoop>>
        /\ UNCHANGED Daemon
        /\ UNCHANGED Decl)

\* 渡す側が pr:P → task:H/1 を書く・消す。
ToggleTask ==
  Human(/\ prTask' = ~prTask
        /\ UNCHANGED <<remote, cache, live, onBranch, prOwn, selfBefore, prSid, chance, humanRm, loopSeen, daemonLoop>>
        /\ UNCHANGED Daemon
        /\ UNCHANGED Decl)

\* A 自身が pr:P → task:A/1 を書く。
AddOwn ==
  Human(/\ ~prOwn
        /\ prOwn' = TRUE
        /\ UNCHANGED <<remote, cache, live, onBranch, prTask, selfBefore, prSid, chance, humanRm, loopSeen, daemonLoop>>
        /\ UNCHANGED Daemon
        /\ UNCHANGED Decl)

\* 人が A を before、P を after に持つ辺を書く (導く辺と輪になる形)。
AddSelfBefore ==
  Human(/\ ~selfBefore
        /\ selfBefore' = TRUE
        /\ loopSeen' = TRUE
        /\ UNCHANGED <<remote, cache, live, onBranch, prTask, prOwn, prSid, chance, humanRm, daemonLoop>>
        /\ UNCHANGED Daemon
        /\ UNCHANGED Decl)

\* 人が pr:P → sid:A を書く。同じ組の「導かない」の記録を外す。導いた辺を書き直しても印は残る (edge の Add) ので、
\* 書く前に辺が無いときだけを写す。
AddManual ==
  Human(/\ prSid = None
        /\ prSid' = "manual"
        /\ declined' = FALSE
        /\ pending' = FALSE
        /\ rmHeld' = FALSE
        /\ UNCHANGED <<remote, cache, live, onBranch, prTask, prOwn, selfBefore, chance, humanRm, loopSeen, daemonLoop>>
        /\ UNCHANGED Daemon)

\* 人が pr:P → sid:A を経路 via ("cli" は `edge rm`、"app" はアプリの Unlink) で消す。導いた辺も人の辺も消せる。
\* HideDerived ならアプリは導いた辺に Unlink を出さない。Decline に入る経路なら、同じステップで (SplitDecline なら
\* 後の WriteDecline で) 「導かない」を記録する。
RemovePrSid(via) ==
  Human(/\ prSid # None
        /\ (via = "app" /\ HideDerived => prSid = "manual")
        /\ prSid' = None
        /\ humanRm' = TRUE
        /\ rmHeld' = TRUE
        /\ declined' = (declined \/ (via \in Decline /\ ~SplitDecline))
        /\ pending' = (pending \/ (via \in Decline /\ SplitDecline))
        /\ UNCHANGED <<remote, cache, live, onBranch, prTask, prOwn, selfBefore, chance, loopSeen, daemonLoop>>
        /\ UNCHANGED Daemon)

Next ==
  \/ Tick \/ Expire \/ OtherLocate \/ Merge \/ Close \/ End
  \/ WriteDecline \/ ForgetDecline
  \/ Switch \/ ToggleTask \/ AddOwn \/ AddSelfBefore \/ AddManual
  \/ \E via \in {"cli", "app"} : RemovePrSid(via)

\* tick は 5 秒ごとに来て、使い回しの期限は 1 分で切れる。
Spec == Init /\ [][Next]_vars /\ WF_vars(Tick) /\ WF_vars(Expire)

\* 写しが済んだ状態の P を掃除する tick の始めに導く条件が揃ったら、人が消すか輪になる辺を書かない限り、P は
\* pr:P → sid:A で A につながったまま残る (PR のマージで pr:P → task が消えても、P のノードは図から消えない)。
\* A が自分の PR を待つ辺 (pr:P → task:A/1) があっても同じ。写しが open の間は掃除しないので、導くのが遅れても
\* 辺は残り、EventuallyAnchored が導くことを持つ。
PRKept == (chance /\ ~humanRm /\ ~loopSeen) => prSid # None

\* 写しが取りやめになった P から導いた辺は、tick の終わりに残らない (取りやめの PR がセッションを止めて見えない)。
\* 写しは tick でだけ変わるので、写しが取りやめの間はいつも成り立つ。
NoDroppedDerived == cache = Dropped => prSid # "derived"

\* daemon は輪になる辺を tick の終わりに残さない。
NoDaemonLoop == ~daemonLoop

\* 導いた辺が輪になっても、いずれ解ける。
LoopResolved == (prSid = "derived" /\ selfBefore) ~> ~(prSid = "derived" /\ selfBefore)

\* 渡す側が pr:P → task:H/1 だけを書いても、A が P の branch で生きていて P が open の間に、いずれ A とつながる。
\* 人が「導かない」と記録した組は除く (NoRederive と両立させるため、人の判断を導きより優先する)。
EventuallyAnchored ==
  [](prTask /\ live /\ onBranch /\ ~selfBefore /\ remote = "open" /\ prSid = None /\ ~declined /\ ~pending
     => <>(prSid # None \/ ~prTask \/ ~live \/ ~onBranch \/ selfBefore \/ remote # "open" \/ declined \/ pending))

\* 記録で導くとき、P を待つ辺が 1 本も無くても、A が生きている間に人が「導かない」と記録していなければ、いずれ
\* A とつながる (#610)。A が自分の P を待つ辺がマージの掃除で消えた後も同じ。取りやめた P は除く。
EventuallyShown ==
  [](ByRecord /\ live /\ ~prTask /\ ~prOwn /\ ~selfBefore /\ prSid = None /\ ~declined /\ ~pending
     => <>(prSid # None \/ ~live \/ prTask \/ prOwn \/ selfBefore \/ declined \/ pending \/ remote = Dropped))

\* 人が pr:P → sid:A を消したら、人が同じ組を書き直すか、導く条件が途切れて記録が期限切れになるまで、daemon は
\* その組を導き直さない (#576)。CLI の `edge rm` でもアプリの Unlink でも同じ。
NoRederive == rmHeld => prSid # "derived"

=============================================================================
