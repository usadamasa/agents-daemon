---------------------------- MODULE FileNotice ----------------------------
(* ファイルを触ったセッションの model へ、そのファイルに関係するパーキングのメモを伝える手順を写したモデル (#89)。

   - メモは別のセッションが置く・まとめる (park add、parking の Add)。置かれたメモは手渡しや捨てるで
     open でなくなる。
   - model が Read / Edit / Write を呼ぶと、tool が走った後の tool.call の hook (hooks/notice.ts の claim) が
     `park list` でこの repo の open のメモを読む (List)。読んだ一覧は呼び出しごとの写しで、
     hook が update するまでの間にほかのセッションがメモを置く・閉じると古くなる。
   - hook は写しのうち触ったファイルを files に持つメモを選び、まだ伝えていないものを結果の context に添える。
     伝えたメモの id は notified の atom に置く ($.state なので mod の読み直しでも残る)。
   - このセッションだけが置いたメモは model が自分で置いたものなので伝えない。
   - 同じターンで並列に呼ばれた tool の hook は交錯する。Atomic が TRUE なら、伝えるメモを選ぶのと told に足すのを
     1 回の update の中で行う (選ぶ → 足すが 1 ステップ)。FALSE なら told を読んでから別のステップで書く。
   - compact は model の context を要約に置き換える。添えたメモが要約に残るかは決まらないので、残らない側
     (model が知っているメモが空になる) に倒す。compact はターンの間に走り、tool の hook とは交錯しない。
   - ResetOnCompact が TRUE なら、compact の後の SessionStart の hook (source=compact) が作業の記録の compact の回数
     (compactions) を 1 つ進める。tool の hook は park list と同じ時機に回数を読み、told と一緒に置いた回数と
     違えば、told を空にしてから選ぶ (同じ update の中)。FALSE なら回数は進まず、told は残る。
   - RecordLag が TRUE なら、回数を進めるのは compact と別のステップで、その間に tool の hook が走りうる。
     FALSE は「SessionStart の hook は compact の後の最初の tool の呼び出しより前に済む」という前提。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Memos,          \* メモの id
  Files,          \* repo のファイル
  MemoFiles,      \* メモの files ([Memos -> SUBSET Files])
  Self,           \* mod が動いているセッション
  Others,         \* ほかのセッション
  Calls,          \* model の tool の呼び出し (1 つの id は 1 回だけ使う)
  Atomic,         \* 選ぶのと told に足すのを 1 回の update で行うか
  ResetOnCompact, \* compact の回数を記録し、hook が違う回数を見て told を空にするか
  RecordLag,      \* 回数の記録が compact と別のステップで遅れるか
  MaxCompacts     \* 状態空間を有限にする compact の回数の上限

Sessions == {Self} \cup Others

\* cfg が MemoFiles に当てる値。1 つのメモは全部のファイルを、ほかは 1 つのファイルだけを持つ。
MemoFilesMC == LET all == CHOOSE m \in Memos : TRUE
                   one == CHOOSE f \in Files : TRUE
               IN [m \in Memos |-> IF m = all THEN Files ELSE {one}]

VARIABLES
  open,     \* open のメモ
  placers,  \* メモを置いたセッション (park add の sources)
  snap,     \* 呼び出しごとに park list で読んだ写し。メモごとの placers で、写しに無いメモは {}
  phase,    \* 呼び出しの段: idle / ran / listed / read / done
  file,     \* 呼び出しが触ったファイル
  pending,  \* Atomic が FALSE のとき、told を読んで選んだメモ
  seen,     \* hook が写しを見た時点で、触ったファイルに関係したメモ
  told,     \* 伝えたメモ (notified の atom の ids)
  said,     \* 今の context でメモを添えた回数
  known,    \* model が今の context で知っているメモ
  after,    \* 最後の compact より後に context を添えた (添えるメモが無かったものも含む) 呼び出し
  compacted,   \* 起きた compact の回数
  compactions, \* 作業の記録の compact の回数 (SessionStart の hook が進める)
  lagging,     \* compact の後、回数をまだ進めていない
  epoch,       \* told と一緒に置いた compact の回数 (notified の atom の compactions)
  snapc        \* 呼び出しごとに読んだ compact の回数

vars == <<open, placers, snap, phase, file, pending, seen, told, said, known, after, compacted, compactions, lagging, epoch, snapc>>
counters == <<compacted, compactions, lagging, epoch, snapc>>

TypeOK ==
  /\ open \subseteq Memos
  /\ placers \in [Memos -> SUBSET Sessions]
  /\ snap \in [Calls -> [Memos -> SUBSET Sessions]]
  /\ phase \in [Calls -> {"idle", "ran", "listed", "read", "done"}]
  /\ file \in [Calls -> Files]
  /\ pending \in [Calls -> SUBSET Memos]
  /\ seen \in [Calls -> SUBSET Memos]
  /\ told \subseteq Memos
  /\ said \in [Memos -> Nat]
  /\ known \subseteq Memos
  /\ after \subseteq Calls
  /\ compacted \in 0..MaxCompacts
  /\ compactions \in 0..MaxCompacts
  /\ lagging \in BOOLEAN
  /\ epoch \in 0..MaxCompacts
  /\ snapc \in [Calls -> 0..MaxCompacts]

Init ==
  /\ open = {}
  /\ placers = [m \in Memos |-> {}]
  /\ snap = [c \in Calls |-> [m \in Memos |-> {}]]
  /\ phase = [c \in Calls |-> "idle"]
  /\ file = [c \in Calls |-> CHOOSE f \in Files : TRUE]
  /\ pending = [c \in Calls |-> {}]
  /\ seen = [c \in Calls |-> {}]
  /\ told = {}
  /\ said = [m \in Memos |-> 0]
  /\ known = {}
  /\ after = {}
  /\ compacted = 0
  /\ compactions = 0
  /\ lagging = FALSE
  /\ epoch = 0
  /\ snapc = [c \in Calls |-> 0]

\* 呼び出し c が選ぶ前の told。読んだ回数が told の回数と違えば空にする (作業の記録が作り直されて回数が 0 に
\* 戻ったときも伝え直す)。compact はターンの間に走るので、同じターンの呼び出しが読む回数は揃う。
Base(c) == IF snapc[c] # epoch THEN {} ELSE told
Epoch(c) == snapc[c]

\* 呼び出し c の写しのうち、c が触ったファイルを files に持ち、このセッション以外も置いたメモ。
Relevant(c) == {m \in Memos : snap[c][m] # {} /\ file[c] \in MemoFiles[m] /\ snap[c][m] # {Self}}

\* どこかのセッションがメモを置く。同じメモが open なら置いたセッションを足す (parking の Add がまとめる)。
Place(m, s) ==
  /\ open' = open \cup {m}
  /\ placers' = [placers EXCEPT ![m] = IF m \in open THEN @ \cup {s} ELSE {s}]
  /\ UNCHANGED <<snap, phase, file, pending, seen, told, said, known, after, counters>>

\* メモが手渡されるか捨てられて open でなくなる。
Close(m) ==
  /\ m \in open
  /\ open' = open \ {m}
  /\ UNCHANGED <<placers, snap, phase, file, pending, seen, told, said, known, after, counters>>

\* model の tool が f を読む・書く。hook は tool が走った後に動く。
Touch(c, f) ==
  /\ phase[c] = "idle"
  /\ phase' = [phase EXCEPT ![c] = "ran"]
  /\ file' = [file EXCEPT ![c] = f]
  /\ UNCHANGED <<open, placers, snap, pending, seen, told, said, known, after, counters>>

\* hook が park list でこの repo の open のメモを読み、呼び出し c の写しにする (hooks/notice.ts の openMemos)。
\* 作業の記録の compact の回数も同じ時機に読む (hooks/notice.ts の compactions)。
List(c) ==
  /\ phase[c] = "ran"
  /\ snap' = [snap EXCEPT ![c] = [m \in Memos |-> IF m \in open THEN placers[m] ELSE {}]]
  /\ snapc' = [snapc EXCEPT ![c] = compactions]
  /\ phase' = [phase EXCEPT ![c] = "listed"]
  /\ UNCHANGED <<open, placers, file, pending, seen, told, said, known, after, compacted, compactions, lagging, epoch>>

Say(ms) == [m \in Memos |-> IF m \in ms THEN said[m] + 1 ELSE said[m]]

\* Atomic: update(told, prev => ...) の中で、回数が増えていれば prev を空にし、残りに無いメモを選んで足す。
\* 選んだメモを context に添える。
Claim(c) ==
  /\ Atomic
  /\ phase[c] = "listed"
  /\ LET new == Relevant(c) \ Base(c) IN
       /\ told' = Base(c) \cup new
       /\ said' = Say(new)
       /\ known' = known \cup new
  /\ epoch' = Epoch(c)
  /\ seen' = [seen EXCEPT ![c] = Relevant(c)]
  /\ phase' = [phase EXCEPT ![c] = "done"]
  /\ after' = after \cup {c}
  /\ UNCHANGED <<open, placers, snap, file, pending, compacted, compactions, lagging, snapc>>

\* Atomic でない: told を読んで選ぶ。
ReadTold(c) ==
  /\ ~Atomic
  /\ phase[c] = "listed"
  /\ pending' = [pending EXCEPT ![c] = Relevant(c) \ Base(c)]
  /\ seen' = [seen EXCEPT ![c] = Relevant(c)]
  /\ phase' = [phase EXCEPT ![c] = "read"]
  /\ UNCHANGED <<open, placers, snap, file, told, said, known, after, counters>>

\* Atomic でない: 選んだメモを told に足して context に添える。
WriteTold(c) ==
  /\ phase[c] = "read"
  /\ told' = Base(c) \cup pending[c]
  /\ epoch' = Epoch(c)
  /\ said' = Say(pending[c])
  /\ known' = known \cup pending[c]
  /\ phase' = [phase EXCEPT ![c] = "done"]
  /\ after' = after \cup {c}
  /\ UNCHANGED <<open, placers, snap, file, pending, seen, compacted, compactions, lagging, snapc>>

\* Claude Code が context を compact する。model は添えられたメモを忘れる。ターンの間 (hook の途中の呼び出しが無い) に走る。
\* RecordLag でなければ、SessionStart の hook が回数を進めるところまでを同じステップにする。
Compact ==
  /\ compacted < MaxCompacts
  /\ ~lagging
  /\ \A c \in Calls : phase[c] \in {"idle", "done"}
  /\ compacted' = compacted + 1
  /\ known' = {}
  /\ said' = [m \in Memos |-> 0]
  /\ after' = {}
  /\ compactions' = IF ResetOnCompact /\ ~RecordLag THEN compactions + 1 ELSE compactions
  /\ lagging' = (ResetOnCompact /\ RecordLag)
  /\ UNCHANGED <<open, placers, snap, phase, file, pending, seen, told, epoch, snapc>>

\* RecordLag: compact の後の SessionStart の hook が、遅れて回数を進める。
Record ==
  /\ lagging
  /\ compactions' = compactions + 1
  /\ lagging' = FALSE
  /\ UNCHANGED <<open, placers, snap, phase, file, pending, seen, told, said, known, after, compacted, epoch, snapc>>

Next ==
  \/ \E m \in Memos, s \in Sessions : Place(m, s)
  \/ \E m \in Memos : Close(m)
  \/ \E c \in Calls, f \in Files : Touch(c, f)
  \/ \E c \in Calls : List(c) \/ Claim(c) \/ ReadTold(c) \/ WriteTold(c)
  \/ Compact
  \/ Record

Spec == Init /\ [][Next]_vars

\* 1 つのメモを添えるのは 1 つの context の中で高々 1 回 (並列の Read で同じメモを 2 回添えない)
AtMostOnce == \A m \in Memos : said[m] <= 1

\* 触ったファイルに関係するメモは、hook が済んだ時点で told にある (伝え漏れが無い)。
\* 関係するかは hook が読んだ写し (seen) で測る。読んだ後に置かれたメモは次に触ったときに伝える。
\* compact の後に told を空にする形では、compact より前に済んだ呼び出しは数えない。
NoneMissed ==
  \A c \in Calls : phase[c] = "done" /\ (~ResetOnCompact \/ c \in after) => seen[c] \subseteq told

\* 最後の compact より後に触ったファイルに関係するメモは、model が今の context で知っている。
Informed == \A c \in after : phase[c] = "done" => seen[c] \subseteq known

=============================================================================
