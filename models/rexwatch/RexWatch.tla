---------------------------- MODULE RexWatch ----------------------------
(* rex の event の購読で shell の block の cache を保つ手順 (`watch.Watcher`) を写したモデル。購読を張り、全列挙し、
   Sync の seq までの event を当ててから cache を公開し、以後は event を当て続ける。block_created では Fill で block を
   読み、Sync の seq までの event を w.mu を持ったまま当ててから離す。

   - rex の block の変化 (作成、状態の変化、閉鎖) は、rex の状態の変化と同時に購読の接続へ event を積む
     (rex-premise の seq の約束)。各変化に通しの版 (stamp) を振る。
   - 全列挙 (`rex` の snapshot) は block の一覧を読んでから block を 1 つずつ読む。読む時点は block ごとにずれる。
     一覧の後に閉じた block は読み飛ばす。
   - Fill は作られた block を 1 回読む。閉じていれば何も返さない。
   - cache の各 block に、cache がどの版の rex を写しているかを ghost で持つ。公開された cache (w.mu を持っていない間) の
     見え方で、block の版が戻ることを「全列挙より古い状態が見える」とする。
   - Lossy が TRUE なら、rex が seq を振った event を 1 つ届けない (seq が欠ける)。
   - SubscribeFirst、SyncSnapshot、SyncFill は今の実装の手順 (TRUE) を外して、その手順が要ることを見るための定数。 *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
  Blocks,          \* block の ID (作り直さない)
  MaxChanges,      \* block の状態の変化の回数の上限 (全体)
  MaxDisconnects,  \* 購読が切れる回数の上限
  Lossy,           \* rex が seq を振った event を 1 つ届けないことがあるか
  SubscribeFirst,  \* 購読を張ってから全列挙するか (FALSE なら全列挙の後に張る)
  SyncSnapshot,    \* 全列挙の後に Sync の seq まで当ててから公開するか (FALSE なら全列挙の直後に公開する)
  SyncFill         \* Fill の後に Sync の seq まで w.mu を持ったまま当てるか (FALSE なら埋めてすぐ離す)

Entry == [p : BOOLEAN, s : Nat]
Absent == [p |-> FALSE, s |-> 0]

VARIABLES
  life,       \* rex の block: new / live / closed
  stamp,      \* rex の block の最後の変化の版
  g,          \* 版の通し番号
  changes,    \* 状態の変化の回数
  connected,  \* 購読の接続があるか
  queue,      \* 接続に積まれ、まだ当てていない event
  seqNo,      \* 接続で最後に振った seq
  skipped,    \* 届けなかった event の数
  wpc,        \* watcher の段
  todo,       \* 全列挙でまだ読んでいない block
  seen,       \* 当てた最後の event の seq
  target,     \* drain が当て終える seq
  syncSeq,    \* 全列挙の後の Sync の seq
  fillB,      \* Fill している block
  fillVal,    \* Fill が読んだ block
  fillFrom,   \* Fill を始めた段: live / drain
  published,  \* cache を公開しているか (w.cache が nil でない)
  held,       \* cache を公開前に持っているか、w.mu を持って当てているか
  cache,      \* cache の block: [p (cache にあるか), s (写している rex の版)]
  lastVis,    \* 公開された cache を最後に w.mu の外で見たときの block
  regressed,  \* 公開された cache の block の版が戻ったことがある
  disconnects

vars == <<life, stamp, g, changes, connected, queue, seqNo, skipped, wpc, todo, seen, target, syncSeq,
          fillB, fillVal, fillFrom, published, held, cache, lastVis, regressed, disconnects>>

Event == [seq : Nat, kind : {"create", "change", "close"}, b : Blocks, s : Nat]

TypeOK ==
  /\ life \in [Blocks -> {"new", "live", "closed"}]
  /\ stamp \in [Blocks -> Nat]
  /\ connected \in BOOLEAN
  /\ queue \in Seq(Event)
  /\ wpc \in {"down", "list", "fetch", "snapped", "drain", "live", "fillread", "fillsync"}
  /\ todo \subseteq Blocks
  /\ cache \in [Blocks -> Entry]
  /\ lastVis \in [Blocks -> Entry]
  /\ published \in BOOLEAN /\ held \in BOOLEAN /\ regressed \in BOOLEAN

Init ==
  /\ life = [b \in Blocks |-> "new"]
  /\ stamp = [b \in Blocks |-> 0]
  /\ g = 0 /\ changes = 0
  /\ connected = FALSE /\ queue = <<>> /\ seqNo = 0 /\ skipped = 0
  /\ wpc = "down" /\ todo = {} /\ seen = 0 /\ target = 0 /\ syncSeq = 0
  /\ fillB = (CHOOSE b \in Blocks : TRUE)
  /\ fillVal = Absent /\ fillFrom = "live"
  /\ published = FALSE /\ held = FALSE
  /\ cache = [b \in Blocks |-> Absent]
  /\ lastVis = [b \in Blocks |-> Absent]
  /\ regressed = FALSE
  /\ disconnects = 0

\* 公開された cache を w.mu の外で読める (Panes が cache を返す)。
Visible == published /\ ~held

\* 見え方が変わり、しかも写している版が戻った。cache に無いまま版だけが動くのは見え方が変わらないので数えない。
Regress(c, l) == \E b \in Blocks : c[b].s < l[b].s /\ (c[b].p /= l[b].p \/ c[b].p)

--------------------------------------------------------------------------------
\* rex

\* 変化を接続へ積む。Lossy なら 1 つだけ seq を振って届けないことがある。
Emit(kind, b, s) ==
  IF connected
    THEN /\ seqNo' = seqNo + 1
         /\ \/ /\ queue' = Append(queue, [seq |-> seqNo + 1, kind |-> kind, b |-> b, s |-> s])
               /\ UNCHANGED skipped
            \/ /\ Lossy /\ skipped < 1
               /\ skipped' = skipped + 1
               /\ UNCHANGED queue
    ELSE UNCHANGED <<seqNo, queue, skipped>>

WatchVars == <<connected, wpc, todo, seen, target, syncSeq, fillB, fillVal, fillFrom, published, held, cache, disconnects>>

Create(b) ==
  /\ life[b] = "new"
  /\ life' = [life EXCEPT ![b] = "live"]
  /\ g' = g + 1
  /\ stamp' = [stamp EXCEPT ![b] = g + 1]
  /\ Emit("create", b, g + 1)
  /\ UNCHANGED <<changes>> /\ UNCHANGED WatchVars

Change(b) ==
  /\ life[b] = "live" /\ changes < MaxChanges
  /\ changes' = changes + 1
  /\ g' = g + 1
  /\ stamp' = [stamp EXCEPT ![b] = g + 1]
  /\ Emit("change", b, g + 1)
  /\ UNCHANGED <<life>> /\ UNCHANGED WatchVars

Close(b) ==
  /\ life[b] = "live"
  /\ life' = [life EXCEPT ![b] = "closed"]
  /\ g' = g + 1
  /\ stamp' = [stamp EXCEPT ![b] = g + 1]
  /\ Emit("close", b, g + 1)
  /\ UNCHANGED <<changes>> /\ UNCHANGED WatchVars

RexStep == \E b \in Blocks : Create(b) \/ Change(b) \/ Close(b)

RexVars == <<life, stamp, g, changes, skipped>>

--------------------------------------------------------------------------------
\* watcher (`watch.Watcher.once` と `run`)

\* 購読を張る (attach_all)。接続の seq は 1 から振り直す。
Subscribe ==
  /\ ~connected
  /\ \/ wpc = "down" /\ SubscribeFirst
     \/ wpc = "snapped" /\ ~SubscribeFirst
  /\ connected' = TRUE /\ queue' = <<>> /\ seqNo' = 0 /\ seen' = 0
  /\ wpc' = IF SubscribeFirst THEN "list" ELSE "snapped"
  /\ UNCHANGED <<RexVars, todo, target, syncSeq, fillB, fillVal, fillFrom, published, held, cache, disconnects>>

\* 全列挙の block の一覧。一覧に無い block は rex の今の版を写した「無い」にする。
SnapList ==
  /\ \/ wpc = "list"
     \/ wpc = "down" /\ ~SubscribeFirst
  /\ todo' = {b \in Blocks : life[b] = "live"}
  /\ cache' = [b \in Blocks |-> [p |-> FALSE, s |-> IF life[b] = "live" THEN 0 ELSE stamp[b]]]
  /\ wpc' = "fetch"
  /\ UNCHANGED <<RexVars, connected, queue, seqNo, seen, target, syncSeq, fillB, fillVal, fillFrom, published, held,
                 disconnects>>

\* 全列挙で block を 1 つ読む。一覧の後に閉じた block は読み飛ばす (not found)。
SnapFetch ==
  /\ wpc = "fetch"
  /\ IF todo = {}
       THEN /\ wpc' = "snapped"
            /\ UNCHANGED <<todo, cache>>
       ELSE \E b \in todo :
              /\ todo' = todo \ {b}
              /\ cache' = [cache EXCEPT ![b] = [p |-> life[b] = "live", s |-> stamp[b]]]
              /\ UNCHANGED wpc
  /\ UNCHANGED <<RexVars, connected, queue, seqNo, seen, target, syncSeq, fillB, fillVal, fillFrom, published, held,
                 disconnects>>

\* 全列挙の後の Sync。SyncSnapshot なら seq まで当ててから公開する。
SyncFirst ==
  /\ wpc = "snapped" /\ connected
  /\ syncSeq' = seqNo
  /\ IF SyncSnapshot
       THEN /\ target' = seqNo
            /\ held' = TRUE
            /\ wpc' = "drain"
            /\ UNCHANGED published
       ELSE /\ published' = TRUE
            /\ held' = FALSE
            /\ wpc' = "live"
            /\ UNCHANGED target
  /\ UNCHANGED <<RexVars, connected, queue, seqNo, todo, seen, fillB, fillVal, fillFrom, cache, disconnects>>

\* event 1 件を cache に当てる (`Cache.Apply`)。block_created は Fill へ進む。
ApplyNext(from) ==
  /\ queue /= <<>>
  /\ LET e == Head(queue) IN
       /\ queue' = Tail(queue)
       /\ seen' = e.seq
       /\ CASE e.kind = "change" ->
                 /\ cache' = IF cache[e.b].p THEN [cache EXCEPT ![e.b] = [p |-> TRUE, s |-> e.s]] ELSE cache
                 /\ UNCHANGED <<wpc, fillB, fillFrom>>
            [] e.kind = "close" ->
                 /\ cache' = [cache EXCEPT ![e.b] = [p |-> FALSE, s |-> e.s]]
                 /\ UNCHANGED <<wpc, fillB, fillFrom>>
            [] e.kind = "create" ->
                 /\ wpc' = "fillread"
                 /\ fillB' = e.b
                 /\ fillFrom' = from
                 /\ UNCHANGED cache
  /\ UNCHANGED <<RexVars, connected, seqNo, todo, target, syncSeq, fillVal, published, held, disconnects>>

\* drain: target まで当てたら、公開前なら公開し、w.mu を離す。
Drain ==
  /\ wpc = "drain"
  /\ IF seen >= target
       THEN /\ published' = TRUE
            /\ held' = FALSE
            /\ wpc' = "live"
            /\ UNCHANGED <<RexVars, connected, queue, seqNo, todo, seen, target, syncSeq, fillB, fillVal, fillFrom,
                           cache, disconnects>>
       ELSE ApplyNext("drain")

\* 公開した後の event の当て続け。
Live ==
  /\ wpc = "live"
  /\ ApplyNext("live")

\* Fill: 作られた block を読む。閉じていれば何も返さず、元の段へ戻る。
FillRead ==
  /\ wpc = "fillread"
  /\ IF life[fillB] = "live"
       THEN /\ fillVal' = [p |-> TRUE, s |-> stamp[fillB]]
            /\ wpc' = "fillsync"
       ELSE /\ wpc' = fillFrom
            /\ UNCHANGED fillVal
  /\ UNCHANGED <<RexVars, connected, queue, seqNo, todo, seen, target, syncSeq, fillB, fillFrom, published, held, cache,
                 disconnects>>

\* Fill の後の Sync と Put。SyncFill なら w.mu を持ったまま Sync の seq まで当てる (drain から来たなら target を延ばす)。
FillSync ==
  /\ wpc = "fillsync" /\ connected
  /\ cache' = [cache EXCEPT ![fillB] = fillVal]
  /\ IF SyncFill
       THEN /\ target' = IF fillFrom = "drain" /\ target > seqNo THEN target ELSE seqNo
            /\ held' = TRUE
            /\ wpc' = "drain"
       ELSE /\ wpc' = fillFrom
            /\ UNCHANGED <<target, held>>
  /\ UNCHANGED <<RexVars, connected, queue, seqNo, todo, seen, syncSeq, fillB, fillVal, fillFrom, published, disconnects>>

\* 購読が切れる。once が返り、loop が cache を nil に戻す。
Disconnect ==
  /\ connected /\ disconnects < MaxDisconnects
  /\ disconnects' = disconnects + 1
  /\ connected' = FALSE
  /\ queue' = <<>>
  /\ wpc' = "down"
  /\ published' = FALSE
  /\ held' = FALSE
  /\ UNCHANGED <<RexVars, seqNo, todo, seen, target, syncSeq, fillB, fillVal, fillFrom, cache>>

WatchStep == Subscribe \/ SnapList \/ SnapFetch \/ SyncFirst \/ Drain \/ Live \/ FillRead \/ FillSync

Step == RexStep \/ WatchStep \/ Disconnect

\* 公開された cache を w.mu の外で見るたびに、版が戻っていないかを記録する。
Hist ==
  /\ lastVis' = IF Visible' THEN cache' ELSE lastVis
  /\ regressed' = (regressed \/ (Visible' /\ Regress(cache', lastVis)))

Next == Step /\ Hist

\* watcher の段にだけ弱い公平性を置く。rex の変化と購読の切断は止まってもよい。
Spec == Init /\ [][Next]_vars /\ WF_vars(WatchStep /\ Hist)

--------------------------------------------------------------------------------
\* 公開された cache で、block の版が戻らない (全列挙や Fill より古い状態が見えない)。
NoRegress == ~regressed

\* 購読が続き、積まれた event を当て終えて Fill の途中でもないとき、公開された cache は rex の block と一致する。
CatchesUp ==
  (connected /\ wpc = "live" /\ queue = <<>> /\ Visible) =>
    \A b \in Blocks : /\ cache[b].p = (life[b] = "live")
                      /\ cache[b].p => cache[b].s = stamp[b]

\* cache を公開している間は、全列挙の後の Sync の seq まで当て終えている (w.cache は nil か同期済み)。
PublishedIsSynced == published => (connected /\ seen >= syncSeq)

\* w.mu を持って当てている間 (公開した後の Fill の drain) は、いずれ離す。
MutexReleased == (published /\ held) ~> ~(published /\ held)

=============================================================================
