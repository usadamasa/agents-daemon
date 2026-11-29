# dream の harvest の記録のモデル (TLA+)

dream の harvest (`harvest.Run`) が同じ日付の記録のファイル (`harvest/YYYY-MM-DD.jsonl`) を読んで書き直す手順と、
`--incremental` の LastRunTS を、並行に走る 2 つの harvest で TLA+ に写したもの。Stop hook (`hooks/dream-harvest.sh`) は
`dream harvest --incremental --detach` を起こすので、複数のセッションの Stop が重なると harvest も重なる。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

| cfg | 実装 | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `HarvestRace.cfg` | lock 無し、`--incremental` | `NoLostRecord`: 1 度書いた record は日付のファイルから消えない | 破れる (`violated`)。A と B が同じ写しを読み、後に書いた B が A の record を落とす |
| `HarvestRaceStays.cfg` | lock 無し、`--incremental` | `FinalComplete`: 並行の harvest の後に単独の harvest を走らせると、transcript のある session の record が全部ファイルにある | 破れる (`violated`)。落とした record の transcript は mtime が後勝ちの LastRunTS より前なので、次の `--incremental` も読まない |
| `HarvestRaceFull.cfg` | lock 無し、`--incremental` 無し | `FinalComplete` | 成り立つ。全走査なら次の harvest が拾い直す。落としたままになるのは `--incremental` のため |
| `HarvestLocked.cfg` | 実装済み: 日付のファイルの lock の中で読んでから書く | `NoLostRecord`、`FinalComplete` | 成り立つ |

実装の lock は `record.Write` が harvest ディレクトリに取る flock で、日付のファイルを読んでから書くまでだけを覆う。
1 回の Write の全部の日付を 1 つの lock で覆うので、日付ごとの lock より粗いが、モデルの lock の性質は同じ。
走査と `saveState` は覆わない。`saveState` の後勝ちで LastRunTS が戻ることはあるが、戻ると次の harvest が読む範囲が
広がるだけで record は落ちない (`HarvestLocked.cfg` で確かめる)。

`HarvestRace.cfg` と同じ交錯を、実物の `record.Write` を goroutine で並べて `record/invariants_test.go` が持つ。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `Update` | Claude Code が transcript (`<projects>/<project>/<sid>.jsonl`) を書く。mtime が今の時刻になる |
| `Start` | `harvest.Run` の `loadState` と `runStart := time.Now()` |
| `Scan` | `walkJSONLFiles` と `walkFilter.accept` (mtime と ctime がどちらも LastRunTS より前なら読まない) と `scanSessionFile` |
| `Read` | `record.Write` の `lockDir` (`HarvestLocked.cfg` の lock) と `readExistingRecords` |
| `Write` | `record.Write` の `mergeAndDedup` と `writeJSONL` (`statefile.WriteFileAtomic`)。書いた後に lock を外す |
| `Save` | `harvest.Run` の `saveState` (LastRunTS を runStart にする。読めなかったセッションがあれば進めない) |
| `Final` | 並行の harvest が終わった後に走る次の harvest。同じ手順を 1 ステップにまとめる |

## 前提

- session 2 つ、並行の harvest 2 つ、transcript の書き込みは session ごとに 1 回。harvest は 1 回ずつ走る。
- 時計は transcript の書き込みと harvest の開始のたびに 1 進み、同じ時刻は 2 度現れない。
- record はすべて同じ日付のファイルに入る。日付の振り分け (`recordDateKey`) は写さない。
- record の中身の新旧は見ず、session の record がファイルにあるかだけを見る。同じ session の record の後勝ちで中身が古く
  戻ることは、このモデルでは検査できない。
- 走査 (`walkJSONLFiles`) は 1 ステップで全部の transcript を読む。transcript ごとに読む時刻がずれることは写さない。
- 書き込みは `statefile.WriteFileAtomic` なので 1 回の書き込みを 1 ステップにしている。書きかけのファイルは見えない。
- 保持期間の掃除 (`dream.Prune`) は写さない。
- TLC の結果は上の大きさでの有界の検査で、証明ではない。
