# daemon の起動と停止のモデル (TLA+)

daemon の起動 (`daemon.RunForeground`)、`daemon --ensure` (`daemon.EnsureDaemon`)、実行ファイルの差し替えでの入れ替わり
(`daemon` パッケージの `replaceSelf`)、`agents-daemon stop` (`daemonstate.Stop`)、SIGKILL やクラッシュ、PID の使い回しを
交錯させて TLA+ に写したもの。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

起動の排他は daemon.lock の flock で、tick を回す daemon が 1 つであることは今の実装で成り立つ。PID ファイルと `stop` は
lock の外で読み書きするので、lock の排他に乗らない。直し方の案 (未実装) は定数で 1 つずつ入れ、案を全部入れた形
(`DaemonLifeFixed.cfg`) が成り立つことと、案を 1 つ外すとその案が守る条件が破れることを並べる。

| cfg | 実装 | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `DaemonLifeNow.cfg` | 今の実装 | `OneDaemon`: tick を回す daemon は高々 1 つ | 成り立つ。lock を取れた process だけが PID ファイルを書いて tick を回し、入れ替わりと `--ensure` は lock を離してから子を起こす |
| `DaemonLifeStaleRemove.cfg` | 今の実装 | `PidFileNamesDaemon`: tick を回す daemon が居れば、PID ファイルはその pid を指す | 破れる (`violated`)。`stop` が PID ファイルを読んでから消すまでの間に daemon が PID ファイルを書くと、`stop` が「生きていない」と読んだ古い中身のつもりで新しい PID ファイルを消す。読んだのが起動中の空の PID ファイルでも、死んだ daemon の pid でも同じ |
| `DaemonLifePidReuse.cfg` | 今の実装 | `SignalOnlyWriter`: `stop` が SIGTERM を送る相手は、読んだ PID ファイルを書いた daemon だけ | 破れる。daemon が PID ファイルを残して死に、その pid を別の process が使うと、signal 0 だけの生存の判定が通り、その process へ SIGTERM を送る |
| `DaemonLifeStopGap.cfg` | 今の実装 | `StopMeansStopped`: `stop` が成功 (`ok` か「起動していない」) で返ったら、`stop` を打った時点で生きていた daemon とその入れ替わりの後継は残っていない | 破れる。`--ensure` か入れ替わりが lock を離して子を起こすまでの間は PID ファイルが無いので、`stop` が「起動していない」で返り、その後に子が lock を取って動く |
| `DaemonLifeFixed.cfg` | 直し方の案を全部入れた形 | 上の 4 つ | 成り立つ (ReuseInGap が FALSE の前提で) |
| `DaemonLifeFixedNoLock.cfg` | 案から StopLock を外す | `PidFileNamesDaemon` | 破れる。lock を取らずに PID ファイルを消すと、上と同じ交錯で起動した daemon の PID ファイルを消す |
| `DaemonLifeFixedNoToken.cfg` | 案から PidToken を外す | `SignalOnlyWriter` | 破れる。pid だけの判定では、使い回された pid の process を daemon と読む |
| `DaemonLifeFixedReuseInGap.cfg` | 案を全部入れ、生存の判定と kill の間の pid の使い回しを許す | `SignalOnlyWriter` | 破れる。判定と kill の間に daemon が死んで pid が使い回されると、印を比べても別の process へ送る |
| `DaemonLifeFixedNoReplaceHandOver.cfg` | 案から ReplaceHandOver を外す | `StopMeansStopped` | 破れる。入れ替わりが lock を離した後、新しい版を起こす前に `stop` が lock を取れて返る |
| `DaemonLifeFixedNoEnsureHandOver.cfg` | 案から EnsureHandOver を外す | `StopMeansStopped` | 破れる。`--ensure` が lock を離した後、起こした子が lock を取る前に `stop` が返る |

直し方の案は次のとおり。どれも実装していない。

| 定数 | 案 |
| ---- | ---- |
| `StopLock` | `stop` は PID ファイルを消す前に lock を試し、取れたときだけ (動いている daemon が居ないときだけ) 消す。取れなければ PID ファイルを読み直す |
| `PidToken` | PID ファイルに pid と一緒に process の印 (起動時刻など) を書き、`stop` の生存の判定で、その pid の process の印も比べる。印の取り方 (macOS の `sysctl` の起動時刻など) は確かめていない |
| `EnsureHandOver`、`ReplaceHandOver` | `--ensure` と入れ替わりは lock を離さず、lock の fd を子へ継がせ、子はそれを持ったまま起動する。`stop` は送った相手が終わった後に lock を試し、取れるまで PID ファイルを読み直して後継にも送る (`StopChase`)。flock は fd を継いだ子が持つ間は親が終わっても外れない前提で、実機では確かめていない |

`ReuseInGap` は案ではなく前提を切り替える定数。`stop` の生存の判定 (signal 0) と SIGTERM の間に pid が使い回される窓は、
pid で signal を送る限り閉じられない (macOS には pidfd が無い)。`DaemonLifeFixed.cfg` はこの窓で使い回しが起きない前提で
成り立つ。

`DaemonLifePidReuse.cfg` と同じ交錯を、実物の `daemonstate.Stop` へ使い回された pid (sleep の子 process) を渡して
`daemonstate/invariants_test.go` が持つ (今の実装では skip にしてある)。`DaemonLifeStaleRemove.cfg` と
`DaemonLifeStopGap.cfg` の交錯は乱択のテストで順序を作れず、このモデルだけが検査する。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `EnsTry`、`EnsRelease`、`EnsSpawn` | `ensureDaemon` の `AcquireLock`、`lock.Close`、`spawnDetached` |
| `Acquire` | `RunForeground` の `AcquireLock` (取れなければ ErrAlreadyRunning で終わる) |
| `Start` | `RunForeground` の `WritePIDFile` と `signal.Notify` |
| `Shutdown` | select で SIGTERM を読むか、アイドルの自己終了。`cleanup` (`RemoveOwnPIDFile`) の後に return する |
| `NoticeUpdate` | select の `time.After` で `stamp.changed()` が真になり、`cleanup` する。差し替えは `selfupdate.Update` が走らせる build-daemon.sh か hook の build |
| `CloseLock`、`SpawnNext` | `replaceSelf` の `lock.Close` と `spawnDetached` |
| `Exit` | return の後の defer (lock.Close など) と process の終わり |
| `Crash` | SIGKILL、panic、起動時の設定や rex の確認の失敗。PID ファイルを消さずに終わる |
| `Reuse` | OS が空いた pid を別の process に配る |
| `StopRead`、`StopCheck`、`StopKill`、`StopWait`、`StopFinal`、`StopTimeout` | `Stop` の `ReadPIDFile`、`PIDAlive` と `removePIDFile`、`syscall.Kill`、終了を待つ loop、戻り値、`StopTimeout` |
| `StopTryLock` | 直し方の案の lock の試し (今の実装には無い) |

## 前提

- daemon の process は 4 つまで、pid は 3 つ、`--ensure` は 2 回、差し替えへの気づきは 1 回、クラッシュは 1 回、
  daemon でない process による pid の使い回しは 1 回。`stop` は 1 回だけ打つ。
- `WritePIDFile` と `signal.Notify` は 1 ステップにまとめる。間で SIGTERM を受けて死ぬ形は、PID ファイルを残す `Crash` と
  同じ状態になる。
- SIGTERM は `Notify` の前 (lock を取る前と、lock を取って PID ファイルを書く前) に受けると既定の動作で死ぬ。`Notify` の後は
  保留の印になり、select のループでだけ読まれる。後始末の後 (入れ替わりの途中、return の後) に受けた SIGTERM は読まれない。
- `stop` の成功の条件 `StopMeansStopped` は、`stop` を打った後に `--ensure` が起こした daemon を数えない (`stop` の後に
  開いたセッションが daemon を起こすのは正しい)。後始末を終えて return した process も数えない。
- 起動時の設定や rex の確認の失敗は `Crash` に含める (lock を持ち、PID ファイルを書く前に終わる)。
- `RemoveOwnPIDFile` の読んで比べて消すは lock の中なので 1 ステップにしている。
- TLC の結果は上の大きさでの有界の検査で、証明ではない。
