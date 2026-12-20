---------------------------- MODULE WorkGen ----------------------------
(* Work から、実装 (worklog.Store) を動かすテストの入力と答えを書き出す。worklog の model_test.go が modeltest で読む。

   - step: 操作 1 つと、その前後の状態。状態は記録と、保持期間を過ぎたか。
   - pair: ある状態で、どちらが先に動いてもよい操作 2 つ。
   - 記録が無いときの人の編集と、期限の切れていない記録の掃除のように、何も変えない操作も書き出す。実装が何も変えないことも
     答えになる。
   - Prompt や Exit のような外の出来事は、どの操作がどの状態に当たりうるかを決めるためにだけ動かし、書き出さない。 *)
EXTENDS Work, Sequences, TLC

State(w, e) == ToString([record |-> w, expired |-> e])

\* 書き出したものの key を TLC の値 1 に持ち、同じものを 2 度書き出さない。値は worker ごとなので、-workers 1 で回す。
ASSUME TLCSet(1, {})
Once(key, lines) == key \in TLCGet(1) \/ (TLCSet(1, TLCGet(1) \cup {key}) /\ lines)

Emit(op) ==
  Once(<<"step", op, work, expired, work', expired'>>,
       PrintT("step;" \o op \o ";" \o State(work, expired) \o ";" \o State(work', expired')))

Refuse(op) == UNCHANGED vars /\ Emit(op)

GenNext ==
  \/ Prompt \/ Stop \/ Exit \/ Resume \/ InferStart \/ InferFail
  \/ \E h \in hooks : RunHook(h) /\ Emit(h.kind)
  \/ InferWrite /\ Emit("infer")
  \/ Human /\ Emit("human")
  \/ ~work.present /\ Refuse("human")
  \/ Expire /\ Emit("expire")
  \/ Prune /\ Emit("prune")
  \/ ~(work.present /\ expired) /\ Refuse("prune")

GenSpec == Init /\ [][GenNext]_vars

\* 今の状態で、どの順に動いてもよい操作。
Ready ==
  {<<h.kind, h.id>> : h \in hooks}
    \cup (IF inferring THEN {<<"infer", 0>>} ELSE {})
    \cup (IF work.present /\ ~humanSet THEN {<<"human", 0>>} ELSE {})
    \cup {<<"prune", 0>>}

\* 状態ごとに pair を書き出す。cfg の CONSTRAINT に置くが、探索は絞らない。操作の種類と、2 つ以上ある種類が同じ状態は、
\* pair も同じなので飛ばす。
EmitPairs ==
  LET ready == Ready IN
  Once(<<"ready", {a[1] : a \in ready}, {k \in Kinds : Pending(k) > 1}, work, expired>>,
       \A a, b \in ready : a # b =>
         Once(<<"pair", a[1], b[1], work, expired>>,
              PrintT("pair;" \o a[1] \o ";" \o b[1] \o ";" \o State(work, expired))))

=============================================================================
