---------------------------- MODULE Harvest ----------------------------
(* dream の harvest (`harvest.Run`) が同じ日付の記録のファイル (harvest/YYYY-MM-DD.jsonl) を書き直す手順を写したモデル。
   Stop hook が detach で起こす harvest は、複数のセッションの Stop で重なって走る。

   - harvest は state (LastRunTS) を読み、開始の時刻を取り (runStart)、transcript を走査して record を集める。
     --incremental なら mtime が LastRunTS より前の transcript を読まない (`walkFilter.accept`)。
   - record は日付のファイルを読み、session_id で合わせて書き直す (`record.Write`)。Locked が FALSE なら読むのと
     書くのが別のステップ (今の実装)、TRUE なら日付のファイルの lock の中で読んでから書くまでを 1 ステップにする
     (直し方の案、未実装)。
   - 最後に LastRunTS を runStart で上書きする (`saveState`)。lock は無く後勝ち。
   - 並行の harvest が終わった後に、単独の harvest をもう 1 回走らせる (Final)。失った record が次の harvest で
     拾い直されるかを見る。
   - 1 つの日付のファイルだけを追う。record の中身の新旧は見ず、session の record がファイルに在るかだけを見る。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Sessions,     \* transcript を持ちうる session
  Harvests,     \* 並行に走る harvest
  MaxUpdates,   \* session の transcript を書き換える回数の上限
  Locked,       \* 日付のファイルの読み書きを lock の中の 1 ステップにするか
  Incremental   \* --incremental で走らせるか

VARIABLES
  now,      \* 時計。transcript の書き込みと harvest の開始のたびに 1 進む
  exists,   \* transcript があるか
  mtime,    \* transcript の mtime
  updates,  \* transcript を書き換えた回数
  file,     \* 日付のファイルに record がある session
  lastRun,  \* state の LastRunTS (0 は未設定)
  pc,       \* harvest の段: idle / scan / read / write / save / done
  hLast,    \* harvest が読んだ LastRunTS
  hStart,   \* harvest の runStart
  hRecs,    \* harvest が走査で集めた record
  hSnap,    \* harvest が読んだ日付のファイルの写し (Locked でないとき)
  written,  \* 1 度でも書いた record
  final     \* 単独の harvest: wait / done

vars == <<now, exists, mtime, updates, file, lastRun, pc, hLast, hStart, hRecs, hSnap, written, final>>

TypeOK ==
  /\ now \in Nat
  /\ exists \in [Sessions -> BOOLEAN]
  /\ mtime \in [Sessions -> Nat]
  /\ updates \in [Sessions -> 0..MaxUpdates]
  /\ file \subseteq Sessions
  /\ lastRun \in Nat
  /\ pc \in [Harvests -> {"idle", "scan", "read", "write", "save", "done"}]
  /\ hLast \in [Harvests -> Nat]
  /\ hStart \in [Harvests -> Nat]
  /\ hRecs \in [Harvests -> SUBSET Sessions]
  /\ hSnap \in [Harvests -> SUBSET Sessions]
  /\ written \subseteq Sessions
  /\ final \in {"wait", "done"}

Init ==
  /\ now = 1
  /\ exists = [s \in Sessions |-> FALSE]
  /\ mtime = [s \in Sessions |-> 0]
  /\ updates = [s \in Sessions |-> 0]
  /\ file = {}
  /\ lastRun = 0
  /\ pc = [h \in Harvests |-> "idle"]
  /\ hLast = [h \in Harvests |-> 0]
  /\ hStart = [h \in Harvests |-> 0]
  /\ hRecs = [h \in Harvests |-> {}]
  /\ hSnap = [h \in Harvests |-> {}]
  /\ written = {}
  /\ final = "wait"

\* 走査が transcript を採るか (`walkFilter.accept`)。mtime が LastRunTS より前なら読まない。
Accept(s, last) == exists[s] /\ (~Incremental \/ last = 0 \/ mtime[s] >= last)

--------------------------------------------------------------------------------
\* Claude Code のセッションが transcript を書く。単独の harvest の後は書かない (その後の record は次の harvest の分)。
Update(s) ==
  /\ final = "wait" /\ updates[s] < MaxUpdates
  /\ exists' = [exists EXCEPT ![s] = TRUE]
  /\ mtime' = [mtime EXCEPT ![s] = now]
  /\ updates' = [updates EXCEPT ![s] = @ + 1]
  /\ now' = now + 1
  /\ UNCHANGED <<file, lastRun, pc, hLast, hStart, hRecs, hSnap, written, final>>

\* `loadState` と runStart。
Start(h) ==
  /\ pc[h] = "idle"
  /\ hLast' = [hLast EXCEPT ![h] = lastRun]
  /\ hStart' = [hStart EXCEPT ![h] = now]
  /\ now' = now + 1
  /\ pc' = [pc EXCEPT ![h] = "scan"]
  /\ UNCHANGED <<exists, mtime, updates, file, lastRun, hRecs, hSnap, written, final>>

\* `walkJSONLFiles` と `scanSessionFile`。走査は 1 ステップにまとめる。
Scan(h) ==
  /\ pc[h] = "scan"
  /\ hRecs' = [hRecs EXCEPT ![h] = {s \in Sessions : Accept(s, hLast[h])}]
  /\ pc' = [pc EXCEPT ![h] = IF Locked THEN "write" ELSE "read"]
  /\ UNCHANGED <<now, exists, mtime, updates, file, lastRun, hLast, hStart, hSnap, written, final>>

\* `readExistingRecords` (Locked でないとき)。
Read(h) ==
  /\ pc[h] = "read"
  /\ hSnap' = [hSnap EXCEPT ![h] = file]
  /\ pc' = [pc EXCEPT ![h] = "write"]
  /\ UNCHANGED <<now, exists, mtime, updates, file, lastRun, hLast, hStart, hRecs, written, final>>

\* `mergeAndDedup` と `writeJSONL`。Locked なら lock の中で今のファイルを読んでから書く。
Write(h) ==
  /\ pc[h] = "write"
  /\ file' = (IF Locked THEN file ELSE hSnap[h]) \cup hRecs[h]
  /\ written' = written \cup hRecs[h]
  /\ pc' = [pc EXCEPT ![h] = "save"]
  /\ UNCHANGED <<now, exists, mtime, updates, lastRun, hLast, hStart, hRecs, hSnap, final>>

\* `saveState`。後勝ちで LastRunTS を自分の runStart にする。
Save(h) ==
  /\ pc[h] = "save"
  /\ lastRun' = hStart[h]
  /\ pc' = [pc EXCEPT ![h] = "done"]
  /\ UNCHANGED <<now, exists, mtime, updates, file, hLast, hStart, hRecs, hSnap, written, final>>

\* 並行の harvest が全部終わった後の、単独の harvest (同じ手順を 1 ステップで)。
Final ==
  /\ final = "wait"
  /\ \A h \in Harvests : pc[h] = "done"
  /\ LET recs == {s \in Sessions : Accept(s, lastRun)} IN
       /\ file' = file \cup recs
       /\ written' = written \cup recs
  /\ lastRun' = now
  /\ now' = now + 1
  /\ final' = "done"
  /\ UNCHANGED <<exists, mtime, updates, pc, hLast, hStart, hRecs, hSnap>>

Next ==
  \/ \E s \in Sessions : Update(s)
  \/ \E h \in Harvests : Start(h) \/ Scan(h) \/ Read(h) \/ Write(h) \/ Save(h)
  \/ Final

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
\* 1 度書いた record は日付のファイルから消えない。
NoLostRecord == written \subseteq file

\* 並行の harvest の後に単独の harvest を走らせ終えたら、transcript のある session の record は全部ファイルにある
\* (失った record があっても次の harvest が拾い直す)。
FinalComplete == final = "done" => {s \in Sessions : exists[s]} \subseteq file

=============================================================================
