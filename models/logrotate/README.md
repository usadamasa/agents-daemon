# ログの日付の境目の退避のモデル (TLA+)

ログ (`daemon.log`、`events.log`) を日付の境目で `<現行>.YYYY-MM-DD` へ退避する手順 (`applog.Logger` の `ensureOpen`、
`adoptExistingDay`、`rotate`) を、並行に書く短命の CLI 2 つで TLA+ に写したもの。`eventlog` の write は 1 行ごとに Logger を
作って閉じるので、CLI が重なると日付の境目の後の最初の行で両方が退避に入る。ファイルの名前と、名前が指す実体
(inode) を分けて持つ。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

| cfg | 実装 | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `LogRotateNow.cfg` | 以前の実装 (Stat で退避先が無いと見てから Rename) | `NoLostLine`: Logf を終えた行は、名前の付いたどれかのファイルに残る | 破れる (`violated`)。2 つの書き手がどちらも退避先が無いと Stat で見た後、先の Rename が現行のファイルを退避すると、後の Rename は現行のファイルが無くて失敗し、その行を捨てる。先の書き手が新しい現行のファイルを作った後なら、後の Rename がそれで退避先を上書きし、前日の行が消える |
| `LogRotateNowOverwrite.cfg` | 以前の実装 | `RotatedKept`: 退避したファイルを別のファイルで上書きしない | 破れる。上の後者の順 |
| `LogRotateExcl.cfg` | 今の実装: 退避を上書きしない排他の退避にし、失敗したら開いているファイルへ書き続ける。閉じるのは退避の成功の後 | `NoLostLine`、`RotatedKept` | 成り立つ |

今の実装は、排他の退避を 1 回の rename ではなく、退避先が在れば失敗する hard link (`os.Link`) と現行の名前の削除で行う
(依存を足さずに macOS と Linux で書けるため)。link に勝つのは 1 つの書き手だけで、現行の名前を消すのもその書き手だけ。
新しい現行のファイルはその削除の後にしか作られないので、削除が別の実体を消すことは無く、モデルの `RotExcl` の 1 ステップと
同じ結果になる。

退避に負けた書き手は開いたファイル (退避された前日のファイルか、新しい現行のファイル) へ書くので、
前日のファイルに今日の行が混ざることがある。`rotate` のコメントと `eventlog` のコメントは、行が混ざる方を許している。

同じ交錯を、実物の Logger を goroutine で並べて `applog/invariants_test.go` が持つ。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `Begin` | `eventlog` の write が `applog.NewLogger` を作って `Logf` を呼ぶ。`ensureOpen` の `l.now()` |
| `AdoptStat`、`AdoptOpen` | `adoptExistingDay` の `os.Stat` と `open` (`O_CREATE\|O_APPEND`)。Logger.day は Stat の mtime の日付 |
| `RotStat`、`RotRename` | 以前の rotate の退避先の `os.Stat`、`l.file.Close`、`os.Rename` (今の実装には無い) |
| `RotExcl` | `rotate` の `os.Link` (退避先が在れば失敗) と現行の名前の `os.Remove`、`l.file.Close`。link に失敗したら開いたファイルを残す |
| `Open` | `ensureOpen` の `open` |
| `Write` | `Logf` の `Fprintf` (`O_APPEND` の 1 回の write) と、`eventlog` の write の `Close` |
| `Midnight` | 壁時計の日付が変わる |

## 前提

- 書き手 2 つ、書き手ごとに 2 行。日付は 0 から 1 へ 1 度だけ変わり、退避先は日付 0 の名前 1 つだけ。
- 書き手は短命の CLI だけを写す。daemon の長命の Logger (ファイルを開いたまま日付の境目を迎える) は、`AdoptOpen` の後の
  段から始まる書き手と同じ形になる。
- 書き込みがファイルに付ける mtime の日付は、書き手の時計の日付と一致する。一致しないと、`AdoptStat` が今日でも前日でもない
  日付を取り、退避先が 2 つになって、link に勝つ書き手が 2 つ出る。
- `O_APPEND` の 1 回の write は 1 ステップで、行は混ざらない。`os.Stat`、`Close`、`os.Rename`、`open` もそれぞれ 1 ステップ。
- 保持期間の掃除 (`PruneRotated`) は写さない。
- TLC の結果は上の大きさでの有界の検査で、証明ではない。
