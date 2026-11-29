---------------------------- MODULE ResumeSend ----------------------------
(* daemon の tick が上限で止まった pane へ再開を送る回数を写したモデル。pane 1 枚の状態機械 (`monitor.Tick`) と、
   pane の一覧 (`PaneList`) からの欠落で状態を捨てる `forgetUnseen` を合成する。

   - tick は 1 ステップ。daemon の loop は 1 本の goroutine なので、tick の途中に transcript や一覧は変わらない
     (tick の間に変わる)。
   - 一覧に pane があれば、状態が無ければ監視中の状態を作って `monitor.Tick` を回す。一覧に無ければ状態を捨てる。
     一覧からの欠落は、rex の全列挙が閉じかけの session (conflict) を読み飛ばす場合と、前景の process が一瞬 claude で
     なくなる場合に起きる。どちらも次の tick で戻る。
   - 監視中に transcript の末尾が上限の entry で、解除からの経過が古すぎなければ待機に入る。待機明けに同じ entry なら
     Attempts が MaxRetries 未満のときだけ送って Attempts を 1 増やす。別の上限の entry なら待ち直し、Attempts は持ち越す。
     末尾が上限でなくなれば監視へ戻る (`standDown` は Attempts を 0 にする)。
   - KeepAttempts が TRUE なら、上限の entry ごとに送った回数を pane の状態と別に持ち、待機に入るときの Attempts を
     そこから取る (直し方の案、未実装)。 *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Uuids,         \* 上限の entry の uuid
  MaxRetries,    \* config の maxRetries
  MaxDrops,      \* pane が一覧から欠ける tick の数
  KeepAttempts   \* 送った回数を上限の entry ごとに pane の状態と別に持つか

None == "none"

VARIABLES
  cur,       \* transcript の末尾の上限の entry (None なら上限でない)
  used,      \* 末尾に現れた上限の entry
  fresh,     \* 解除からの経過が maxTurnAge 以内か
  present,   \* daemon が pane の状態 (paneEntry) を持っているか
  status,    \* 状態機械: monitoring / waiting
  attempts,  \* PaneState.Attempts
  turn,      \* PaneState.TurnUUID
  drops,     \* 一覧から欠けた tick の数
  sent,      \* 上限の entry ごとに実際に送った回数
  kept       \* KeepAttempts の案で持つ、上限の entry ごとの送った回数

vars == <<cur, used, fresh, present, status, attempts, turn, drops, sent, kept>>

TypeOK ==
  /\ cur \in Uuids \cup {None}
  /\ used \subseteq Uuids
  /\ fresh \in BOOLEAN
  /\ present \in BOOLEAN
  /\ status \in {"monitoring", "waiting"}
  /\ attempts \in 0..MaxRetries
  /\ turn \in Uuids \cup {None}
  /\ drops \in 0..MaxDrops
  /\ sent \in [Uuids -> Nat]
  /\ kept \in [Uuids -> Nat]

\* 最初の上限に当たった直後。daemon はまだ pane の状態を持っていない。
Init ==
  /\ cur = CHOOSE u \in Uuids : TRUE
  /\ used = {cur}
  /\ fresh = TRUE
  /\ present = FALSE
  /\ status = "monitoring"
  /\ attempts = 0
  /\ turn = None
  /\ drops = 0
  /\ sent = [u \in Uuids |-> 0]
  /\ kept = [u \in Uuids |-> 0]

--------------------------------------------------------------------------------
\* Claude Code 側の出来事 (tick の間に起きる)

\* 利用者か本体が再開し、末尾が上限でなくなる。
Recover ==
  /\ cur /= None
  /\ cur' = None
  /\ UNCHANGED <<used, fresh, present, status, attempts, turn, drops, sent, kept>>

\* 新しい依頼がまた上限に当たる。
NewLimit ==
  /\ \E u \in Uuids \ used :
       /\ cur' = u
       /\ used' = used \cup {u}
       /\ fresh' = TRUE
  /\ UNCHANGED <<present, status, attempts, turn, drops, sent, kept>>

\* 解除から maxTurnAge が過ぎる。
Age ==
  /\ fresh
  /\ fresh' = FALSE
  /\ UNCHANGED <<cur, used, present, status, attempts, turn, drops, sent, kept>>

--------------------------------------------------------------------------------
\* daemon の tick

\* 一覧から pane が欠けた tick。`forgetUnseen` が状態を捨てる。
TickDropped ==
  /\ drops < MaxDrops
  /\ drops' = drops + 1
  /\ present' = FALSE
  /\ status' = "monitoring"
  /\ attempts' = 0
  /\ turn' = None
  /\ UNCHANGED <<cur, used, fresh, sent, kept>>

\* 一覧に pane がある tick。状態が無ければ監視中の状態を作ってから `monitor.Tick` を回す。待機の起床時刻は過ぎている
\* (待機中の tick で何もしない tick は状態を変えないので省く)。
TickListed ==
  /\ present' = TRUE
  /\ LET st == IF present THEN status ELSE "monitoring"
         at == IF present THEN attempts ELSE 0
         tu == IF present THEN turn ELSE None
     IN
       CASE st = "monitoring" ->
              \* tickMonitoring: 上限で古すぎなければ待機に入る。Attempts は今の値 (新しい状態なら 0) のまま。
              IF cur /= None /\ fresh
                THEN /\ status' = "waiting"
                     /\ turn' = cur
                     /\ attempts' = IF KeepAttempts THEN kept[cur] ELSE at
                     /\ UNCHANGED <<sent, kept>>
                ELSE /\ status' = st /\ attempts' = at /\ turn' = tu
                     /\ UNCHANGED <<sent, kept>>
         [] cur = None ->
              \* tickWaiting: 上限でなくなった。standDown。
              /\ status' = "monitoring" /\ attempts' = 0 /\ turn' = None
              /\ UNCHANGED <<sent, kept>>
         [] cur /= tu ->
              \* 待っている間に別の上限に当たった。待ち直し、Attempts は持ち越す。
              /\ status' = "waiting" /\ attempts' = at /\ turn' = cur
              /\ UNCHANGED <<sent, kept>>
         [] at >= MaxRetries ->
              \* sendAtWake: 上限の回数に達した。送らず長いクールダウン。
              /\ status' = "waiting" /\ attempts' = at /\ turn' = cur
              /\ UNCHANGED <<sent, kept>>
         [] OTHER ->
              \* sendAtWake: 送る。
              /\ status' = "waiting" /\ attempts' = at + 1 /\ turn' = cur
              /\ sent' = [sent EXCEPT ![cur] = @ + 1]
              /\ kept' = [kept EXCEPT ![cur] = @ + 1]
  /\ UNCHANGED <<cur, used, fresh, drops>>

Next == Recover \/ NewLimit \/ Age \/ TickDropped \/ TickListed

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
\* 1 つの上限の entry への再開の送信は MaxRetries 回まで。
SendsBounded == \A u \in Uuids : sent[u] <= MaxRetries

=============================================================================
