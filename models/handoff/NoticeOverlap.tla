-------------------------- MODULE NoticeOverlap --------------------------
(* 1 つの tool の結果に、メモの知らせと同じ repo のセッションの知らせを添える順序を写したモデル。

   - どちらの知らせも、選ぶのと「伝えた」に足すのを 1 回の update で行う (FileNotice.tla の Atomic)。2 つの知らせの
     update は別のステップなので、並列の tool の hook と交錯する。
   - メモの知らせは、そのメモの files を触った呼び出しだけが運べる。同じファイルをもう一度触るとは限らない。
     セッションの知らせは、どの呼び出しでも運べる。
   - Mode:
       both       2 つの hook がそれぞれ添える
       memoFirst  メモを添えたら、セッションの知らせは選ばずに次の結果へ回す
       peerFirst  セッションの知らせを添えたら、メモは選ばずに次の結果へ回す
       drop       2 つとも選んで伝えたことにし、両方あればメモだけを添える
   - compact は置かない。伝えた記録を空にした後は、始まりと同じ状態から同じ手順を繰り返すだけになる。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS Calls, Mode

VARIABLES
  phase,    \* 呼び出しの段
  hit,      \* メモの files を触った呼び出しか
  memoTold, \* メモを伝えたことにしたか
  peerTold, \* セッションを伝えたことにしたか
  guides    \* 呼び出しの結果に添えた知らせ

vars == <<phase, hit, memoTold, peerTold, guides>>

TypeOK ==
  /\ phase \in [Calls -> {"idle", "first", "second", "done"}]
  /\ hit \in [Calls -> BOOLEAN]
  /\ memoTold \in BOOLEAN
  /\ peerTold \in BOOLEAN
  /\ guides \in [Calls -> SUBSET {"memo", "peer"}]

Init ==
  /\ phase = [c \in Calls |-> "idle"]
  /\ hit = [c \in Calls |-> FALSE]
  /\ memoTold = FALSE
  /\ peerTold = FALSE
  /\ guides = [c \in Calls |-> {}]

Run(c, h) ==
  /\ phase[c] = "idle"
  /\ phase' = [phase EXCEPT ![c] = "first"]
  /\ hit' = [hit EXCEPT ![c] = h]
  /\ UNCHANGED <<memoTold, peerTold, guides>>

\* 1 つ目に選ぶ知らせ。peerFirst だけがセッションから選ぶ。
IsMemoStep(c) == (phase[c] = "first") = (Mode # "peerFirst")

\* 1 つ添えたら 2 つ目を選ばずに済ませる形。
Defers == Mode \in {"memoFirst", "peerFirst"}

After(c, said) == IF phase[c] = "first" /\ ~(Defers /\ said) THEN "second" ELSE "done"

ClaimMemo(c) ==
  /\ phase[c] \in {"first", "second"} /\ IsMemoStep(c)
  /\ LET new == hit[c] /\ ~memoTold IN
       /\ memoTold' = (memoTold \/ new)
       /\ guides' = [guides EXCEPT ![c] = IF new THEN @ \cup {"memo"} ELSE @]
       /\ phase' = [phase EXCEPT ![c] = After(c, new)]
  /\ UNCHANGED <<hit, peerTold>>

ClaimPeer(c) ==
  /\ phase[c] \in {"first", "second"} /\ ~IsMemoStep(c)
  /\ LET new == ~peerTold
         shown == new /\ ~(Mode = "drop" /\ "memo" \in guides[c]) IN
       /\ peerTold' = TRUE
       /\ guides' = [guides EXCEPT ![c] = IF shown THEN @ \cup {"peer"} ELSE @]
       /\ phase' = [phase EXCEPT ![c] = After(c, new)]
  /\ UNCHANGED <<hit, memoTold>>

Next == \E c \in Calls : (\E h \in BOOLEAN : Run(c, h)) \/ ClaimMemo(c) \/ ClaimPeer(c)

Spec == Init /\ [][Next]_vars

\* 1 つの結果に添える知らせは高々 1 つ。
OneGuide == \A c \in Calls : Cardinality(guides[c]) <= 1

\* メモの files を触った呼び出しが済んだら、メモは伝わっている。次に触るまで待たせない。
MemoNotMissed == \A c \in Calls : phase[c] = "done" /\ hit[c] => memoTold

\* 伝えたことにした知らせは、どれかの結果に添えてある。
ToldIsShown ==
  /\ memoTold => \E c \in Calls : "memo" \in guides[c]
  /\ peerTold => \E c \in Calls : "peer" \in guides[c]

\* 何も添えずに済んだ呼び出しがあれば、セッションは伝わっている。回した知らせは、次の空いた結果で必ず伝わる。
PeerNotMissed == \A c \in Calls : phase[c] = "done" /\ guides[c] = {} => peerTold

=============================================================================
