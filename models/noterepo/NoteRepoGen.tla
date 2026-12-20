-------------------------- MODULE NoteRepoGen --------------------------
(* NoteRepo から、実装 (links.js の edgeNoteRepo と mention の inNote) に解かせる入力と答えを書き出す。

   実装が受けない fetched と intent は入力に入れない。答えが fetched で変わるなら、同じ入力の答えが割れて modeltest が落とす。
   セッションの端点は ref と num を使わないので、値を潰して同じ入力にする。 *)
EXTENDS NoteRepo, Sequences, TLC

RefOf(e) == IF e.kind = "ref" THEN e.ref ELSE "none"
NumOf(e) == IF e.kind = "ref" THEN e.num ELSE 0

Input ==
  [beforeKind |-> before.kind, beforeHome |-> before.home, beforeRef |-> RefOf(before), beforeNum |-> NumOf(before),
   afterKind |-> after.kind, afterHome |-> after.home, afterRef |-> RefOf(after), afterNum |-> NumOf(after),
   n |-> n]

\* cfg の CONSTRAINT に置く。いつも TRUE なので探索は絞らない。
EmitCase == PrintT("case;" \o ToString(Input) \o ";" \o ToString(Resolve))

=============================================================================
