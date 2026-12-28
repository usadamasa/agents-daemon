# 実装での担保がまだ無い性質

モデルにあって、実装で成り立つことを確かめていない性質。ここに載っている間は `task conformance` が通す。
担保するテストを書いたら、行を [conformance.md](conformance.md) へ移す。
`task conformance:todo` が、漏れた性質を「未調査」で足し、担保した性質と消えた性質の行を落とす。

| モデル | 性質 | 理由 |
| ---- | ---- | ---- |
| `buildlock` | `StampMonotone` | hook が stamp を比べた後に新しい build が割り込む交錯を、bats のテストで順序付けられない。lock の後に読み直すことは `build-daemon.bats` の「古い version のソースから建てても cache の stamp の version を下げない」が見る |
| `buildlock` | `StampNotAhead` | バイナリを stamp より先に置き換える順序を見るテストが無い |
| `card` | `EventuallyLeaves` | liveness。作業の記録が消えた後に完了タスクも消えてカードが抜けるまでを、通しで見るテストが無い |
| `daemonlife` | `PidFileNamesDaemon` | `stop` の読むと消すの間に daemon が起動する交錯を、テストで順序付けられない |
| `daemonlife` | `StopMeansStopped` | lock の受け渡しの途中に `stop` が入る交錯を、テストで順序付けられない。後継まで止めることは `handover_test.go` が見る |
| `harvest` | `FinalComplete` | `--incremental` で次の harvest が拾い直すところまでを、並行の実行で見るテストが無い |
| `lineage` | `NoReturn` | 成り立たない。`park hand` は生きているセッションへ渡せるので、渡した作業が呼んだセッションへ戻りうる。戻ったことは `handoffs` の `returned` が見せる (`ReturnShown`) |
| `lineage` | `NoWaitLoop` | 成り立たない。待ちの辺はセッションが自由に書くので輪になりうる。輪は依存図が止まっていると見せる (`WaitLoopShown`) |
| `lineage` | `SpawnNeverReturns` | テストが無い。`spawn` の `session_id` に起きたことのあるセッションの ID を渡したときに、同じ ID のセッションが起きないことを見るテストが無い |
| `lineage` | `ToldReturnShown` | 成り立たない。`tell` は記録を残さないので、`tell` での渡し返しは `handoffs` に出ない (受け入れた限界) |
| `reapcount` | `NoKillAddedTab` | 成り立たない。rex に条件付きの kill が無い。反例を skip のテストに残している |
| `reapcount` | `NoReaperKillAddedTab` | 成り立たない。同上 |
| `rexwatch` | `PublishedIsSynced` | 全列挙の後の Sync まで当てる前に公開しないことを、直接見るテストが無い |
| `spawnedclose` | `CloseTerminates` | liveness。rex が応答しないときに close が終わることを見るテストが無い |
| `work` | `LiveNotRemoved` | 成り立たない。resume の後、次の tick と最初の hook の前は記録を消しうる (受け入れた限界) |
