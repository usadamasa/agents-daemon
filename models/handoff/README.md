# メモの受け渡しのモデル (TLA+)

パーキングのメモをセッションの間で渡す手順と、タスクの記録を hook が書く手順を TLA+ に写したもの。
複数のプロセス (各セッションの mod、hook、daemon) がロックの無いファイル越しに 1 つの状態を書き換えるので、
個々の関数ではなく手順の交錯を TLC に列挙させる (#242)。設計を変えるときは、先にここへ写して反例が出ないことを
見てから実装する。

| モジュール | 写しているもの |
| ---- | ---- |
| `Handoff.tla` | メモ 1 つを mod が取って渡す (peer / self / spawn)、戻す、捨てる。セッションの終了と daemon の見え方、終了したセッションのタスクを adopt する |
| `TaskLog.tla` | TaskCreate と TaskList の PostToolUse hook がタスクの記録を書く・同期する |
| `FileNotice.tla` | ファイルを触った tool の結果に、そのファイルに関係するメモを model 向けに添える。並列の tool の hook、呼び出しごとに `park list` で読んだ写しが update までに古くなること、compact と SessionStart の hook が記録する compact の回数 |
| `NoticeOverlap.tla` | 1 つの tool の結果に、メモの知らせと同じ repo のセッションの知らせのどちらを添えるか。並列の tool の hook |
| `MemoFix.tla` | 通知で同じメモを受け取った複数のセッションが、着手を取ってからメモの件を直す。セッションの終了と daemon の見え方、アプリの手渡しと捨てる |
| `EdgeBind.tla` | daemon が辺の `session:<名前>` の端点をセッション台帳のセッションに結びつける。CLI の `edge add` / `edge rm` と同じ辺のファイルを交錯して書く |
| `HandoffTyped.tla` | `Handoff.tla` の送信に「文面は入力欄に打ったが Enter を送らなかった」の結果を足し、宛先の利用者が残った文面を送る・消す |
| `TaskUpdate.tla` | 作成済みのタスクの status、blockedBy、削除を、TaskUpdate と TaskList の hook が順序の決まらない形で書く |
| `TaskDir.tla` | タスクの記録を書く hook の `MkdirAll` と `CreateTemp` の間に、daemon の掃除が空のセッションのディレクトリを消す |

どのステップが実装のどこに当たるかは `.tla` のコメントが持つ (ファイルと関数)。

## 回し方

```sh
task model-check          # 全 cfg を TLC で回し、期待 (反例なし / 反例あり) と突き合わせる
```

TLC は devShell の `tlaplus` (`tlc`)。CI の `model check` job は `.github/filters.yaml` の `models` に当たる PR と
main への push で回し、cfg ごとの log を artifact `tlc-logs` に残す。`scripts/model-check.sh` が `./tmp/tlc/` に
標準モジュールの展開先と探索の状態を置き、cfg ごとの log もそこに残す。

| cfg | 不変条件 | 成り立つ理由 |
| ---- | ---- | ---- |
| `Handoff.cfg` | `AtMostOneDelivery`: 1 つのメモは高々 1 つの宛先に渡る | 送る前に `park set` (status handed、from open) で取る。lock の中で読んでから書くので取れるのは 1 つの mod だけ |
| | `AtMostOneSession`: 1 つのメモから起きるセッションは高々 1 つ | 取ってから spawn する。claude が前景にならなかった (起きたか分からない) メモは戻さず handed のまま人に知らせる |
| | `LiveTaskKept`: 生きているセッションのタスクの記録は adopt で消えない | Adopt は、今の daemon がタスクの記録より後に書いた status.json に pane が無いときだけ通す |
| | `AdoptLeavesOne`: adopt でメモかタスクの一方は残る | メモを書いてから記録を消す |
| | `HandedWhenDelivered`: 届いたメモは handed のまま | Discard も from open で、取られたメモを上書きしない |
| | `HandedHasDestination`: handed のメモは宛先 (`handed_to`) を持つ | 取るときに宛先を同じ `park set` (to_session / to_repo) で書く |
| | `OnlyHandedHasDestination`: handed でないメモは宛先を持たない | 戻す・捨てる `park set` は宛先を空にする |
| | `DeliveredWhereRecorded`: 届いたメモの宛先は届いた先と同じ | mod は取ったときの宛先へ送り、spawn は起こす先の repo のまま書き直さない |
| `HandoffSplit.cfg` | `HandedHasDestination` が破れる (`violated` を期待) | 取るのと宛先を書くのを別の `park set` にすると、宛先の無い handed が見える。1 回の `park set` にした根拠 |
| `TaskLog.cfg` | `RecordsComplete`: TaskCreate の記録は失われない | TaskList の sync は、一覧の最大の id より大きい id の記録 (一覧の後に作られた) を消さない |
| `FileNotice.cfg` | `AtMostOnce`: 1 つのメモを添えるのは 1 つの context の中で高々 1 回 | 添えるメモを選ぶのと told に足すのを 1 回の `update` の中で行う。読んだ一覧が古くても、選ぶときに told を見る |
| | `NoneMissed`: 触ったファイルに関係するメモは、hook が済んだ時点で伝わっている | 読んだ一覧にあって told に無いものは全部添える。読んだ後に置かれたメモは次に触ったときに伝える |
| | `Informed`: compact の後に触ったファイルのメモを model が知っている | SessionStart の hook (source=compact) が compact の回数を進め、tool の hook が told の回数と違う回数を読んだら told を空にして伝え直す |
| `FileNoticeRace.cfg` | `AtMostOnce` が破れる (`violated` を期待) | told を読んでから別のステップで書くと、並列の 2 つの Read が同じメモを添える。選ぶのと足すのを 1 回にした根拠 |
| `FileNoticeCompact.cfg` | `Informed` が破れる (`violated` を期待) | compact の後も told を残すと、compact の前に伝えたメモを伝え直さない。添えたメモが要約に残るかは決まらないので、残らないものとして扱う。compact の後に told を空にする根拠 |
| `FileNoticeLag.cfg` | `Informed` が破れる (`violated` を期待) | compact の回数の記録が compact の後の最初の tool の呼び出しに遅れると、その呼び出しは伝え直さない。SessionStart の hook が最初の tool の呼び出しより前に済む前提の根拠 |
| `NoticeOverlap.cfg` | `OneGuide`: 1 つの結果に添える知らせは高々 1 つ | 1 つの hook がメモを先に選び、添えたらセッションの知らせを選ばない |
| | `MemoNotMissed`: メモの files を触った呼び出しが済んだら、メモは伝わっている | メモはセッションの知らせに譲らない |
| | `ToldIsShown`: 伝えたことにした知らせは、どれかの結果に添えてある | 添えない知らせは選ばない |
| | `PeerNotMissed`: 何も添えずに済んだ呼び出しがあれば、セッションは伝わっている | 回した知らせは、メモを添えなかった次の結果で選ぶ |
| `NoticeOverlapBoth.cfg` | `OneGuide` が破れる (`violated` を期待) | 2 つの hook が別々に添えると重なる。1 つの hook にまとめた根拠 |
| `NoticeOverlapPeerFirst.cfg` | `MemoNotMissed` が破れる (`violated` を期待) | セッションの知らせを先にすると、次に触るとは限らないファイルのメモが伝わらない。メモを先にした根拠 |
| `NoticeOverlapDrop.cfg` | `ToldIsShown` が破れる (`violated` を期待) | 両方を選んでから片方を捨てると、捨てた知らせが伝えたことになる |
| `MemoFix.cfg` | `OneFixer`: メモの件を直しているか直し終えたセッションは高々 1 つ | 直す前に `park take` で着手を取る。ロックの中で status.json とメモを読んでから `taken_by` を書く。アプリは着手されたメモを渡さない |
| | `NotStuck`: 着手したセッションの終了を daemon が写した後は、ほかのセッションがメモを取れる | 着手したセッションの pane が無ければ取り直せる |
| `MemoFixNoLease.cfg` | `OneFixer` が破れる (`violated` を期待) | 以前の実装。直し終えてから handed にするので、同じメモを受け取った 2 つのセッションが両方とも直す。着手を取らずに直す model もこの形になる |
| `MemoFixNoSteal.cfg` | `NotStuck` が破れる (`violated` を期待) | 直し終えずに終了したセッションの着手が残り、誰も直せなくなる |
| `MemoFixUnseen.cfg` | `OneFixer` が破れる (`violated` を期待) | 生きていても status.json に載らないセッションの着手は、終了したと見なされて取り直される。pane の見えるセッションだけに取らせる根拠 |
| `MemoFixHand.cfg` | `OneFixer` が破れる (`violated` を期待) | 着手されたメモをアプリから渡すと両方が直す。渡せないようにした根拠で、`force` を付けて渡すとこの形になる |
| `MemoFixResume.cfg` | `OneFixer` が破れる (`violated` を期待) | 受け入れた限界。着手を取り直された後に、終了したセッションを resume すると続きを直しうる。`fixed` は断られるので、重なったことには気付ける |
| `EdgeBind.cfg` | `BindOnce`: 結びついた端点は、辺が消されるまで名前や別のセッションに戻らない | `Add`、`Remove`、`Bind` が `edges/.lock` の中で読んでから書く。`edge add` は辺があれば端点を残す |
| | `NoResurrect`: `edge rm` で消した辺を結びつけの書き込みが作り直さない (辺を無い状態から作るのは `edge add` だけ) | `Bind` はロックの中で、辺があるときだけ書き直す |
| `EdgeBindRaceAdd.cfg` | `BindOnce` が破れる (`violated` を期待) | ロック無しで `edge add` が読んでから書くと、間に結びついた端点を読んだ値 (名前) に戻す |
| `EdgeBindRaceRemove.cfg` | `NoResurrect` が破れる (`violated` を期待) | ロック無しで結びつけが読んでから書くと、間に `edge rm` で消した辺を作り直す。ロックを取った根拠 |
| `HandoffTyped.cfg` | `Handoff.cfg` の不変条件 | 実装済み。文面を打った後の失敗は、spawn の `foreground=false` と同じく戻さず handed のまま残す (`tell` が error と一緒に pane を返したとき、`parkhand` が戻さない) |
| `HandoffTypedRevert.cfg` | `AtMostOneDelivery` が破れる (`violated` を期待) | 以前の実装。文面を打った後の失敗も open に戻すので、取り直した mod の送信と、利用者が残った文面に押す Enter で 2 回届く。`HandoffTyped.cfg` と `TypedMode` だけが違う |
| `TaskUpdate.cfg` | `StatusConverges`: hook が動き終わった時点で、消していないタスクの記録は本体と同じ status を持つ | 直し方の案。sync は status を進める向きにだけ書く。update はセッションのロックの中で読んで書く。update のロックは実装済み。sync の「進める向き」と「blockedBy の和」は入れていない (status を戻す TaskUpdate を拾えなくなるため。今の sync は一覧の値で置き換える) |
| | `BlockedConverges`: 同じく blockedBy が本体と同じ | sync は blockedBy の和を取り、update はロックの中で読んで書く |
| | `DeletedStays`: 同じく、消したタスクの記録が無い | 消した記録の墓標を残し、sync も update も墓標を作り直さない。実装済み (`<task_id>.deleted`) |
| `TaskUpdateStaleList.cfg` | `StatusConverges` が破れる (`violated` を期待) | 今の sync。TaskList の後の TaskUpdate (completed) の hook が先に書き、古い一覧の sync が pending で置き換える。PostToolUse の入力に順序の材料が無いので残る |
| `TaskUpdateResurrect.cfg` | `DeletedStays` が破れる (`violated` を期待) | 墓標を入れる前の実装。TaskList の後に消したタスクの記録を、古い一覧の sync が作り直す。`UpdateMode = "locked"` にすると、消す前に呼んだ TaskUpdate の hook が削除の hook の後に動き、記録が無いので base から作り直す経路も出る |
| `TaskUpdateRace.cfg` | `BlockedConverges` が破れる (`violated` を期待) | update をロック無しで読んで書く、以前の実装 (sync は案のまま)。同じタスクへの並列の TaskUpdate が、片方の blocker を失う。`TaskUpdate.cfg` と `UpdateMode` だけが違う |
| `TaskDirLock.cfg` | `NoLostWrite`: hook が書こうとした記録を落とさない | 実装済み。セッションのディレクトリの外のロック (`tasks/` のディレクトリへの flock) を hook の `MkdirAll` から rename までは共有で、掃除は排他で取る |
| `TaskDirNone.cfg` | `NoLostWrite` が破れる (`violated` を期待) | 以前の実装。`MkdirAll` の後、`CreateTemp` の前に掃除が空のディレクトリを消すと、hook は記録を落として exit 0 で終える。`TaskDirLock.cfg` と `Mode` だけが違う |
| `TaskDirRetry.cfg` | `NoLostWrite` | やり直しの案 (ENOENT で `MkdirAll` から 1 回やり直す)。1 回の書き込みの間に掃除が 1 回しか走らない (`MaxPrunes = 1`) ときだけ成り立つ |
| `TaskDirRetryTwice.cfg` | `NoLostWrite` が破れる (`violated` を期待) | やり直しの案の限界。やり直しの間にもう 1 回掃除が走ると落とす。掃除の間隔 (1 時間) に頼る |

`violated` を期待する cfg は、`model-check.sh` の登録の行に書いた期待が持つ。期待と違えば `model-check.sh` は exit 1 にする。

同じ不変条件を、実物の Store を goroutine で交錯させる乱択テストが実装に対して持つ (`task test` で回る)。
モデルは設計を変えるときに先に反例を探す場所で、実装の正しさはテストが持つ。

| 不変条件 | テスト |
| ---- | ---- |
| `AtMostOneDelivery` / `AtMostOneSession` / `HandedWhenDelivered` / `HandedHasDestination` / `OnlyHandedHasDestination` / `DeliveredWhereRecorded` と Claim の排他 | `parking/invariants_test.go` |
| `LiveTaskKept` / `AdoptLeavesOne` (実物の `daemonstate.SessionExited` で daemon の pid と status.json を読む) | `parking/adopt_invariants_test.go` |
| `OneFixer` / `NotStuck` | `parking/take_test.go` |
| `RecordsComplete` | `tasklog/invariants_test.go` |
| `BindOnce` / `NoResurrect` と、書いたときの参照の組・今の参照の組ごとに辺が 1 本 | `edge/bind_invariants_test.go` |

mod の側 (取る → 送る → 届かなければ戻す、spawn で前景にならなければ戻さない、Discard は from open) は
`hooks/deps.test.tsx` が `park` と `spawn` の呼び出しの列で固定する。`AtMostOnce` / `NoneMissed` / `Informed` は
`hooks/notice.test.tsx` が並列の `tool.call` と `work get` の compact の回数で固定し、`NoticeOverlap.cfg` の不変条件は `hooks/peer-notice.test.tsx` が固定する。回数を数える側は
`worklog/worklog_test.go` が固定する。

## 前提

- ファイルの書き込みは `statefile.WriteJSONAtomic` なので、1 回の書き込みを原子的な 1 ステップにしている。
- 送信と spawn の成否、`park set` の成否、セッションの終了、daemon の生き死には非決定。各 mod が同じメモを渡そうとする
  回数は `MaxAttempts` まで。
- `park set` の戻しが失敗したメモは handed のまま残る (人が `park set` で status open に戻す)。これは性質を破らない
  (届いていないメモが handed なだけ) ので、モデルでも失敗を許している。
- 始まりの状態では daemon がそのセッションを生きていると見ている。タスクの記録より古い status.json は Adopt が受け付けない
  ので、「記録はあるのに daemon がまだそのセッションを見ていない」状態は始まりに置かない。
- Claude Code は compact をターンの間に行い、tool の hook と交錯させない (`hooks/notice.ts` の cc-premise の実測で、hook と
  compact の境目のあいだに tool は動いていない)。`FileNotice.tla` の compact は、途中の
  呼び出しが無いときだけ起きる 1 ステップにしている。回数は `MaxCompacts` まで。
- compact の後の SessionStart の hook (source=compact) は、compact の後の最初の tool の呼び出しより前に済むとしている。
  モデルでは `RecordLag = FALSE` に当たり、実測の根拠は `hooks/notice.ts` の cc-premise が持つ。
- Claude Code は subagent の compact でも親の session_id で同じ hook を呼ぶ。その hook の入力は `agent_id` を持つので、
  `worklog` は数えない (`worklog` の cc-premise)。モデルには subagent の compact を置いていない。
- hook は PostToolUse で、同じターンの並列の tool の hook は順序が決まらないとしている。Claude Code のタスクの id は
  セッションの中で 1 から順に増える整数としている (`tasklog` の cc-premise)。
- `Handoff.tla` は housekeeping (mtime による削除) を置いていない。1 回の受け渡しの間に上の不変条件と絡まないため。
  掃除がセッションのディレクトリを消す交錯は `TaskDir.tla` が持つ。
- `Handoff.tla` は終了したセッションの resume を置かない。`LiveTaskKept` はこの前提の下で成り立つ。resume の直後、
  daemon の次の tick の前は status.json が終了を示したままなので、Adopt が生き返ったセッションのタスクを移しうる
  (`models/work` の `Dismiss.tla`、`WorkDismissStale.cfg`)。
- `MemoFix.tla` は、model が `memo_acted` の答えに従うとしている。着手した後に生きたまま status.json から消えることは無い
  ともしている。直さずに忘れたセッションは終了するまで着手を持ち続ける (外すと 2 人目が直し始める)。人は `park set` で外せる。
- `HandoffTyped.tla` は、打ちかけの文がある宛先へ tell が打たない (`tell` の `typedRemainder`) ことを写す。Enter の送信が
  失敗と返ったのに届いていた場合は、文面が残った場合と同じ結果 (後から届きうる) に含める。`tell` は文面を打ち終えた後の
  失敗のときだけ error と一緒に `PaneID` を返し、`SendText` の失敗では返さない。`parkhand` はこれで打ち終えたかを見分ける。
- `TaskUpdate.tla` はタスク 2 つ、TaskUpdate 3 回、TaskList 2 回で探す。本体のタスクは作成済みで記録もある状態から
  始める (作成の取りこぼしは `TaskLog.tla` が持つ)。status は pending から completed へ進むだけで、blocker の a と b は
  完了しない。sync の案 (進める向きと和) はこの 2 つに頼る。status を戻す TaskUpdate があると sync はその戻しを拾えず、
  TaskList の blockedBy は完了した blocker を載せない (`tasklog` の `sync` のコメントによる。ここでは確かめていない)
  ので、和を取ると完了した blocker が記録に残り続ける。
- `TaskDir.tla` は書き込み 2 回、掃除 2 回 (`TaskDirRetry.cfg` は 1 回) で探す。期限の過ぎた記録のファイルを消す段は
  「始まりの時点でディレクトリは空」に縮める。
- TLC の結果は cfg の定数での有界の検査で、証明ではない。
- `EdgeBind.tla` は辺 1 本と、`edge add` と `edge rm` と結びつけを 1 つずつ置く。結びつけるセッションの選び方
  (台帳の first_seen と辺の created_at、`ledger.Pick`) は非決定にし、現れたセッションのどれでも選べることにして広く
  探す。`edge rm` の os.Remove は 1 ステップ。
- 不変条件は `Mods = {m1}` でも回る。取ってから送る形は、mod 同士の取り合いだけでなく同じ mod の押し直しも閉じる。
