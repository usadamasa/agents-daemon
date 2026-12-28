# 実装で担保している性質

モデルの性質ごとに、それを実装で担保するテストの対応。`task conformance` が点検する。担保がまだ無い性質は
[conformance_todo.md](conformance_todo.md) に置く。欄の意味と足し方は [README.md](README.md) が持つ。

| モデル | 性質 | 実装の cfg | 方法 | 根拠 |
| ---- | ---- | ---- | ---- | ---- |
| `buildlock` | `OneBuilder` | `BuildLockFixed.cfg` | test | `build-daemon.bats` の `残骸の lock を 2 つの build が同時に見ても、lock を取れるのは 1 つだけ` と `作ったばかりの pid ファイルの無い lock は残骸とせず、build せずに残す` |
| `card` | `EndpointTaskKept` | `CardRestart.cfg` | test | `daemon/housekeeping_test.go` の `TestHousekeep_keepsCompletedTaskOfEdgeEndpoint`、`tasklog/prune_test.go` の `TestPrune_edgeEndpoint` |
| `card` | `LiveEdgeKept` | `CardRestart.cfg` | test | `daemon/housekeeping_test.go` の `TestHousekeep_keepsTasksAndEdgesOfLiveSession`、`edge/prune_test.go` の `TestTouchSessions` |
| `card` | `LivePlace` | `CardRestart.cfg` | test | `deps/work_test.go` の `TestBuild_liveSessionWithoutInProgressWork` |
| `card` | `LiveTaskKept` | `CardRestart.cfg` | test | `daemon/housekeeping_test.go` の `TestHousekeep_keepsTasksAndEdgesOfLiveSession`、`tasklog/prune_test.go` の `TestTouch` |
| `card` | `LiveWorkKept` | `CardRestart.cfg` | test | `daemon/housekeeping_invariants_test.go` の `TestStartup_長く止まった後の起動で生きているセッションの記録を消さない` |
| `card` | `NoFalseExited` | `CardRestart.cfg` | test | `deps/graph_test.go` の `TestGraph_nodeStates` |
| `card` | `NoResurrectedExited` | `CardRestart.cfg` | test | `daemon/housekeeping_test.go` の `TestHousekeep_keepsCompletedTasksOfExitedSession`、`tasklog/prune_test.go` の `TestPrune_keepCompleted` |
| `card` | `OpenRefEdgeKept` | `CardRestart.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_openの参照の辺の保持期間を数え直す`、`edge/prune_test.go` の `TestTouchBefore` |
| `card` | `SatisfiedStays` | `CardRestart.cfg` | test | `daemon/housekeeping_test.go` の `TestHousekeep_keepsCompletedTasksOfExitedSession`、`tasklog/prune_test.go` の `TestPrune_keepCompleted` |
| `daemonlife` | `OneDaemon` | `DaemonLifeFixed.cfg` | test | `daemonstate/invariants_test.go` の `TestAcquireLock_並行の取得で持ち主は高々1つで離せば取り直せる`、`daemonstate/handover_test.go` の `TestHandOver_子が継いだlockは親が離しても子が終わるまで外れない` |
| `daemonlife` | `SignalOnlyWriter` | `DaemonLifeFixed.cfg` | test | `daemonstate/invariants_test.go` の `TestStop_daemonでないprocessへsignalを送らない`、`daemonstate/handover_test.go` の `TestStop_PIDファイルより後に起きたprocessへ送らない` (macOS だけ) |
| `handoff` | `AdoptLeavesOne` | `HandoffTyped.cfg` | test | `parking/adopt_invariants_test.go` の `TestAdopt_不変条件を乱択の交錯で破らない` |
| `handoff` | `AtMostOnce` | `FileNotice.cfg` | test | `notice.test.tsx` の `並列の tool が同じファイルを触っても、メモを伝えるのは 1 回だけ (models/handoff の AtMostOnce)` |
| `handoff` | `AtMostOneDelivery` | `HandoffTyped.cfg` | test | `parking/invariants_test.go` の `TestHandoff_不変条件を乱択の交錯で破らない`、`parkhand/invariants_test.go` の `TestRunner_Run_文面を打った後に止まったtellではメモをopenに戻さない` |
| `handoff` | `AtMostOneSession` | `HandoffTyped.cfg` | test | `parking/invariants_test.go` の `TestHandoff_不変条件を乱択の交錯で破らない`、`parkhand/parkhand_test.go` の `TestRunner_Run_toRepo_unknown` (起きたか分からなければ戻さない) |
| `handoff` | `BindOnce` | `EdgeBind.cfg` | test | `edge/bind_invariants_test.go` の `TestBind_交錯しても結び直さず辺は組ごとに1本` |
| `handoff` | `BlockedConverges` | `TaskUpdate.cfg` | test | `tasklog/invariants_test.go` の `TestIngest_hookが届き終えた記録は本体のタスクと一致する` と `TestIngest_同じタスクへの並列のaddBlockedByはどちらも残る` |
| `handoff` | `DeletedStays` | `TaskUpdate.cfg` | test | `tasklog/invariants_test.go` の `TestIngest_hookが届き終えた記録は本体のタスクと一致する` と `TestIngest_古いTaskListの一覧が消したタスクを作り直さない` |
| `handoff` | `DeliveredWhereRecorded` | `HandoffTyped.cfg` | test | `parking/invariants_test.go` の `TestHandoff_不変条件を乱択の交錯で破らない` |
| `handoff` | `HandedHasDestination` | `HandoffTyped.cfg` | test | `parking/invariants_test.go` の `TestHandoff_不変条件を乱択の交錯で破らない` |
| `handoff` | `HandedWhenDelivered` | `HandoffTyped.cfg` | test | `parking/invariants_test.go` の `TestHandoff_不変条件を乱択の交錯で破らない` |
| `handoff` | `Informed` | `FileNotice.cfg` | test | `notice.test.tsx` の `作業の記録の compact の回数が増えた後に触ったファイルのメモは伝え直す (#812、models/handoff の Informed)`、`worklog/worklog_test.go` の `TestIngest_compactのSessionStartはcompactionsを進める` |
| `handoff` | `LiveTaskKept` | `HandoffTyped.cfg` | test | `parking/adopt_invariants_test.go` の `TestAdopt_不変条件を乱択の交錯で破らない` |
| `handoff` | `MemoNotMissed` | `NoticeOverlap.cfg` | test | `peer-notice.test.tsx` の `メモを添えた結果にはセッションの知らせを重ねず、次の結果で伝える (models/handoff の NoticeOverlap)` |
| `handoff` | `NoLostWrite` | `TaskDirLock.cfg` | test | `tasklog/invariants_test.go` の `TestIngest_Pruneと交錯しても最初のTaskCreateの記録が残る` |
| `handoff` | `NoResurrect` | `EdgeBind.cfg` | test | `edge/bind_invariants_test.go` の `TestBind_交錯しても消した辺を作り直さない` |
| `handoff` | `NoneMissed` | `FileNotice.cfg` | test | `notice.test.tsx` の `後から置かれたメモは、次に触ったときに伝える (models/handoff の NoneMissed)` |
| `handoff` | `NotStuck` | `MemoFix.cfg` | test | `parking/take_test.go` の `TestTake` (終了したセッションの着手を取り直せる) |
| `handoff` | `OneFixer` | `MemoFix.cfg` | test | `parking/take_test.go` の `TestTake_直すセッションは高々1つ` |
| `handoff` | `OneGuide` | `NoticeOverlap.cfg` | test | `peer-notice.test.tsx` の `並列の tool でも 1 つの結果に添える知らせは 1 つで、どちらの知らせも落とさない` |
| `handoff` | `OnlyHandedHasDestination` | `HandoffTyped.cfg` | test | `parking/invariants_test.go` の `TestHandoff_不変条件を乱択の交錯で破らない` |
| `handoff` | `PeerNotMissed` | `NoticeOverlap.cfg` | test | `peer-notice.test.tsx` の `メモを添えた結果にはセッションの知らせを重ねず、次の結果で伝える (models/handoff の NoticeOverlap)` と `メモを読めなくても、セッションの知らせは同じ結果で伝える` |
| `handoff` | `RecordsComplete` | `TaskLog.cfg` | test | `tasklog/invariants_test.go` の `TestIngest_TaskCreateの記録は乱択の交錯で失われない` |
| `handoff` | `StatusConverges` | `TaskUpdate.cfg` | test | `tasklog/invariants_test.go` の `TestIngest_hookが届き終えた記録は本体のタスクと一致する` と `TestIngest_古いTaskListの一覧が後のTaskUpdateのstatusを巻き戻さない` |
| `handoff` | `ToldIsShown` | `NoticeOverlap.cfg` | test | `peer-notice.test.tsx` の `並列の tool でも 1 つの結果に添える知らせは 1 つで、どちらの知らせも落とさない` |
| `handoff` | `UnlistedRemoved` | `TaskLog.cfg` | test | `tasklog/invariants_test.go` の `TestIngest_一覧の時点で記録にあり一覧に無いタスクは消える` |
| `harvest` | `NoLostRecord` | `HarvestLocked.cfg` | test | `record/invariants_test.go` の `TestWrite_並行のWriteでrecordを失わない` |
| `lineage` | `LineageAddsNoWait` | `Lineage.cfg` | test | `parkcli/lineage_test.go` の `TestRecordLineage_待ちの辺を増やさない` |
| `lineage` | `NoSelfLineage` | `Lineage.cfg` | test | `lineage/lineage_test.go` の `TestStore_Put_書かない組`、`parkcli/lineage_test.go` の `TestRecordHand_自分へ渡した` |
| `lineage` | `ReturnShown` | `Lineage.cfg` | test | `lineage/lineage_test.go` の `TestDescendants_循環`、`handoffs/handoffs_test.go` の `TestList_渡し返した先に印を付ける` |
| `lineage` | `WaitLoopShown` | `Lineage.cfg` | test | `deps/graph_test.go` の `TestGraph_deadlock`、`graph/invariants_test.go` の `TestBuild_ノードの数え上げはLinksから読み直した値と一致する` |
| `logrotate` | `NoLostLine` | `LogRotateExcl.cfg` | test | `applog/invariants_test.go` の `TestLogger_日付の境目で並行に書いても行を失わない` |
| `logrotate` | `RotatedKept` | `LogRotateExcl.cfg` | test | `applog/invariants_test.go` の `TestLogger_日付の境目で並行に書いても行を失わない` (前日の行が残ることを見る) |
| `noterepo` | `MatchedNoteLinks` | `NoteRepo.cfg` | generated | `links.model.test.js` の `edgeNoteRepo: モデルの答えどおりに補う`、`mention/model_test.go` の `TestInNote_モデルの答えどおりに補う` |
| `noterepo` | `NoWrongLink` | `NoteRepo.cfg` | generated | `links.model.test.js` の `edgeNoteRepo: モデルの答えどおりに補う`、`mention/model_test.go` の `TestInNote_モデルの答えどおりに補う` |
| `noterepo` | `NoWrongUnmatchedLink` | `NoteRepo.cfg` | generated | `links.model.test.js` の `edgeNoteRepo: モデルの答えどおりに補う`、`mention/model_test.go` の `TestInNote_モデルの答えどおりに補う` |
| `noterepo` | `RefNoteResolves` | `NoteRepo.cfg` | generated | `links.model.test.js` の `edgeNoteRepo: モデルの答えどおりに補う`、`mention/model_test.go` の `TestInNote_モデルの答えどおりに補う` |
| `noterepo` | `SameRepoStable` | `NoteRepo.cfg` | generated | `links.model.test.js` の `edgeNoteRepo: モデルの答えどおりに補う`、`mention/model_test.go` の `TestInNote_モデルの答えどおりに補う` |
| `prlink` | `AnchoredRepo` | `PRRepoKey.cfg` | test | `worklog/worklog_test.go` の `TestIngest_cwdのrepoの鍵を残しworktreeが消えても上書きしない` と `TestIngest_無くなったcwdからはrepoの鍵を求め直さない`、`refpoll/sessions_test.go` の `TestWorkSessionsIssuers_worktreeが消えても本来のrepoの鍵で導く` |
| `prlink` | `EventuallyAnchored` | `PRLinkRecord.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_PRからPRのbranchのセッションへ辺を導く` |
| `prlink` | `EventuallyIssuer` | `PRAuthor.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_PRを出した記録のセッションへ導く` |
| `prlink` | `EventuallyShown` | `PRLinkRecord.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_辺に無いPRも出した生きているセッションから導く`、`edge/anchor_test.go` の `TestAnchorAlone_辺に出ていないPRから導く` |
| `prlink` | `IssuerKept` | `PRAuthor.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_PRを出した記録のセッションへ導く`、`worklog/worklog_test.go` の `TestIngest_ghprcreateが出したPRを記録に残す` と `TestIngest_ghstacksubmitが作ったPRだけを記録に残す` |
| `prlink` | `LoopResolved` | `PRLinkRecord.cfg` | test | `edge/anchor_test.go` の `TestAnchor_PRより前にある形になったら導いた辺を消す`、`refpoll/refpoll_test.go` の `TestRefresh_PRより前にある形になったら導いた辺を消す` |
| `prlink` | `MemoRepo` | `PRRepoKey.cfg` | test | `parking/work_test.go` の `TestAdoptWork_worktreeが消えても記録のrepoの鍵でメモを置く` と `TestAdoptWork_repoの鍵の無い記録は移さない`、`parking/place_test.go` の `TestAdopt_movesTaskToParking` と `TestAdopt_rejects` |
| `prlink` | `NoDaemonLoop` | `PRLinkRecord.cfg` | test | `edge/anchor_test.go` の `TestAnchor_PRより前にあるセッションには導かない` と `TestAnchorAlone_輪になる形と外した組には導かない` |
| `prlink` | `NoDroppedDerived` | `PRLinkRecord.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_取りやめたPRから導いた辺を消して導き直さない`、`edge/decline_test.go` の `TestWithdraw_導いた辺だけを消し記録しない` |
| `prlink` | `NoRederive` | `PRLinkRecord.cfg` | test | `edge/decline_test.go` の `TestAnchor_人が消した組には導き直さない` と `TestAdd_人が書き直したら導かないの記録を外す` と `TestPrune_導かないの記録は飛ばした回から保持期間で消える`、`edge/anchor_test.go` の `TestDismissPR_消した辺のセッションの組を記録する` |
| `prlink` | `NoWrongAnchor` | `PRAuthor.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_PRを出した記録のセッションへ導く`、`worklog/worklog_test.go` の `TestIngest_ghprcreateでなければPRを残さない` |
| `prlink` | `PRKept` | `PRLinkRecord.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_マージ済みのPRも掃除の前に導く` と `TestRefresh_branchを切り替えた直後に初めて引いたマージ済みのPRも導く` と `TestRefresh_自分の待ちを書いても導いた辺はマージ後も1本だけ残る`、`edge/decline_test.go` の `TestSweep_導いた辺を残し人の辺を消す` |
| `prlink` | `PlacedRepo` | `PRRepoKey.cfg` | test | `deps/place_test.go` の `TestBuild_worktreeが消えた終了セッションを記録のrepoの鍵の列へ置く` と `TestBuild_worktreeが消えた終了セッションのタスクをタスクの記録のrepoの鍵の列へ置く` |
| `refstate` | `CacheSound` | `RefState.cfg` | test | `refstate/refstate_test.go` の `TestStore_Put_知らない状態は書かない` |
| `refstate` | `EdgeRemoved` | `RefState.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_済んだ参照の辺を消す` (済んだ後に書いた辺を含む) |
| `refstate` | `EventuallyCompleted` | `RefState.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_間引きと引き直し`、`refstate/refstate_test.go` の `TestDue` |
| `refstate` | `EventuallyDropped` | `RefState.cfg` | test | `refpoll/refpoll_test.go` の `TestGHState` (取りやめを分ける)、`refstate/refstate_test.go` の `TestDue` と `TestStore_Put_取りやめを書く` |
| `refstate` | `NoFalseComplete` | `RefState.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_ghの失敗` (失敗した参照の写しを書かない) と `TestGHState` (閉じた理由で分ける)、`deps/graph_test.go` の `TestGraph_refStates` |
| `refstate` | `OnlyDoneRemoved` | `RefState.cfg` | test | `refpoll/refpoll_test.go` の `TestRefresh_済んでいない参照の辺は残す` (取りやめを含む) |
| `rexlist` | `FailOnlyWhenDown` | `PaneList.cfg` | test | `rex/exec_test.go` の `TestExecClient_PaneList_SkipsClosedSession` |
| `rexlist` | `OkCoversListed` | `PaneList.cfg` | test | `rex/exec_test.go` の `TestExecClient_PaneList_SkipsClosedSession` (残りの session を列挙する) |
| `rexlist` | `SkipOnlyClosed` | `PaneList.cfg` | test | `rex/exec_test.go` の `TestExecClient_PaneList_FailureIsError` (not found 以外の失敗は全列挙の失敗) |
| `rexwatch` | `CatchesUp` | `RexWatch.cfg` | test | `watch/invariants_test.go` の `TestWatcher_Fillの後に見える状態はFillが読んだ状態より古くならない` (終わりに全 block が最後の版になることを見る) |
| `rexwatch` | `MutexReleased` | `RexWatch.cfg` | test | `watch/invariants_test.go` の `TestWatcher_Syncのseqまでのeventが届かなくてもPanesを止めない` |
| `rexwatch` | `NoRegress` | `RexWatch.cfg` | test | `watch/invariants_test.go` の `TestWatcher_Fillの後に見える状態はFillが読んだ状態より古くならない` |
| `spawnedclose` | `ErrOnlyWhenDownOrRefused` | `SpawnedClose.cfg` | test | `parkcli/spawned_test.go` の `TestCloseSpawnedSession_KillRaceGone` |
| `spawnedclose` | `FoldedIsOk` | `SpawnedClose.cfg` | test | `parkcli/spawned_test.go` の `TestCloseSpawnedSession_AlreadyGone` と `TestCloseSpawnedSession_UnmarkedAlreadyGone` |
| `spawnedclose` | `FoldedSpawnedIsOk` | `SpawnedClose.cfg` | test | `parkcli/spawned_test.go` の `TestCloseSpawnedSession_AlreadyGone` と `TestCloseSpawnedSession_UnmarkedAlreadyGone` |
| `spawnedclose` | `MarkKeptWhileLive` | `SpawnedClose.cfg` | test | `parkcli/spawned_test.go` の `TestCloseSpawnedSession_FailureKeepsMark` |
| `spawnedclose` | `MarkedLiveGetsClosed` | `SpawnedClose.cfg` | test | `parkcli/spawned_test.go` の `TestCloseSpawnedSession_KillsMarked` |
| `spawnedclose` | `NoKillUnmarked` | `SpawnedClose.cfg` | test | `parkcli/spawned_test.go` の `TestCloseSpawnedSession_RefusesUnmarked` |
| `spawnedclose` | `OkMeansGone` | `SpawnedClose.cfg` | test | `parkcli/spawned_test.go` の `TestCloseSpawnedSession_UnmarkedCountErr` と `TestCloseSpawnedSession_FailureKeepsMark` |
| `work` | `EndedStays` | `Work.cfg` | generated | `worklog/model_test.go` の `TestStore_モデルの答えどおりに動く` |
| `work` | `EventuallyEnded` | `Work.cfg` | test | `worklog/worklog_test.go` の `TestIngest_SessionEndはendedを書きresumeのSessionStartが消す` |
| `work` | `HumanSubjectKept` | `Work.cfg` | generated | `worklog/model_test.go` の `TestStore_モデルの答えどおりに動く` |
| `work` | `InferBounded` | `Work.cfg` | test | `work-infer.test.tsx` の `推定が失敗したら書かずに理由をログに残し、やり直しは上限 2 回まで (InferBounded)` |
| `work` | `NoLostUpdate` | `Work.cfg` | generated | `worklog/model_test.go` の `TestStore_モデルの答えどおりに動く` |
| `work` | `WorkAfterPrompt` | `Work.cfg` | generated | `worklog/model_test.go` の `TestStore_モデルの答えどおりに動く` |
| `work` | `WrittenKept` | `WorkDismiss.cfg` | test | `worklog/invariants_test.go` の `TestDismiss_終了の確認の後に書かれた記録を消さない` |
| `work` | `WrittenKeptByPrune` | `Work.cfg` | generated | `worklog/model_test.go` の `TestStore_モデルの答えどおりに動く` |
