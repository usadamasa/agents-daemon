---------------------------- MODULE ReapCount ----------------------------
(* 起こした rex session を、block を数えてから閉じる 2 つの主体 (包みの c() と daemon の reaper) と、同じ session に
   タブを足す主体 (利用者、agents-daemon spawn) の交錯を写したモデル。SpawnedClose が 1 つに縮めた pane を数で持つ。

   - 起こした session は、包みの pane (own) と、後から足したタブ (tabs) を持つ。
   - c() は claude が終わると `block ls` で session の block を数え (WCount)、自分の block だけなら `session kill` で
     session を閉じる (WKill)。どちらでも最後に包みの pane が閉じる。
   - reaper は印のある session の block を SessionBlocks で数え (RCount)、0 なら SessionKill で閉じる (RKill)。
   - 利用者は rex の画面から、生きている session にいつでもタブを足せる (UserAdd)。spawn は session を指して NewWindow で
     タブを足す (SpawnAdd)。足したタブは利用者が閉じうる (CloseTab)。
   - 数えると閉じるは rex への別々の問い合わせで、間にタブが足されうる。KillMode が "split" なら今の実装。"atomic" は
     rex が「数えた block の数が今も同じなら閉じる」を 1 回の操作で受ける形で、rex にこの操作は無い (rex の docs の
     session kill は条件を取らない)。
   - Lock が TRUE なら、c()、reaper、spawn が同じロック (印の置き場の lock を想定) を数える前から閉じた後まで取る形。
     利用者のタブはロックの外。 *)
EXTENDS Naturals

CONSTANTS
  KillMode, \* "split" | "atomic"
  Lock,     \* c()、reaper、spawn が同じロックを取るか
  UserAdds, \* 利用者がタブを足すか
  MaxTabs   \* 足すタブの数の上限

ASSUME KillMode \in {"split", "atomic"}

VARIABLES
  live,     \* session が rex にあるか
  own,      \* 包みの pane があるか
  tabs,     \* 後から足したタブの数
  added,    \* 足したタブの延べ数 (MaxTabs で止める)
  wpc,      \* 包みの段: running / exited / counted / done
  wn,       \* c() が数えた block の数
  rpc,      \* reaper の段: idle / counted
  holder,   \* ロックを持つ主体: none / wrap / reaper
  killedTab \* 足したタブが残っている session を閉じた主体の集合

vars == <<live, own, tabs, added, wpc, wn, rpc, holder, killedTab>>

TypeOK ==
  /\ live \in BOOLEAN /\ own \in BOOLEAN
  /\ tabs \in 0..MaxTabs /\ added \in 0..MaxTabs
  /\ wpc \in {"running", "exited", "counted", "done"}
  /\ wn \in 0..(MaxTabs + 1)
  /\ rpc \in {"idle", "counted"}
  /\ holder \in {"none", "wrap", "reaper"}
  /\ killedTab \subseteq {"wrap", "reaper"}

Init ==
  /\ live = TRUE /\ own = TRUE /\ tabs = 0 /\ added = 0
  /\ wpc = "running" /\ wn = 0 /\ rpc = "idle" /\ holder = "none"
  /\ killedTab = {}

Blocks == (IF own THEN 1 ELSE 0) + tabs

Free(who) == Lock => holder \in {"none", who}
Take(who) == holder' = IF Lock THEN who ELSE holder
Release == holder' = "none"

\* who が session を閉じる。足したタブが残っていれば who を記録する。
Kill(who) ==
  /\ live' = FALSE /\ own' = FALSE /\ tabs' = 0
  /\ killedTab' = IF tabs > 0 THEN killedTab \cup {who} ELSE killedTab

-----------------------------------------------------------------------------
\* 包み (rex/wrap の sessionScript)

WExit ==
  /\ wpc = "running"
  /\ wpc' = "exited"
  /\ UNCHANGED <<live, own, tabs, added, wn, rpc, holder, killedTab>>

\* `block ls -s "$REX_BLOCK"`。session が無ければ (人が閉じた) 失敗し、閉じない側へ倒す。
WCount ==
  /\ wpc = "exited" /\ Free("wrap")
  /\ wpc' = "counted"
  /\ wn' = IF live THEN Blocks ELSE 0
  /\ Take("wrap")
  /\ UNCHANGED <<live, own, tabs, added, rpc, killedTab>>

\* 自分の block だけなら `session kill`。どちらでも包みの pane は閉じる。
WKill ==
  /\ wpc = "counted"
  /\ wpc' = "done"
  /\ IF wn = 1 /\ live /\ (KillMode = "atomic" => Blocks = 1)
       THEN Kill("wrap")
       ELSE /\ own' = FALSE
            /\ UNCHANGED <<live, tabs, killedTab>>
  /\ IF Lock THEN Release ELSE UNCHANGED holder
  /\ UNCHANGED <<added, wn, rpc>>

-----------------------------------------------------------------------------
\* reaper (reaper.reapOne)

RCount ==
  /\ rpc = "idle" /\ live /\ Blocks = 0 /\ Free("reaper")
  /\ rpc' = "counted"
  /\ Take("reaper")
  /\ UNCHANGED <<live, own, tabs, added, wpc, wn, killedTab>>

RKill ==
  /\ rpc = "counted"
  /\ rpc' = "idle"
  /\ IF live /\ (KillMode = "atomic" => Blocks = 0)
       THEN Kill("reaper")
       ELSE UNCHANGED <<live, own, tabs, killedTab>>
  /\ IF Lock THEN Release ELSE UNCHANGED holder
  /\ UNCHANGED <<added, wpc, wn>>

-----------------------------------------------------------------------------
\* タブを足す・閉じる

UserAdd ==
  /\ UserAdds /\ live /\ added < MaxTabs
  /\ tabs' = tabs + 1 /\ added' = added + 1
  /\ UNCHANGED <<live, own, wpc, wn, rpc, holder, killedTab>>

\* spawn の NewWindow。Lock ならロックを取って、session が居るのを確かめてから足し、離す (1 ステップ)。
SpawnAdd ==
  /\ live /\ added < MaxTabs /\ (Lock => holder = "none")
  /\ tabs' = tabs + 1 /\ added' = added + 1
  /\ UNCHANGED <<live, own, wpc, wn, rpc, holder, killedTab>>

CloseTab ==
  /\ tabs > 0
  /\ tabs' = tabs - 1
  /\ UNCHANGED <<live, own, added, wpc, wn, rpc, holder, killedTab>>

Next == WExit \/ WCount \/ WKill \/ RCount \/ RKill \/ UserAdd \/ SpawnAdd \/ CloseTab

Spec == Init /\ [][Next]_vars

\* session を閉じるのは、足したタブが残っていないときだけ。
NoKillAddedTab == killedTab = {}

\* 同じ性質を reaper に絞ったもの。
NoReaperKillAddedTab == "reaper" \notin killedTab

=============================================================================
