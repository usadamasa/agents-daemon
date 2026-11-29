# 依存図のカードの状態のモデル (TLA+)

セッションの記録 (`tasks/`、`work/`、`edges/`) の更新と保持期間の掃除から、カードの状態を実装と同じ式で導いたもの (#483)。
回し方と期待の書き方は [handoff の README](../handoff/README.md) と同じ (`task model-check`)。

| cfg | 性質 | 成り立つ理由 |
| ---- | ---- | ---- |
| `Card.cfg` | `LivePlace`: 生きているセッションに活動の置き場がある | 進行中の作業が無ければ、作業の記録か pane からカードを作る |
| | `NoFalseExited`: 生きているセッションを終了と見せない | 状態は pane の有無で決まる |
| | `NoResurrectedExited`: 全部終えて終了したセッションを終了のカードで戻さない | 作業の記録が消えるまで完了タスクを残す |
| | `SatisfiedStays`: 上のセッションを待つ辺は済んだまま変わらない | 同上 |
| | `LiveTaskKept`: 生きているセッションの未完了のタスクを保持期間で消さない | daemon が tick ごとに mtime を進める |
| | `LiveEdgeKept`: 生きているセッションの辺を保持期間で消さない | 同上 |
| | `OpenRefEdgeKept`: open の PR を before に持つ辺を保持期間で消さない | `refpoll` が引き直すたびに mtime を進める |
| | `EndpointTaskKept`: 辺が残っている間、端点の完了タスクを 7 日より前に消さない | 辺の掃除の後に残った辺の端点は、完了タスクを 7 日で消す |
| | `EventuallyLeaves` (liveness): 終了したセッションのカードはいずれ抜ける | 作業の記録が保持期間で消えると、残した完了タスクも消える |
| `CardNoKeep.cfg` | `NoResurrectedExited` が破れる (`violated` を期待) | 完了タスクを 24 時間で消すと、タスクの無いセッションと区別できない |
| `CardNoKeepEdge.cfg` | `SatisfiedStays` が破れる (`violated` を期待) | 同上。辺の上流が完了から終了へ変わる |
| `CardNoTouchTask.cfg` | `LiveTaskKept` が破れる (`violated` を期待) | mtime を進めないと、更新の無い 7 日で消える |
| `CardNoTouchEdge.cfg` | `LiveEdgeKept` が破れる (`violated` を期待) | 同上 |
| `CardNoTouchRef.cfg` | `OpenRefEdgeKept` が破れる (`violated` を期待) | 同上 |
| `CardNoKeepEndpoint.cfg` | `EndpointTaskKept` が破れる (`violated` を期待) | 端点の完了タスクも 24 時間で消すと、辺が残っているのに図から抜ける |
| `CardRestart.cfg` | `Card.cfg` の不変条件と `LiveWorkKept`: 生きているセッションの作業の記録を保持期間で消さない | daemon の停止と起動を足した `CardRestart.tla`。起動後の掃除を最初の tick の後に限る。実装済み (housekeep は直前の tick が pane を一覧できたときだけ消す) |
| `CardRestartPruneFirst.cfg` | `LiveWorkKept` が破れる (`violated` を期待) | 以前の実装の形。7 日以上止めた後の起動で、掃除が最初の tick (生きているセッションの mtime を進める) より先に走る。`CardRestart.cfg` と `TickFirst` だけが違う |

同じ性質を実装に対してテストが持つ。

| 性質 | テスト |
| ---- | ---- |
| `LivePlace` | `deps/work_test.go` の `TestBuild_liveSessionWithoutInProgressWork` |
| `NoResurrectedExited` / `SatisfiedStays` | `daemon/housekeeping_test.go` の `TestHousekeep_keepsCompletedTasksOfExitedSession`、`tasklog/prune_test.go` の `TestPrune_keepCompleted` |
| `LiveTaskKept` / `LiveEdgeKept` | `daemon/housekeeping_test.go` の `TestHousekeep_keepsTasksAndEdgesOfLiveSession`、`tasklog/prune_test.go` の `TestTouch`、`edge/prune_test.go` の `TestTouchSessions` |
| `OpenRefEdgeKept` | `refpoll/refpoll_test.go` の `TestRefresh_openの参照の辺の保持期間を数え直す`、`edge/prune_test.go` の `TestTouchBefore` |
| `EndpointTaskKept` | `daemon/housekeeping_test.go` の `TestHousekeep_keepsCompletedTaskOfEdgeEndpoint`、`tasklog/prune_test.go` の `TestPrune_edgeEndpoint` |
| `LiveWorkKept` (`CardRestart`) | `daemon/housekeeping_invariants_test.go` の `TestStartup_長く止まった後の起動で生きているセッションの記録を消さない` |

## 前提

- 経過は保持期間の区切りだけを写す (1 日未満、7 日未満、7 日以上)。
- `Card.tla` は daemon が動いている前提。止まっている間はカードが全部 exited になる (`deps.Write` のコメント)。
- 辺は終了の前に書かれたものだけを写す。終了の後に足した辺は、作業の記録より長く残りうる。
- タスクの端点の辺は、このセッションのタスク 1 を after に持つ 1 本だけを写す。もう一方の端点 (上流) の生死は写さない。
  上流が生きている間は辺の mtime が進むので、辺は端点の完了タスク (7 日で消える) より長く残りうる。
- blockedBy は置かない。記録のあるタスクは全部が末端になる。
- resume の直後の Touch は次の tick (既定 5 秒) で、1 時間ごとの掃除より先に動くものとして写す。
- daemon の停止と起動は `CardRestart.tla` が `Card.tla` に足す。止まっている間と、起動から最初の tick までは Touch が
  走らず、生きているセッションの記録も経過が進む (`RAdvance`)。最初の tick (`FirstTick`) は `runtime.tick` の
  `observeSessions` の `touchLive`、掃除の順は daemon の `RunForeground` のループ (`housekeepDue` と `housekeep` の後に
  `tick`)。`housekeep` は直前の tick が pane を一覧できていなければ何もしないので、起動後の最初の掃除は最初の tick の後になる。
  最初の tick が pane を読めずに Touch しない場合は写さない (実装は、その後の掃除も一覧できる tick まで見送る)。`CardRestart` は invariant だけを見る (daemon が止まった
  ままでもよいので、`EventuallyLeaves` は見ない)。
- housekeeping は作業の記録、辺、タスクの順に 1 回で消す。逆にすると、作業の記録が消えて完了タスクだけが残る窓ができ、
  その間に resume したセッションの活動の置き場が無くなる (`LivePlace` の反例で見つけた)。
