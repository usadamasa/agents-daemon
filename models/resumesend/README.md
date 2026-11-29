# 再開の送信の回数のモデル (TLA+)

daemon の tick が上限で止まった pane へ再開を送る回数を、pane 1 枚の状態機械 (`monitor.Tick`) と、pane の一覧からの
欠落で状態を捨てる `forgetUnseen` (`daemon` パッケージ) を合成して TLA+ に写したもの。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

| cfg | 実装 | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `ResumeSendDropped.cfg` | 以前の実装 | `SendsBounded`: 1 つの上限の entry への再開の送信は MaxRetries 回まで | 破れる (`violated`)。pane が 1 tick 一覧から欠けると `forgetUnseen` が Attempts ごと状態を捨て、次の tick で同じ entry から Attempts 0 で待機に入り直して、もう 1 巡送る |
| `ResumeSendNoDrop.cfg` | 以前の実装で、一覧から欠けない | `SendsBounded` | 成り立つ。破れるのは一覧からの欠落のため |
| `ResumeSendKept.cfg` | 今の実装: 送った回数を session と上限の entry ごとに pane の状態と別に持ち、待機に入るときの Attempts をそこから取る | `SendsBounded` | 成り立つ |

一覧から pane が欠ける経路は 2 つある。rex の全列挙が閉じかけの session (conflict) を読み飛ばす場合 (`rex` の
`snapshot`、読み飛ばしそのものは `models/rexlist` が持つ) と、前景の process が一瞬 claude でなくなる場合
(`blockstate` の agent の判定)。どちらも次の tick で戻るので、モデルでは欠ける tick を数 (MaxDrops) で抑え、
欠けた次の tick に戻れるようにする。

`ResumeSendDropped.cfg` と同じ交錯を、fake の client で一覧から pane を 1 tick 抜いて `daemon/invariants_test.go` が持つ。
今の実装は試行回数を daemon のメモリ (`keepAttempts`) に残すので、daemon を起こし直すと数え直す。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `TickDropped` | `daemonRuntime.tick` で一覧に pane が無く、`forgetUnseen` がその paneEntry を消す |
| `TickListed` | `daemonRuntime.tickPane` (状態が無ければ `PaneState{}` を作る) と `monitor.Tick`、その後の `keepAttempts` (session と `PaneState.TurnUUID` (上限の entry の鍵) ごとの回数から Attempts を戻し、残す) |
| `TickListed` の監視中の枝 | `tickMonitoring` と `Decide` (上限で古すぎなければ待機。Attempts は触らない) |
| `TickListed` の待機中の枝 | `tickWaiting` (上限でなくなれば `standDown`、別の entry なら待ち直し) と `sendAtWake` (Attempts が MaxRetries 以上なら送らない) |
| `Recover`、`NewLimit`、`Age` | transcript の末尾が上限でなくなる、新しい上限の entry が足される、解除から `maxTurnAge` が過ぎる |

## 前提

- 上限の entry 2 つ、MaxRetries は 2、一覧から欠ける tick は 2 回まで。
- 待機中の tick は起床時刻を過ぎているものだけを写す。起床前の tick は状態を変えない。
- 一時エラー (`KindTransient`) の再送は写さない。`sendAtWake` の一時エラーの枝は回数に上限を置かない作りで
  (`transientBackoff` が待ち時間を伸ばす)、この性質の対象外。
- pane が claude でない tick (`OutcomeNotClaudeAgent`) と permission prompt が開いた tick は、送らずに待機を延ばすだけなので
  省く。週の上限の解除が遠い場合 (`weeklyFar`) と spend limit も省く。
- 送信の失敗 (`OutcomeSendError`) は省く。Attempts は送る前に増えるので、失敗しても回数は数えられる。
- TLC の結果は上の大きさでの有界の検査で、証明ではない。
