# worktree の回収のモデル (TLA+)

SessionStart の worktree の回収 (`worktree.Run` の `handle` と `reclaim`) と、同じ名前の worktree に入る新しいセッションの
交錯を TLA+ に写したもの。回収は lock の判定、`git worktree unlock`、`git worktree remove` を別々の git の呼び出しで打ち、
unlock はそのときの lock を理由に関わらず外す。
回し方と期待の突き合わせは `models/handoff/README.md` と同じ `task model-check`。

新しいセッションが worktree をどう押さえるか (使い始めと lock の順、死んだ PID の lock が付いた worktree に入るときに
lock を取り替えるか) は Claude Code の挙動で、確かめていない。cfg はその挙動の組で分ける。回収の手順はどの cfg も
今の実装のまま。
<!-- cc-premise: 2.1.332 worktrees --worktree で既存の worktree に入るときの lock の付け方 (使い始めとの順、死んだ PID の lock の取り替え) は確かめていない -->

| cfg | Claude Code の挙動 (前提) | 性質 | 結果 |
| ---- | ---- | ---- | ---- |
| `WorktreePruneTakeOver.cfg` | lock を付けてから使い始め、死んだ PID の lock は自分の lock に取り替える | `InUseKept`: 動いているセッションが使っている worktree を消さない (Force でないとき) | 破れる (`violated`)。回収が死んだ lock を読んだ後にセッションが lock を取り替えて使い始めると、回収の unlock がその新しい lock を外し、remove が通る |
| `WorktreePruneUseFirst.cfg` | lock より先に使い始めうる。死んだ lock は取り替えない | `InUseKept` | 破れる。回収の unlock の後、セッションの lock が付く前に remove が通る |
| `WorktreePruneLockFirst.cfg` | lock を付けられたときだけ使い始め、死んだ lock は取り替えない | `InUseKept` | 成り立つ。回収の unlock の後に付いた lock は remove が拒む |

回収の側だけで窓を閉じる手は見つかっていない。git には「この理由の lock なら外す」の 1 回の操作が無く、unlock の直前に
lock の理由を読み直しても、読み直しと unlock の間に同じ窓が残る。`remove` が lock と未コミットの変更を拒むことも git の
挙動の前提で、このモデルでは確かめられない。

## 実装との対応

| モデルの動作 | 実装 |
| ---- | ---- |
| `List` | `listWorktrees` (`git worktree list --porcelain`) と `handle` の lock の判定 (`parseLockReason`、`opts.Alive`) |
| `Inspect` | `handle` の `lastTouched` と `isDirty` |
| `Unlock` | `reclaim` の `git worktree unlock` |
| `Remove` | `reclaim` の `git worktree remove` (Force でない) |
| `SessLock`、`SessUse`、`SessEdit` | Claude Code の `--worktree` が worktree を lock する、cwd を置く、作業で変更を書く |

## 前提

- worktree 1 つ、新しいセッション 1 つ、回収 1 回。worktree ははじめ、終わったセッションの lock (PID が死んでいる) を持つ。
- 最終更新はしきい値を過ぎているとする。新しいセッションが触って最終更新が進むのは、回収が最終更新を読んだ後とする
  (読む前に進めば回収は何もしない)。
- 実体の無い worktree (`git worktree prune` の経路) と Force は写さない。
- `git` の各呼び出しは 1 ステップ。
- TLC の結果は上の大きさでの有界の検査で、証明ではない。
