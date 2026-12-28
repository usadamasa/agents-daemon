# rex の購読の cache のモデル (TLA+)

rex の event の購読で shell の block の状態の cache を保つ手順 (`watch.Watcher` の `once`、`drain`、`apply`、`fill`) を、
rex の block の作成・状態の変化・閉鎖と、購読の切断に交錯させて TLA+ に写したもの。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

| cfg | 実装 | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `RexWatch.cfg` | 今の実装 | `NoRegress`: 公開された cache (w.mu の外で読める cache) で、block の版が戻らない。全列挙や Fill より古い状態が見えない | 成り立つ。全列挙の後と Fill の後に Sync を打ち、その seq までの event を公開前か w.mu を持ったまま当てる |
| | | `CatchesUp`: 購読が続き、積まれた event を当て終えて Fill の途中でもないとき、公開された cache は rex の block の集合と状態に一致する | 成り立つ。購読を張ってから全列挙するので、全列挙の後の変化は event として必ず届く |
| | | `PublishedIsSynced`: cache を公開している間は、全列挙の後の Sync の seq まで当て終えている (w.cache は nil か同期済み) | 成り立つ。購読が切れたら公開をやめる |
| | | `MutexReleased` (liveness): 公開した後に w.mu を持って当てている間は、いずれ離す | 成り立つ。Sync の seq までの event は全部届く |
| `RexWatchLossy.cfg` | rex が seq を振った event を 1 つ届けない | `CatchesUp` | 破れる (`violated`)。届かなかった変化は cache に当たらないまま残る |
| `RexWatchLossyStall.cfg` | 同上 | `MutexReleased` | 破れる。Fill の後の drain が、届かない event の seq まで w.mu を持ったまま期限無しに待ち、daemon の tick の `PaneList` が止まる |
| `RexWatchNoSnapshotSync.cfg` | 全列挙の直後に公開する (Sync を待たない) | `NoRegress` | 破れる。全列挙が読んだ変化より古い event が、公開した cache に当たる。全列挙の後に Sync を打つ根拠 |
| `RexWatchNoFillSync.cfg` | Fill で埋めてすぐ w.mu を離す | `NoRegress` | 破れる。Fill が読んだ状態より古い event が、公開した cache に当たる。Fill の後に Sync を打つ根拠 |
| `RexWatchSnapshotFirst.cfg` | 全列挙の後に購読を張る | `CatchesUp` | 破れる。全列挙と購読の間の変化が event にも全列挙にも乗らない。購読を先に張る根拠 |

`RexWatchLossy.cfg` と `RexWatchLossyStall.cfg` は、rex が Sync の応答の seq までの event を必ず届けるという前提
(`control` パッケージの `CallSeq`) が破れた場合を見る。届くのが遅れるだけでも、遅れている間は w.mu が離れない
(`MutexReleased` の反例は届かないまま止まる形)。実装は drain に期限 (`drainTimeout`) を置き、期限が切れたら w.mu を離して
購読を張り直す (張り直すまでの間は全列挙で取る)。モデルは期限を写さないので、`RexWatchLossyStall.cfg` は期限の無い形の
反例として残す。期限で止まらないことを `watch/invariants_test.go` が、届くのが 1 時間後の event で確かめる。
`RexWatchLossyStall.cfg` だけは block を 1 つにしてある。liveness の反例は TLC が探索の途中では約 60 秒ごとにしか
検査しないので、状態の全部を数秒で探索し終える大きさにして、終わりの検査で反例を出す (#810)。
<!-- rex-premise: 1.0.0 api 応答の seq は request を始めた時点で積んでいた最後の event の seq で、その seq までの event は同じ接続で欠けずに順に届く -->

## ほかのモデルとの関係

- 全列挙が session の一覧の後に閉じた session (not found) を読み飛ばすことと、server の停止で失敗することは
  `models/rexlist` が持つ。このモデルの全列挙は block の一覧を 1 ステップで読み、block を 1 つずつ読む。一覧の後に閉じた
  block の読み飛ばしだけを写し、session の単位の読み飛ばしと失敗は写さない (rexlist の側の性質に任せる)。
- 包みの sh (`rex/wrap`) の `c()` が `block ls` で数えてから `session kill` を打つまでの間に利用者がタブを足す交錯は、
  `models/reapcount` が reaper の数えると閉じるの間と同じ形で覆う。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `Create`、`Change`、`Close` | rex の block_created、block_event (program_status_changed、process_changed など)、block_closed。状態の変化と同時に購読の接続へ積む |
| `Subscribe` | `once` の `subscribe` (attach_all) |
| `SnapList`、`SnapFetch` | `Reads.Snapshot` (`rex` の `snapshot`: `list_blocks` の後に block ごとに `fetchBlock`。not found は読み飛ばす) |
| `SyncFirst` | `once` の `stream.Sync` と、`drain` の前の `held: true` |
| `Drain` | `run.drain` (seq が upTo になるまで `next` と `apply`)。終わったら `w.set(cache)` か w.mu を離す。`drainTimeout` の期限切れは写さない |
| `Live` | `once` の loop の `next` と `apply` |
| `FillRead` | `apply` の `fill` の `Reads.Fill` (閉じた block は返さない) |
| `FillSync` | `fill` の `stream.Sync`、`hold`、`cache.Put`、`drain`。drain の中の Fill は外の drain の upTo まで延ばす |
| `Disconnect` | 購読の接続が切れ、`once` が返って `loop` が `w.set(nil)` を打つ |

## 前提

- block 2 つ (作り直さない)、状態の変化は全体で 2 回、購読の切断は 1 回。
- session の作成・破棄 (session_created の session ごとの Fill、session_destroyed) と view の読み直しは写さない。
  session_destroyed は block_closed をまとめたものとして同じ形になる。
- 全列挙の block の一覧と、Fill の 1 回の読み取りは、それぞれ 1 ステップにしている。
- cache の各 block には、どの版の rex を写しているかを ghost で持つ。cache に無い block の版は、全列挙が「無い」と読んだ
  時点か、block_closed を当てた時点の rex の版。
- drain の中の Fill (nested) は、外の drain の upTo と Fill の後の Sync の seq の大きい方まで当てる形にまとめる。
  内側の drain の upTo は外側以上なので、外側の loop は内側が終わった時点で抜ける。
- watcher の段にだけ弱い公平性を置く。rex の変化と購読の切断は止まってもよい。
- TLC の結果は上の大きさでの有界の検査で、証明ではない。
