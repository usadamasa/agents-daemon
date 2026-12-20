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
| `handoff` | `BlockedConverges` | `TaskUpdate.cfg` は sync が blockedBy の和を取る案で、実装は一覧の値で置き換える。update どうしの交錯だけは `tasklog/invariants_test.go` が見る |
| `handoff` | `DeletedStays` | 実装済みの形 (墓標を残し、sync は置き換える) の cfg が無い。実装の側は `tasklog/invariants_test.go` が見る |
| `handoff` | `StatusConverges` | 成り立たない。古い一覧の sync が後の completed を巻き戻す。反例を skip のテストに残している |
| `harvest` | `FinalComplete` | `--incremental` で次の harvest が拾い直すところまでを、並行の実行で見るテストが無い |
| `reapcount` | `NoKillAddedTab` | 成り立たない。rex に条件付きの kill が無い。反例を skip のテストに残している |
| `reapcount` | `NoReaperKillAddedTab` | 成り立たない。同上 |
| `rexwatch` | `PublishedIsSynced` | 全列挙の後の Sync まで当てる前に公開しないことを、直接見るテストが無い |
| `spawnedclose` | `CloseTerminates` | liveness。rex が応答しないときに close が終わることを見るテストが無い |
| `work` | `LiveNotRemoved` | 成り立たない。resume の後、次の tick と最初の hook の前は記録を消しうる (受け入れた限界) |
