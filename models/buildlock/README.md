# build の lock と stamp のモデル (TLA+)

daemon のバイナリを建てる `hooks/build-daemon.sh` の mkdir の lock (`hooks/lib/build-lock.sh` の `claim_lock`、
`release_lock`) と、バイナリと stamp の置き換えを、並行に走る 3 つの build で TLA+ に写したもの。build は SessionStart の
`hooks/ensure-daemon.sh` が stamp を plugin の version と比べて古いときに起こす。update の直後に古い plugin のまま動く
セッションの hook は古い version の build を起こすので、古い version 1 の build 1 つと新しい version 2 の build 2 つを置く。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

| cfg | 実装 | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `BuildLockStale.cfg` | 案を入れる前の実装。はじめに残骸の lock がある。mkdir と pid の書き込みは 1 ステップ | `OneBuilder`: lock を取ったと思って build を進めているのは高々 1 つ | 破れる (`violated`)。2 つの build が同じ残骸を片付けに入り、先に lock を取り直した A の lock を、後の B の `release_lock` (rm と rmdir) が消して B も取る |
| `BuildLockPidWindow.cfg` | 案を入れる前の実装。残骸は無い。mkdir と pid の書き込みを別のステップにする | `OneBuilder` | 破れる。mkdir と pid の書き込みの間に覗いた build が pid の無い lock を残骸と読んで消し、自分も取る |
| `BuildLockDowngrade.cfg` | 案を入れる前の実装。残骸は無い | `StampMonotone`: stamp の version は下がらない | 破れる。古い plugin の hook が stamp を古いと読んだ後、新しい build が建て終え、その後に古い build が lock を取って stamp を version 1 に戻す。lock が正しくても起きる |
| `BuildLockFixed.cfg` | 今の実装。直し方の案を全部入れた形 (残骸あり、pid の窓あり) | `OneBuilder`、`StampMonotone`、`StampNotAhead` (stamp はバイナリより新しい version を名乗らない) | 成り立つ |
| `BuildLockFixedNoRecheck.cfg` | 案から Recheck を外す | `StampMonotone` | 破れる。lock が 1 本でも、hook の比べた後に建てた新しい stamp を古い build が戻す |
| `BuildLockFixedUnsafeStale.cfg` | 案から SafeStale を外す | `StampMonotone` | 破れる。lock が 2 本になると、両方が stamp を読み直した後に建て、古い方が後から stamp を置く。Recheck だけでは足りない |

直し方の案は次のとおり。どちらも実装済み (`hooks/lib/build-lock.sh`、`hooks/build-daemon.sh`、`hooks/build-gui.sh`)。

| 定数 | 案 |
| ---- | ---- |
| `Recheck` | lock を取った後に stamp を読み直し、自分の version より新しければ建てずに離す。同じ version と読めない stamp、バイナリの無い cache は建て直す (`task install` も build-daemon.sh を通る)。古い checkout からの `task install` や `! build-daemon.sh` も建てない |
| `SafeStale` | 残骸の片付けを別の mkdir の lock (`$BUILD_LOCK.reap`) の中で 1 つの build だけが行い、その中で持ち主が最初に覗いたときと同じで残骸のままかを読み直してから、`$BUILD_LOCK.stale` へ rename で退かして消す。pid の無い lock は、mkdir から 2 分を過ぎたときだけ残骸とする (モデルは mkdir した build が死んでいるかを直接読む) |

実装は、モデルに無い reap の lock 自身の残骸 (片付けの途中で死んだ build) を、mkdir から 2 分を過ぎたら消す。消した build は
取らずに抜ける。片付けの最中の build が 2 分を超えて止まったときだけ片付けが 2 本になりえて、このモデルはその交錯を検査しない。

`BuildLockDowngrade.cfg` の交錯は bats のテストで順序を作れず、このモデルだけが検査する。`BuildLockStale.cfg` の交錯は
`tests/build-daemon.bats` が `lock_is_stale` を差し替えて順序を作る。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `Check` | `ensure-daemon.sh` の `stamp_current` (stamp が plugin の version 以上なら build を起こさない) |
| `Mkdir` (mk1)、`WritePid` (wpid1) | `claim_lock` の最初の `take_lock` (`mkdir` と pid の書き込み)。lock を待つ `wait_lock` (`scripts/plugin-build.sh` からの build) も、同じ `take_lock` を取れるまで繰り返す |
| `ReadPid` | `claim_lock` の `lock_holder` と `lock_is_stale` (`kill -0`。pid が無ければ mkdir からの経過時間)。`wait_lock` も、`take_lock` が取れなかったたびに `lock_is_stale` を読み、残骸なら `claim_lock` を呼ぶ |
| `ReapMk`、`ReapChk` | `reap_and_take` の `mkdir "$BUILD_LOCK.reap"` と、持ち主が最初に読んだものと同じかの読み直し |
| `RmPid`、`RmDir` | `reap_and_take` の `mv "$BUILD_LOCK" "$BUILD_LOCK.stale"` と `rm -rf` |
| `Mkdir` (mk2)、`WritePid` (wpid2) | `reap_and_take` の中の `take_lock` |
| `ReCheck` | `build-daemon.sh` と `build-gui.sh` の、lock の後の `version_older "$version" "$(<stamp)"` |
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
