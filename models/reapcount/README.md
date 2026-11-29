# 数えてから session を閉じる手順のモデル (TLA+)

起こした rex session の block を数えてから閉じる 2 つの主体 (包みの `c()` と daemon の reaper) と、同じ session に
タブを足す主体 (利用者、`agents-daemon spawn`) の交錯を TLA+ に写したもの。`models/spawnedclose` は各 session の pane を
1 つに縮め、reaper の数えると閉じるを 1 ステップにしているので、タブの数と 2 ステップの間はこちらが持つ。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

| cfg | 性質 | 結果と理由 |
| ---- | ---- | ---- |
| `ReapCountSplit.cfg` | `NoKillAddedTab`: 足したタブが残っている session を閉じない | 破れる (`violated`)。今の実装。`c()` が自分の block だけと数えた後、`session kill` の前に利用者が足したタブごと閉じる |
| `ReapCountReaper.cfg` | `NoReaperKillAddedTab`: 同じ性質を reaper に絞ったもの | 破れる。reaper が block を 0 と数えた後、`SessionKill` の前に足したタブごと閉じる |
| `ReapCountSpawnOnly.cfg` | `NoKillAddedTab` | 破れる。タブを足すのが spawn の `NewWindow` だけでも同じ |
| `ReapCountSpawnLock.cfg` | `NoKillAddedTab` | 成り立つ。`c()`、reaper、spawn が同じロックを数える前から閉じた後まで取る案。`ReapCountSpawnOnly.cfg` と `Lock` だけが違う |
| `ReapCountLockUser.cfg` | `NoKillAddedTab` | 破れる。ロックの案の限界。利用者が rex の画面から足すタブはロックの外 |
| `ReapCountAtomic.cfg` | `NoKillAddedTab` | 成り立つ。rex が「block の数が今も同じなら閉じる」を 1 回の操作で受ける形。`ReapCountSplit.cfg` と `KillMode` だけが違う。rex の `session kill` は条件を取らないので、rex の変更が要る |

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `WExit`、`WCount`、`WKill` | 包みの sh (`rex/wrap` の `sessionScript`) の claude の終了、`c()` の `block ls -s "$REX_BLOCK"`、`session kill` |
| `RCount`、`RKill` | `reaper.reapOne` の `SessionBlocks` と `SessionKill`。実装は閉じる直前にもう 1 回 `SessionBlocks` で数え直す。窓は狭まるが、数え直しから `SessionKill` までの間は残るので、モデルは 1 回の数えるで写す |
| `SpawnAdd` | `spawn` の `Host.NewWindow` (session を指したとき、呼び手の session に足すとき) |
| `UserAdd`、`CloseTab` | 利用者が rex の画面でタブを開く・閉じる |
| `Lock` | 今の実装には無い。印の置き場 (`spawnedsession`) の lock を想定した案 |

## 前提

- 起こした session 1 つ。足すタブは延べ `MaxTabs = 2` まで。包みは 1 回だけ終わり、reaper は何度でも回る。
- `c()` の `block ls` は session が無ければ失敗し、閉じない側へ倒す。
- `block ls`、`SessionBlocks`、`session kill`、`NewWindow` はそれぞれ rex への 1 回の問い合わせで、1 ステップにしている。
- rex の `session kill` は block の数の条件を取らない (rex の docs の CLI reference)。`ReapCountAtomic.cfg` の操作は rex に無い。
  <!-- rex-premise: preview.37 cli session kill は条件を取らず、指した session をそのまま閉じる (docs で確認。2026-11-29) -->
- block が 0 の session に利用者が rex の画面からタブを足せるかは確かめていない。足せなければ reaper の窓
  (`ReapCountReaper.cfg`) は spawn の経路だけになり、`c()` の窓 (`ReapCountSplit.cfg`) は残る。
- rex の server の停止、印の読み書き、close (`spawned-session close`) は写さない。それらは `models/spawnedclose` が持つ。
- TLC の結果は上の定数での有界の検査で、証明ではない。
