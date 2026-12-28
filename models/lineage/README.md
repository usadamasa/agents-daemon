# 作業を渡す操作と系譜のモデル (TLA+)

作業を渡す操作 (`spawn`、`park hand`、`tell`) と系譜の記録 (`lineage/`)、
セッションが書く待ちの辺 (`edge add`) を写したもの (#865)。
確かめるのは、渡した作業が同じセッションへ戻り続ける形 (委譲ループ) と、
待ちの辺が輪になって誰も進めない形 (行き詰まり) を、防げるか、防げないなら読む側が見せるか。
回し方と期待の書き方は [handoff の README](../handoff/README.md) と同じ (`task model-check`)。

| cfg | 性質 | 成り立つ理由 |
| ---- | ---- | ---- |
| `Lineage.cfg` | `NoSelfLineage`: 自分を自分の渡した先にする組は無い | `lineage.Put` が親と子の同じ組を断り、`park hand` は自分へ渡したメモを組にしない |
| | `SpawnNeverReturns`: 起こした組だけをたどっても同じセッションへ戻らない | `spawn` の子は新しい ID のセッション |
| | `ReturnShown`: 渡した作業が巡って呼んだセッションへ戻る形になったら、渡した先の一覧のどこかに印が付く | `handoffs` が、呼んだセッションへ `park hand` で渡した先に `returned` を付ける |
| | `WaitLoopShown`: 待ちの輪の中にいて作業を終えていないセッションは、止まっていると見える | 依存図が輪のノードに `deadlock` を付け、完了していなければ `stuck` にする |
| | `LineageAddsNoWait`: 系譜を書く操作は待ちの辺を増やさない | 系譜は `edges/` と別の置き場に書く (#172) |
| `LineageNoReturn.cfg` | `NoReturn` が破れる (`violated` を期待) | `park hand` は生きているセッションへ渡せるので、渡した先が呼んだセッションへ渡し返せる。結果を返す使い方と見分けられないので、防がずに見せる |
| `LineageUnmarked.cfg` | `ReturnShown` が破れる (`violated` を期待) | 一覧が印を付けないと、渡し返しを読む側が見分けられない。`returned` を足した根拠 |
| `LineageTellBack.cfg` | `ToldReturnShown` が破れる (`violated` を期待) | 受け入れた限界。`tell` と `SendMessage` は記録を残さないので、文面での渡し返しは一覧に出ない |
| `LineageNoWaitLoop.cfg` | `NoWaitLoop` が破れる (`violated` を期待) | 待ちの辺はセッションが自由に書く。`edge add` が断るのは自分との辺だけ |
| `LineageWaitLoopHidden.cfg` | `WaitLoopShown` が破れる (`violated` を期待) | 輪を止まっていると見せないと、誰も進めないことが図から読めない |

性質を実装で担保するテストは [conformance.md](../conformance.md) が持つ。

## 前提

- 系譜の置き場は親と子の組が鍵で、同じ組へ何度渡しても 1 件になる。渡した回数は数えない。
- fork (会話を写して起こす) は、新しい ID のセッションを起こす点で `spawn` と同じなので分けない。
- `tell` は `told` だけを変える。`told` を読まない性質の cfg では `Tells = FALSE` にして状態を減らす。
- 依存図のアプリからの `spawn` は起こした側が無く、誰の渡した先にもならない。
- 記録の掃除 (保持期間) は写さない。消えた組は一覧から抜けるだけで、印の付け方は変わらない。
- 待ちの辺の端点はセッションだけを写す。タスクや PR の端点、daemon が導く辺は [prlink](../prlink/README.md) が持つ。
