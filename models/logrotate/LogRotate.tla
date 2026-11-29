---------------------------- MODULE LogRotate ----------------------------
(* ログ (daemon.log、events.log) の日付の境目での退避 (`applog.Logger`) を、並行に書く短命の CLI で写したモデル。
   ファイルの名前 (現行の名前と退避先の名前) と、名前が指す実体 (inode) を分けて持つ。

   - 書き手は 1 行ごとに Logger を作り、書いて閉じる (`eventlog` の write)。開くときに現行のファイルの mtime の日付を
     読み (`adoptExistingDay`)、今日と違えば退避してから新しい現行のファイルを開く。
   - 今の実装の退避 (RenameExcl が FALSE) は、退避先を Stat で確かめ、ファイルを閉じ、Rename で現行のファイルを退避先へ
     移す。3 つは別の操作で、Rename は退避先があれば上書きする。現行のファイルが無ければ Rename が失敗し、その行は
     書かずに捨てる。
   - RenameExcl が TRUE なら、退避は上書きしない 1 回の rename (退避先があれば失敗する) で、失敗したら開いている
     ファイルへ書き続ける (直し方の案、未実装)。
   - 日付は 0 から 1 へ 1 度だけ変わる。退避先は日付 0 の名前 1 つだけになる。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Procs,       \* 並行に書く CLI
  MaxLines,    \* 書き手ごとの行の数
  NumInodes,   \* 実体の数の上限
  RenameExcl   \* 退避を上書きしない 1 回の rename にするか

Inodes == 1..NumInodes
NoInode == 0
Old == [p |-> "init", k |-> 0]

VARIABLES
  day,        \* 今日の日付 (0 か 1)
  current,    \* 現行の名前が指す実体
  rotated,    \* 退避先の名前 (日付 0) が指す実体
  firstRot,   \* 退避先の名前が最初に指した実体
  content,    \* 実体ごとの行
  mday,       \* 実体の mtime の日付
  nextInode,  \* 次に作る実体
  pc,         \* 書き手の段
  fd,         \* 書き手が開いている実体
  pday,       \* Logger.day (開いているファイルの最終書き込み日)
  statDay,    \* adoptExistingDay が Stat で読んだ日付
  today,      \* Logf の始めに読んだ今日
  written,    \* 書き手が書き終えた行の数
  logged      \* Logf を終えた行 (書いたか捨てたか)

vars == <<day, current, rotated, firstRot, content, mday, nextInode, pc, fd, pday, statDay, today, written, logged>>

Line(p) == [p |-> p, k |-> written[p] + 1]

TypeOK ==
  /\ day \in 0..1
  /\ current \in Inodes \cup {NoInode}
  /\ rotated \in Inodes \cup {NoInode}
  /\ nextInode \in 1..(NumInodes + 1)
  /\ pc \in [Procs -> {"idle", "adoptStat", "adoptOpen", "rotStat", "rotRename", "open", "write"}]
  /\ fd \in [Procs -> Inodes \cup {NoInode}]
  /\ written \in [Procs -> 0..MaxLines]

Init ==
  /\ day = 0
  /\ current = 1
  /\ rotated = NoInode
  /\ firstRot = NoInode
  /\ content = [i \in Inodes |-> IF i = 1 THEN {Old} ELSE {}]
  /\ mday = [i \in Inodes |-> 0]
  /\ nextInode = 2
  /\ pc = [p \in Procs |-> "idle"]
  /\ fd = [p \in Procs |-> NoInode]
  /\ pday = [p \in Procs |-> 0]
  /\ statDay = [p \in Procs |-> 0]
  /\ today = [p \in Procs |-> 0]
  /\ written = [p \in Procs |-> 0]
  /\ logged = {Old}

Midnight ==
  /\ day = 0
  /\ day' = 1
  /\ UNCHANGED <<current, rotated, firstRot, content, mday, nextInode, pc, fd, pday, statDay, today, written, logged>>

\* 現行の名前で開く (O_CREATE)。無ければ今日の mtime の実体を作る。
OpenCurrent(p, nextPc, dayOf) ==
  IF current /= NoInode
    THEN /\ fd' = [fd EXCEPT ![p] = current]
         /\ pday' = [pday EXCEPT ![p] = dayOf]
         /\ UNCHANGED <<current, mday, nextInode>>
         /\ pc' = [pc EXCEPT ![p] = nextPc]
    ELSE /\ nextInode <= NumInodes
         /\ current' = nextInode
         /\ nextInode' = nextInode + 1
         /\ mday' = [mday EXCEPT ![nextInode] = today[p]]
         /\ fd' = [fd EXCEPT ![p] = nextInode]
         /\ pday' = [pday EXCEPT ![p] = dayOf]
         /\ pc' = [pc EXCEPT ![p] = nextPc]

--------------------------------------------------------------------------------
\* 書き手 (Logf と ensureOpen)

\* Logf を始める。短命の CLI なのでファイルは開いていない。
Begin(p) ==
  /\ pc[p] = "idle" /\ written[p] < MaxLines
  /\ today' = [today EXCEPT ![p] = day]
  /\ pc' = [pc EXCEPT ![p] = "adoptStat"]
  /\ UNCHANGED <<day, current, rotated, firstRot, content, mday, nextInode, fd, pday, statDay, written, logged>>

\* adoptExistingDay の Stat。現行のファイルが無ければ open へ。
AdoptStat(p) ==
  /\ pc[p] = "adoptStat"
  /\ IF current /= NoInode
       THEN /\ statDay' = [statDay EXCEPT ![p] = mday[current]]
            /\ pc' = [pc EXCEPT ![p] = "adoptOpen"]
       ELSE /\ pc' = [pc EXCEPT ![p] = "open"]
            /\ UNCHANGED statDay
  /\ UNCHANGED <<day, current, rotated, firstRot, content, mday, nextInode, fd, pday, today, written, logged>>

\* adoptExistingDay の open。Logger.day は Stat で読んだ日付。今日と違えば退避へ。
AdoptOpen(p) ==
  /\ pc[p] = "adoptOpen"
  /\ OpenCurrent(p, IF statDay[p] /= today[p] THEN "rotStat" ELSE "write", statDay[p])
  /\ UNCHANGED <<day, rotated, firstRot, content, statDay, today, written, logged>>

\* 行を捨てて Logf を終える (ensureOpen のエラー)。
Drop(p) ==
  /\ logged' = logged \cup {Line(p)}
  /\ written' = [written EXCEPT ![p] = @ + 1]
  /\ pc' = [pc EXCEPT ![p] = "idle"]
  /\ fd' = [fd EXCEPT ![p] = NoInode]

\* 今の実装の rotate: 退避先を Stat で確かめる。あれば退避せず、開いているファイルへ書く。無ければ閉じて Rename へ。
RotStat(p) ==
  /\ pc[p] = "rotStat" /\ ~RenameExcl
  /\ IF rotated /= NoInode
       THEN /\ pday' = [pday EXCEPT ![p] = today[p]]
            /\ pc' = [pc EXCEPT ![p] = "write"]
            /\ UNCHANGED fd
       ELSE /\ fd' = [fd EXCEPT ![p] = NoInode]
            /\ pc' = [pc EXCEPT ![p] = "rotRename"]
            /\ UNCHANGED pday
  /\ UNCHANGED <<day, current, rotated, firstRot, content, mday, nextInode, statDay, today, written, logged>>

\* 今の実装の rotate: Rename(現行, 退避先)。退避先があれば上書きする。現行が無ければ失敗し、行を捨てる。
RotRename(p) ==
  /\ pc[p] = "rotRename"
  /\ IF current = NoInode
       THEN /\ Drop(p)
            /\ UNCHANGED <<current, rotated, firstRot, pday>>
       ELSE /\ rotated' = current
            /\ firstRot' = IF firstRot = NoInode THEN current ELSE firstRot
            /\ current' = NoInode
            /\ pc' = [pc EXCEPT ![p] = "open"]
            /\ UNCHANGED <<fd, written, logged, pday>>
  /\ UNCHANGED <<day, content, mday, nextInode, statDay, today>>

\* 直し方の案の rotate: 上書きしない 1 回の rename。成功したら閉じて開き直す。失敗したら開いているファイルへ書く。
RotExcl(p) ==
  /\ pc[p] = "rotStat" /\ RenameExcl
  /\ IF rotated = NoInode /\ current /= NoInode
       THEN /\ rotated' = current
            /\ firstRot' = IF firstRot = NoInode THEN current ELSE firstRot
            /\ current' = NoInode
            /\ fd' = [fd EXCEPT ![p] = NoInode]
            /\ pc' = [pc EXCEPT ![p] = "open"]
            /\ UNCHANGED pday
       ELSE /\ pday' = [pday EXCEPT ![p] = today[p]]
            /\ pc' = [pc EXCEPT ![p] = "write"]
            /\ UNCHANGED <<rotated, firstRot, current, fd>>
  /\ UNCHANGED <<day, content, mday, nextInode, statDay, today, written, logged>>

\* open: 現行の名前で開く (無ければ作る)。
Open(p) ==
  /\ pc[p] = "open"
  /\ OpenCurrent(p, "write", today[p])
  /\ UNCHANGED <<day, rotated, firstRot, content, statDay, today, written, logged>>

\* 開いているファイルへ 1 行書き (O_APPEND の 1 回の write)、閉じる。
Write(p) ==
  /\ pc[p] = "write"
  /\ content' = [content EXCEPT ![fd[p]] = @ \cup {Line(p)}]
  /\ mday' = [mday EXCEPT ![fd[p]] = day]
  /\ logged' = logged \cup {Line(p)}
  /\ written' = [written EXCEPT ![p] = @ + 1]
  /\ pc' = [pc EXCEPT ![p] = "idle"]
  /\ fd' = [fd EXCEPT ![p] = NoInode]
  /\ UNCHANGED <<day, current, rotated, firstRot, nextInode, pday, statDay, today>>

Next ==
  \/ Midnight
  \/ \E p \in Procs :
       Begin(p) \/ AdoptStat(p) \/ AdoptOpen(p) \/ RotStat(p) \/ RotRename(p) \/ RotExcl(p) \/ Open(p) \/ Write(p)

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
Named == {current, rotated} \ {NoInode}

\* Logf を終えた行は、名前の付いたどれかのファイルに残る。
NoLostLine == \A l \in logged : \E i \in Named : l \in content[i]

\* 退避したファイルを別のファイルで上書きしない。
RotatedKept == firstRot /= NoInode => rotated = firstRot

=============================================================================
