# build の lock と stamp のモデル (TLA+)

daemon のバイナリを建てる `hooks/build-daemon.sh` の mkdir の lock (`hooks/lib/build-lock.sh` の `claim_lock`、
`release_lock`) と、バイナリと stamp の置き換えを、並行に走る 3 つの build で TLA+ に写したもの。build は SessionStart の
`hooks/ensure-daemon.sh` が stamp を plugin の version と比べて古いときに起こす。update の直後に古い plugin のまま動く
セッションの hook は古い version の build を起こすので、古い version 1 の build 1 つと新しい version 2 の build 2 つを置く。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

| cfg | 実装 | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `BuildLockStale.cfg` | 今の実装。はじめに残骸の lock がある。mkdir と pid の書き込みは 1 ステップ | `OneBuilder`: lock を取ったと思って build を進めているのは高々 1 つ | 破れる (`violated`)。2 つの build が同じ残骸を片付けに入り、先に lock を取り直した A の lock を、後の B の `release_lock` (rm と rmdir) が消して B も取る |
| `BuildLockPidWindow.cfg` | 今の実装。残骸は無い。mkdir と pid の書き込みを別のステップにする | `OneBuilder` | 破れる。mkdir と pid の書き込みの間に覗いた build が pid の無い lock を残骸と読んで消し、自分も取る。build-lock.sh のコメントが受け入れている二重 build |
| `BuildLockDowngrade.cfg` | 今の実装。残骸は無い | `StampMonotone`: stamp の version は下がらない | 破れる。古い plugin の hook が stamp を古いと読んだ後、新しい build が建て終え、その後に古い build が lock を取って stamp を version 1 に戻す。lock が正しくても起きる |
| `BuildLockFixed.cfg` | 直し方の案を全部入れた形 (残骸あり、pid の窓あり) | `OneBuilder`、`StampMonotone`、`StampNotAhead` (stamp はバイナリより新しい version を名乗らない) | 成り立つ |
| `BuildLockFixedNoRecheck.cfg` | 案から Recheck を外す | `StampMonotone` | 破れる。lock が 1 本でも、hook の比べた後に建てた新しい stamp を古い build が戻す |
| `BuildLockFixedUnsafeStale.cfg` | 案から SafeStale を外す | `StampMonotone` | 破れる。lock が 2 本になると、両方が stamp を読み直した後に建て、古い方が後から stamp を置く。Recheck だけでは足りない |

直し方の案は次のとおり。どちらも実装していない。

| 定数 | 案 |
| ---- | ---- |
| `Recheck` | lock を取った後に stamp を読み直し、自分の version より新しければ建てずに離す。同じ version は建て直す (`task install` も build-daemon.sh を通る)。古い checkout からの `task install` や `! build-daemon.sh` も建てなくなるので、挙動の変更になる |
| `SafeStale` | 残骸の片付けを別の mkdir の lock (reap) の中で 1 つの build だけが行い、その中で残骸かを読み直してから消す。pid の無い lock は、mkdir した build が死んでいるときだけ残骸とする。実装では mkdir からの経過時間で判定する想定で、モデルは死んでいるかを直接読む |

`BuildLockStale.cfg`、`BuildLockDowngrade.cfg` の交錯は bats のテストで順序を作れず、このモデルだけが検査する。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `Check` | `ensure-daemon.sh` の `stamp_current` (stamp が plugin の version 以上なら build を起こさない) |
| `Mkdir` (mk1)、`WritePid` (wpid1) | `claim_lock` の最初の `take_lock` (`mkdir` と pid の書き込み) |
| `ReadPid` | `lock_is_stale` (`lock_holder` と `kill -0`) |
| `RmPid`、`RmDir` | 残骸の片付けの `release_lock` (`rm -f pid` と `rmdir`。持ち主を確かめない) |
| `ReapMk`、`ReapChk` | 直し方の案の reap の lock (今の実装には無い) |
| `Mkdir` (mk2)、`WritePid` (wpid2) | 片付けの後の `take_lock` |
| `ReCheck` | 直し方の案の stamp の読み直し (今の実装には無い) |
| `MvBin`、`MvStamp` | `build-daemon.sh` の `mv "$tmp_bin" "$DAEMON_BIN"` と `mv "$tmp_stamp" "$DAEMON_STAMP"` |
| `Rel1`、`Rel2` | `cleanup` の `release_lock` |

## 前提

- build は 3 つ (version 1 が 1 つ、version 2 が 2 つ)。どれも `ensure-daemon.sh` の比べを通ってから起きる。`task install` と
  `agents-daemon update` からの build (比べを通らない) は、比べが通った build と同じ形になる。
- `go build` と `daemon --ensure`、依存図のアプリの build (`build-gui.sh`、別の lock と stamp) は写さない。
- build はクラッシュしない。はじめの残骸 (InitStale) だけが死んだ build の lock。
- `kill -0` の判定に pid の使い回しは入れない。
- `mkdir`、`rm -f`、`rmdir`、`mv` はそれぞれ 1 ステップで原子的。
- TLC の結果は上の大きさでの有界の検査で、証明ではない。
