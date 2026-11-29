------------------------- MODULE HandoffTyped -------------------------
(* Handoff に、tell が「文面は入力欄に打ったが Enter を送らなかった」で失敗する第 3 の結果を足したモデル。
   Handoff の状態と動作はそのまま使い、送信の結果だけを広げる。

   - tell は文面を打った後、Enter の前に pane を読み直し、claude が前景でない、prompt が開いた、読めない、Enter を
     送れないときは error を返す (tell の submit)。文面は宛先の入力欄に残る。parkhand の tell は error を見ただけで
     戻す (parkhand の Runner.tell と revert)。SendTyped がこの結果、TypedRevert が今の戻し方。
   - 入力欄に残った文面は、宛先の利用者が Enter を押すと届く (UserEnter)。消せば届かない (UserClear)。
   - TypedMode が "revert" なら今の実装、"keep" なら直し方の案 (文面を打った後の失敗は spawn の foreground=false と
     同じく戻さず handed のまま残し、人に pane を知らせる)。
   - tell は打ちかけの文がある pane へは打たない (tell の typedRemainder)。残った文面のある宛先への Send と SendTyped は
     起きず、Handoff の「届かない」の結果だけが起きる。 *)
EXTENDS Handoff

CONSTANTS TypedMode  \* "revert" (今の実装) | "keep" (直し方の案)

ASSUME TypedMode \in {"revert", "keep"}

VARIABLES
  residue, \* 文面が入力欄に残っている宛先の集合
  typed    \* mod ごとの、今の失敗が「文面を打った後」だったか

typedVars == <<vars, residue, typed>>

TypedTypeOK ==
  /\ TypeOK
  /\ residue \subseteq Dests
  /\ typed \in [Mods -> BOOLEAN]

TypedInit == Init /\ residue = {} /\ typed = [m \in Mods |-> FALSE]

(* 文面を打った後に失敗する。Enter は送っていないが、文面は宛先の入力欄に残る。 *)
SendTyped(m) ==
  /\ pc[m] = "claimed" /\ dest[m] \in {"peer", "self"} /\ dest[m] \notin residue
  /\ pc' = [pc EXCEPT ![m] = "undelivered"]
  /\ typed'= [typed EXCEPT ![m] = TRUE]
  /\ residue' = residue \cup {dest[m]}
  /\ UNCHANGED <<memo, to, dest, deliveredTo, view, attempts, deliveries, sessions, live, seen, task, taskMemo, adoptedLive>>

(* 今の実装: 文面を打った後の失敗も、ほかの失敗と同じく open に戻す。 *)
TypedRevert(m) ==
  /\ TypedMode = "revert" /\ typed[m]
  /\ Revert(m)
  /\ typed' = [typed EXCEPT ![m] = FALSE]
  /\ UNCHANGED residue

(* 直し方の案: 文面を打った後の失敗は戻さない。メモは handed のまま宛先を持つ。 *)
TypedKeep(m) ==
  /\ TypedMode = "keep" /\ typed[m] /\ pc[m] = "undelivered"
  /\ pc' = [pc EXCEPT ![m] = "idle"]
  /\ view' = [view EXCEPT ![m] = "none"]
  /\ typed' = [typed EXCEPT ![m] = FALSE]
  /\ UNCHANGED <<memo, handoff, attempts, deliveries, sessions, live, seen, task, taskMemo, adoptedLive, residue>>

(* 宛先の利用者が入力欄に残った文面を Enter で送る。 *)
UserEnter(d) ==
  /\ d \in residue
  /\ residue' = residue \ {d}
  /\ deliveries' = deliveries + 1
  /\ deliveredTo' = d
  /\ UNCHANGED <<memo, to, dest, view, pc, attempts, sessions, live, seen, task, taskMemo, adoptedLive, typed>>

(* 宛先の利用者が入力欄の文面を消す。 *)
UserClear(d) ==
  /\ d \in residue
  /\ residue' = residue \ {d}
  /\ UNCHANGED <<vars, typed>>

TypedNext ==
  \/ /\ \/ \E m \in Mods :
            \/ \E d \in Dests : Claim(m, d)
            \/ Record(m) \/ Read(m) \/ Spawn(m)
            \/ (Send(m) /\ (dest[m] \in residue => pc'[m] = "undelivered")) \/ Discard(m) \/ AdoptWrite(m) \/ AdoptRemove(m)
            \/ (~typed[m] /\ Revert(m))
        \/ SessionExit \/ DaemonTick \/ DaemonStop
     /\ UNCHANGED <<residue, typed>>
  \/ \E m \in Mods : SendTyped(m) \/ TypedRevert(m) \/ TypedKeep(m)
  \/ \E d \in Dests : UserEnter(d) \/ UserClear(d)

TypedSpec == TypedInit /\ [][TypedNext]_typedVars

=============================================================================
