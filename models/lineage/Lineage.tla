------------------------------ MODULE Lineage ------------------------------
(* 作業を渡す操作 (spawn、park hand、tell) と系譜の記録、待ちの辺 (edge add) を写す (#865)。                *)
(* 確かめるのは、渡した作業が同じセッションへ戻ることと、待ちの辺が輪になって誰も進めないことを、             *)
(* 防げるか、防げないなら読む側が見せるか。                                                              *)
(*                                                                                                    *)
(*   Spawn        parkcli の recordSpawn。子は新しい ID のセッション (spawn.Runner)                     *)
(*   Hand         parkcli の recordHand。宛先は生きているセッションか、新しく起こしたセッション             *)
(*   Tell         tell。系譜には書かない                                                                *)
(*   AppSpawn     依存図のアプリからの spawn。起こした側が無い組は誰の渡した先にもならない (lineage.Put)    *)
(*   EdgeAdd      edge.Store の Add。セッションが自由に書く。自分との辺だけ断る                           *)
(*   Finish       待っている相手が全部済んだセッションが作業を終える                                      *)
(*   Listed、Returns  handoffs の List (lineage.Descendants)                                           *)
(*   Stuck        deps/graph の markStuck (Deadlock は dag の Reach)                                    *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Sessions,      \* セッションの ID
  Tells,         \* tell を動かすか。tell は told だけを変えるので、told を読まない性質の cfg では止めて状態を減らす
  ShowReturn,    \* 渡した先の一覧が、呼んだセッションへ渡し返した先に印を付けるか
  ShowWaitLoop   \* 依存図が、完了していない待ちの輪のノードを止まっていると見せるか

VARIABLES
  born,      \* 起きたことのあるセッション
  done,      \* 作業を終えたセッション
  lineage,   \* 系譜の組 <<起こした側, 起こされた側, 経路>>
  told,      \* tell で文面を送った組 <<送った側, 宛先>>。どこにも記録されない
  waits      \* 待ちの辺 <<before, after>>。before が済まないと after を始められない

vars == <<born, done, lineage, told, waits>>

\* fork (会話を写して起こす) は、新しい ID のセッションを起こす点で spawn と同じなので分けない。
Vias == {"spawn", "hand"}

TypeOK ==
  /\ born \subseteq Sessions
  /\ done \subseteq born
  /\ lineage \subseteq Sessions \X Sessions \X Vias
  /\ told \subseteq Sessions \X Sessions
  /\ waits \subseteq Sessions \X Sessions

Init ==
  /\ born = {}
  /\ done = {}
  /\ lineage = {}
  /\ told = {}
  /\ waits = {}

\* 系譜の置き場は親と子の組が鍵なので、同じ組を書き直すと経路が入れ替わる。
Put(p, c, via) == {r \in lineage : <<r[1], r[2]>> # <<p, c>>} \cup {<<p, c, via>>}

AppSpawn(c) ==
  /\ c \notin born
  /\ born' = born \cup {c}
  /\ UNCHANGED <<done, lineage, told, waits>>

Spawn(p, c) ==
  /\ p \in born
  /\ c \notin born
  /\ born' = born \cup {c}
  /\ lineage' = Put(p, c, "spawn")
  /\ UNCHANGED <<done, told, waits>>

\* 自分へ渡したメモ (c = p) は組にしない。
Hand(p, c) ==
  /\ p \in born
  /\ c # p
  /\ born' = born \cup {c}
  /\ lineage' = Put(p, c, "hand")
  /\ UNCHANGED <<done, told, waits>>

Tell(p, c) ==
  /\ Tells
  /\ p \in born
  /\ c \in born \ {p}
  /\ told' = told \cup {<<p, c>>}
  /\ UNCHANGED <<born, done, lineage, waits>>

EdgeAdd(b, a) ==
  /\ b \in born
  /\ a \in born \ {b}
  /\ waits' = waits \cup {<<b, a>>}
  /\ UNCHANGED <<born, done, lineage, told>>

Finish(s) ==
  /\ s \in born \ done
  /\ \A b \in Sessions : <<b, s>> \in waits => b \in done
  /\ done' = done \cup {s}
  /\ UNCHANGED <<born, lineage, told, waits>>

Next ==
  \/ \E c \in Sessions : AppSpawn(c)
  \/ \E p, c \in Sessions : Spawn(p, c)
  \/ \E p, c \in Sessions : Hand(p, c)
  \/ \E p, c \in Sessions : Tell(p, c)
  \/ \E b, a \in Sessions : EdgeAdd(b, a)
  \/ \E s \in Sessions : Finish(s)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
Succ(R, s) == {y \in Sessions : <<s, y>> \in R}

RECURSIVE Closure(_, _)
Closure(R, S) ==
  LET T == S \cup UNION {Succ(R, x) : x \in S}
  IN  IF T = S THEN S ELSE Closure(R, T)

\* s から R の辺を 1 本以上たどって着くセッション。
Reach(R, s) == Closure(R, Succ(R, s))

Handed == {<<r[1], r[2]>> : r \in lineage}
Spawned == {<<r[1], r[2]>> : r \in {x \in lineage : x[3] # "hand"}}

\* 渡した先の一覧に載るセッション。root 自身は載せない。
Listed(root) == Reach(Handed, root) \ {root}

\* 一覧が「ここから呼んだセッションへ渡し返した」と印を付けるか。
Returns(root, d) == ShowReturn /\ <<d, root>> \in Handed

\* 依存図が止まっていると見せるか (完了していない待ちの輪)。
Stuck(s) == ShowWaitLoop /\ s \in Reach(waits, s) /\ s \notin done

-----------------------------------------------------------------------------
\* 自分を自分の渡した先にする組は無い。
NoSelfLineage == \A r \in lineage : r[1] # r[2]

\* 起こした先は新しいセッションなので、起こした組だけをたどっても同じセッションへ戻らない。
SpawnNeverReturns == \A s \in Sessions : s \notin Reach(Spawned, s)

\* 渡した作業が巡って呼んだセッションへ戻る形になったら、一覧のどこかに印が付く。
ReturnShown ==
  \A root \in Sessions :
    root \in Reach(Handed, root) => \E d \in Listed(root) : Returns(root, d)

\* 待ちの輪の中にいて作業を終えていないセッションは、止まっていると見える。
WaitLoopShown ==
  \A s \in Sessions : (s \in Reach(waits, s) /\ s \notin done) => Stuck(s)

\* 系譜を書く操作は、待ちの辺を増やさない。
LineageAddsNoWait == [][lineage' # lineage => waits' = waits]_vars

\* 以下は成り立たない (violated を期待する cfg が並べる)。
\* 渡した作業は呼んだセッションへ戻らない。park hand は生きているセッションへ渡せるので破れる。
NoReturn == \A s \in Sessions : s \notin Reach(Handed, s)

\* tell での渡し返しも一覧に出る。tell は記録を残さないので破れる。
ToldReturnShown ==
  \A root \in Sessions :
    root \in Reach(Handed \cup told, root) => \E d \in Listed(root) : Returns(root, d)

\* 完了していない待ちの輪はできない。辺はセッションが自由に書くので破れる。
NoWaitLoop == \A s \in Sessions : ~(s \in Reach(waits, s) /\ s \notin done)
=============================================================================
