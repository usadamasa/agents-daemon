# agents-daemon のコマンド・設定・アプリ・制約

## コマンド

バイナリは `${XDG_CACHE_HOME:-~/.cache}/agents-daemon/bin/agents-daemon` にある。PATH には入れていないので、
手で叩くときは絶対パスで呼ぶか、そのディレクトリを PATH に足す。全コマンドの一覧は `agents-daemon --help` が出す。

```sh
agents-daemon daemon --ensure [--dry-run]      # 居なければ detach 起動 (hook 用)
agents-daemon daemon --foreground [--dry-run]  # このプロセスで回す (デバッグ用)
agents-daemon status                           # 稼働状況、監視中の pane、ログの末尾
agents-daemon --json status                    # 同じものを JSON で出す (--json は他のコマンドにも効く。下の「--json」)
agents-daemon logs -n 80                       # 現行ログ (daemon.log) の末尾
agents-daemon logs --events                    # 依存図とパーキングロットの経路 (タスクの記録、パーキング、mod) の出来事のログの末尾
agents-daemon doctor                           # 前提条件の診断 (下の「診断」)
agents-daemon stop                             # SIGTERM を送って停止
agents-daemon update                           # plugin を更新し、daemon を建て直す (下の「plugin の更新後に daemon を入れ替える」)
agents-daemon version                          # 建てた元の plugin の version (バイナリの隣の stamp を読む)
COLUMNS=200 agents-daemon statusline < in.json # statusline を描画し、state file も書く (statusLine.command が呼ぶ)
agents-daemon ingest-statusline < in.json      # statusline の stdin から state file だけを書く (自前の statusline が呼ぶ)
agents-daemon dream harvest --incremental      # 直近の transcript を集める (Stop hook が --detach 付きで呼ぶ)
agents-daemon dream mine|stage|adopt|forget    # 記憶階層の consolidation の実行系 (agents-daemon:dream skill)
agents-daemon dream policy                     # config.json の dream.policy が指す規約のファイルを読み、合わせた結果を JSON で出す
agents-daemon edge add|rm|list                 # セッションをまたぐ作業の依存を書く・消す・一覧する (下の「セッションをまたぐ辺を書く」)
agents-daemon park list|set                    # パーキングのメモを一覧する・書き換える (stdin の JSON で受ける)
agents-daemon park take|release < request.json # メモの件を直す前に着手を取る・直さずに返す (mod が呼ぶ)
agents-daemon park hand < request.json         # メモを取って渡し、届かなければ戻す (アプリが呼ぶ)
agents-daemon spawn < request.json             # 本文を最初のターンにした Claude Code を repo を cwd にして rex に起こす (アプリと peer-sessions skill が呼ぶ)。足し先の既定は起こす側の block の居る session のタブ、rex の block の外なら新しい session
agents-daemon handoffs < request.json          # 自分が spawn か park hand で渡した先の今の様子をまとめて読む (下の「渡した先の様子を読む」)
agents-daemon tell < request.json              # 生きているセッションの入力欄に文面を打つ (アプリが呼ぶ)
agents-daemon focus < request.json             # 生きているセッションの pane の居る window を Rex.app に表示させる (アプリが呼ぶ。Rex.app の Remote Control が要る)
```

アプリと mod が呼ぶコマンドは、入力を stdin の JSON で受ける。対象は `deps`、`peers`、`handoffs`、`park`、`edge add` / `rm`、
`task dismiss`、`work set` / `get`、`spawn`、`tell`、`focus`、`event-log` になる。
形は `internal/protocol/protocol.schema.json` が持つ。

### `--dry-run`

pane の列挙と state の記録・掃除は本番と同じ経路で行い、起こした session の後片付けだけをしない。
どの session を閉じていたかはログに残る。`--ensure` から detach 起動するときもこのフラグは引き継がれる。

SessionStart hook は `--dry-run` を付けずに配線してある。手動で `--foreground --dry-run` を回す使い方を想定している。

### plugin の更新後に daemon を入れ替える

`claude plugin update` はバイナリを建て直さない。建て直すのは次の SessionStart hook で、
それまで動いている daemon は古いバージョンのまま。セッションを開き直さずに plugin の更新から入れ替えまでを済ませるには、
`update` を打つ。

```sh
~/.cache/agents-daemon/bin/agents-daemon update
```

`claude plugin marketplace update`、`claude plugin update` を走らせ、更新したバージョンでバイナリを建て直す。
段が失敗したら後の段は走らせない。動いている daemon は差し替えを次の tick で検知して自分で入れ替わる。
依存図のアプリ (`~/Applications/agent-tasks.app`) も続けて建て直す。開いているアプリは数秒のうちにヘッダーへ
緑のボタン「↻ Update <バージョン>」を出し、押すと窓の位置と大きさ、選んでいたもの、打ちかけの指示と補足、完了の表示、
repo の絞り込み、スクロール位置を引き継いで新しいバージョンに入れ替わる。
開いている窓のバージョンは窓の title (`agent-tasks <バージョン>`) とアプリのメニューの About に出る。
`agents-daemon version` が plugin のバージョンを出し、`logs` に「実行ファイルが更新されたため入れ替わります」が出れば
済んでいる。Claude Code の sandbox は `~/.claude/plugins` と `~/.cache/agents-daemon` に書けないので、
利用者が `!` で打つ。

起動中のセッションは、起動したときのバージョンの hook と mod を使い続ける。hook (タスクの記録など) は新しいバイナリへ
そのまま渡すので止まらない。ただし、新しいバージョンで廃止したサブコマンドを呼ぶ hook は `unknown command` で失敗する。
mod は古いバージョンの形の JSON を送り、新しいバイナリの schema に合わなければ弾かれる。
hook か mod の失敗が出たセッションは開き直す。開き直す手順は `agents-daemon:restarting-session` skill にある。

### build の失敗から建て直す

SessionStart hook の build は裏で走るので、失敗は次のセッションの開始時にメッセージで出る。
`daemon のビルドに失敗しています` か `依存図のアプリ (agent-tasks) のビルドに失敗しています` に続けて、
go の最後の行 (原因) と建て直すコマンドが並ぶ。同じ 2 行は `$STATE/logs/build.log` にも残る。

go build は `GOTOOLCHAIN=auto` で走るので、PATH の go が古くても要るバージョンの toolchain を取りに行く。
取得にも失敗する (オフラインなど) ときは、原因を取り除いてからメッセージのコマンドを打つ。
Claude Code の sandbox は `~/.cache/agents-daemon` に書けないので、`!` を付けて打つ。

```sh
! <plugin の置き場>/hooks/build-daemon.sh   # daemon (続けて依存図のアプリも建てる)
! <plugin の置き場>/hooks/build-gui.sh      # 依存図のアプリだけ
```

`<plugin の置き場>` はメッセージに出るパスを使う。建てられたら失敗の印は消え、`build-daemon.sh` は daemon も起こす。
動いている daemon は差し替えを次の tick で検知して入れ替わる。

### セッションをまたぐ辺を書く

作業を別のセッションへ渡す側が、渡すときに「何の後か」を書く (#134)。辺の形と参照の書式はこの節が持つ。
どの向きの辺を書くか、after に置くタスクの選び方、peer の成果が PR になったときの付け替えは
`agents-daemon:peer-sessions` skill の「依存の辺を書く」が持つ。
辺は「before が済まないと after を始められない」を表す。結果は JSON で stdout に出る。
渡す操作から両端を自動で決めることはせず、辺の無い生きているセッションへ `SendMessage` で送ると、
その tool の結果で送った model に辺の書き方を伝える (#172)。

アプリと mod が呼ぶコマンド (`deps`、`peers`、`handoffs`、`park`、`edge add` / `rm`、`task dismiss`、`work set` / `get`、`spawn`、`tell`、`focus`、`event-log`) は入力を
stdin の JSON だけで受ける。
形と欄の意味はバイナリに埋め込んだ JSON Schema (`protocol/protocol.schema.json`) の `$defs` が持ち、
外れた入力は schema の検証の文言で弾く。人が打つときも同じ JSON を渡す。

例の `agents-daemon` は置き場のパス (`${XDG_CACHE_HOME:-$HOME/.cache}/agents-daemon/bin/agents-daemon`) に読み替える。

```sh
printf '%s' '{"before":{"ref":"sid:<待つ相手の uuid>","cwd":"<その session に渡した cwd>"},"after":{"ref":"sid:<peer の uuid>","cwd":"<peer に渡した cwd>"},"note":"<何の後か>"}' \
  | agents-daemon edge add                                 # EdgeAddRequest → EdgeAdded。peer が別の作業の後
printf '%s' '{"before":{"ref":"sid:<peer の uuid>","cwd":"<peer に渡した cwd>"},"after":{"task":"3"},"note":"<何の後か>"}' \
  | agents-daemon edge add                                 # 自分のセッションのタスク 3 が peer の完了の後
printf '%s' '{"before":{"ref":"pr:usadamasa/agents-daemon#143","cwd":"/abs/repo"},"after":{"task":"3"},"note":"PR #143 のマージの後"}' \
  | agents-daemon edge add                                 # 自分のセッションのタスク 3 が PR のマージの後
printf '%s' '{"before":{"ref":"session:ad-135","cwd":"/abs/repo"},"after":{"ref":"issue:usadamasa/agents-daemon#143","cwd":"/abs/repo"},"note":"段 4 のリリースの後"}' \
  | agents-daemon edge add                                 # 名前で指す端点 (下の session:<名前>)
printf '%s' '{"before":{...},"after":{...}}' | agents-daemon edge rm   # EdgeRemoveRequest → EdgeRemoved
agents-daemon edge list --cwd <dir> [--here | --repo <main worktree>] [--ref <参照>]
```

- 端点は `ref` (cwd も要る) か `task` のどちらか 1 つで指す
- 参照 (`ref`) は `session:<セッション名>` (ListAgents の名前。`claude --name` で起こしたならその名前)、`sid:<session_id>`、`issue:<owner>/<repo>#<番号>`、
  `pr:<owner>/<repo>#<番号>`、`task:<session_id>/<task_id>` のどれか。依存図のノードの key はこの形なので、
  `deps` の JSON の key をそのまま渡せる (TodoWrite の項目 `todo:` は端点にできない)
- `task` は書く側のセッション自身のタスクの id。参照 `task:<session_id>/<id>` はバイナリが環境の
  `CLAUDE_CODE_SESSION_ID` から組み (無ければエラー)、cwd を省くとバイナリの cwd になる。`edge rm` も同じ形で当たる
- `ref` の端点の cwd は、その作業のセッションを起こしたディレクトリ (絶対パス)。端点の repo はここから決め、
  書く側のセッション自身の cwd は見ない
- peer の `sid:<uuid>` は `spawn` の結果の `session_id`。`spawn` の指定に `session_id` (`uuidgen` の値を小文字で) を
  書けば起こす前から決まるので、起こす前にも辺を書ける
- note に書く番号は端点の参照の番号 (PR 番号) に揃える。依存図は note の `#N` を、番号の合う端点の参照の repo へ
  リンクする。PR が閉じる issue の番号を書くと、repo をまたぐ辺ではリンクにならない
- 端点に番号の合う参照が無い note は `repo#N` (`agents-daemon#469 の処理の後`) で書く。素の `#N` は辺が触れる repo が
  1 つのときしか解けず、依存図に issue / PR の題が出ない
- 同じ参照の組 (向きを含む) は同じ辺になる。登録し直すと note と repo を書き直し、保持期間 (7 日) を数え直す
- `session:<名前>` の端点は、daemon が tick ごとにセッション台帳 (`sessions/`) を見て 1 回だけ session ID に結びつけ、
  `sid:<session_id>` に書き換える (元の参照は `bound_from` に残る)。辺を書いた時点で動いていた同名のセッションが
  あれば、そのうち最も新しく起きたもの (直前に `claude --name` で起こした相手)、無ければ後から最初に現れたものに
  結びつく。辺を書く前に終わった同名のセッションには結びつかない。結びついた端点は、同じ名前のセッションを
  起こし直しても変わらない。取り違えたら `edge rm` してから `sid:<session_id>` で書き直す。daemon が動いていない
  間は結びつかず、依存図には名前の置き場のノードで出る
- 結びついた後も、書いたときの参照の組 (`session:<名前>`) と結びついた後の参照の組 (`sid:<session_id>`) のどちらで
  `edge add` / `edge rm` しても同じ辺に当たる。`edge add` は結びついた端点を名前に戻さない
- `issue:` / `pr:` の端点は daemon が gh で状態を引き (open は 5 分ごと)、マージした PR と completed で閉じた issue は
  依存図で完了にする。その参照を before に持つ辺は daemon が消し (下の導いた辺は除く)、daemon.log に 1 行書く。
  after にあるだけの辺は残る
- open と引けた参照は「open (待ち)」になり、待っている下流の `blocked_by` に載る。まだ引けていない参照は「外部 (未取得)」で、
  済んだか分からないので `blocked_by` に載らない
- open の PR の箱は「open (待ち)」の代わりに、次に手を動かす段 (CI 失敗、衝突、Draft、変更要求、approve 待ち、CI 実行中、
  base より古い、マージ可、CI 通過、approved の順で 1 つ) を出し、残りは単体ビューに並べる。段が分からない PR は「open (待ち)」のまま
- マージせずに閉じた PR と、not planned / duplicate で閉じた issue は「取りやめ」になる。完了にはせず、待っていた下流を
  止めている手当ての要るノードとして出し、辺も残す。代わりの PR へ付け替える (`edge rm` してから `edge add`) か、
  待ちが要らなければ `edge rm` する
- gh が無い・未認証・失敗した間は前に引けた状態 (無ければ外部) のまま残り、辺も消えない
- daemon は PR から、その PR を出したセッションへの辺 (`pr:` → `sid:<session_id>`、`derived` が true) を導く。
  PR が済まないとセッションの作業を終えられない向きで、依存図ではセッションの末端のタスク (複数ならセッションの
  ノード) につなぐ。出したセッションは、`gh pr create` か `gh stack submit` / `gh stack link` が作った PR の URL を
  Bash の PostToolUse hook が残した作業の記録 (`prs`) の持ち主。PR が既に辺の端点にあれば、そのセッションが
  終了していても別の branch へ移っていても導く。PR がどの辺にも無ければ、セッションが生きている間だけ導き、
  PR を待つ辺が無くても PR のノードが依存図に出る。
  記録が無い PR (web や GitHub の MCP で作った PR) は、辺の端点にあり、PR の repo (origin) と head branch で
  動いている生きているセッションが 1 つだけのときに書く。その PR から導いた辺が既にあれば、ほかのセッションへは導かない。
  そのセッション (`sid:` か自分のタスク) を before、PR を after に持つ辺があれば輪になるので書かず、後から書かれたら
  導いた辺を消す。人が同じ組 (`pr:` → `sid:`) を書いていれば、導いた印を付け直す。`pr:` → `sid:` の辺を
  `edge rm` (アプリの Unlink も) で消すと、その組は導き直さない (記録 `edges/<id>.declined` は導く条件が途切れて
  7 日で消える)。同じ参照の組で `edge add` すると記録が消え、導いた辺を書き直しても印は残る。PR がマージされても
  導いた辺は掃除で消えず、完了の PR のノードがセッションの上流に残る。出したセッションが終われば依存図から畳まれ、
  保持期間 (7 日) で消える。マージせずに閉じた PR (取りやめ) から導いた辺は daemon が消し、導き直さない
  (人の辺は残る)
- `list` はすべての辺を出す。`--ref` は今の参照 (結びついた後なら `sid:`) で絞る。`--cwd` は `--here` の基準で、`--repo` / `--here` / `--ref` はどちらかの端点で絞る

### パーキングのメモを一覧する・書き換える

```sh
printf '%s' '{"status":"open","here":true,"cwd":"/abs/dir"}' | agents-daemon park list   # ParkListRequest → ParkingItemList
printf '%s' '{"id":"<id>","status":"open"}' | agents-daemon park set                      # 渡せなかったメモを手で戻す
printf '%s' '{"id":"<id>","status":"handed","from":"open","to_issue":"<owner>/<repo>#<番号>"}' | agents-daemon park set   # issue に起票したメモを handed にして起票先を残す
```

- メモは出自 `origin` を持つ。`placed` は model が park tool で置いたメモ、
  `adopted` は終了したセッションの未完了のタスクか作業を、アプリの `Memo` (`park adopt`) で移したメモ
- handed のメモは宛先 `handed_to` (`sid:<session_id>`、新しく起こしたセッションの `repo:<path>`、起票した issue の `issue:<owner>/<repo>#<番号>` のどれか) を持つ。
  アプリは保持期間 (7 日) の間、`sid:` の宛先をそのセッションのノード (無ければそのセッションのタスクのノード) の
  `Memos received` に、`repo:` の宛先をパーキングロットのその repo の `Handed` の節に出す。`issue:` の宛先は
  メモを置いた repo の `Handed` の節に出し、メモの `To` を押すと issue のページを開く (その issue が図にあれば、そのノードを選ぶ)
- メモを渡すのはアプリの `Task` と `Issue` (`park hand`)。取る (handed)、送る (生きているセッションの
  入力欄に `tell` で打つか、`spawn` で新しいセッションを起こす)、届かなければ戻す (open) を 1 回で行う。文面を
  入力欄に打った後に止まった (Enter を送らなかった) ときは、残った文面が Enter で届くので handed のまま残す
- ファイルを触ったセッションに伝えたメモは `logs --events` の `mod.notice`、model の反応は `mod.notice.acted` に残る
  (`action=fixing` は直す前に着手した、`release` は着手を返した、`fixed` は直した、`considered` は判断に使った。
  ログの保持期間は 7 日)。直したメモはそのセッション宛ての handed になる
- 同じメモは複数のセッションに伝わるので、直すセッションは先に着手 `taken_by` を取る (`park take`)。取れるのは 1 つの
  セッションだけで、そのセッションが終了するとほかが取り直せる。daemon から pane の見えないセッション (rex の block の外、
  `claude -p`) は取れない
- 生きているセッションが着手したメモは、アプリから渡せない。直さないまま忘れられた着手は、上の `park set` の `open` で
  外す。外さずに渡すなら、`park set` か `park hand` の JSON に `"force":true` を足す

### 終了したセッションのタスクと作業、済んだ issue / PR を一覧から外す

```sh
printf '%s' '{"ref":"task:<session_id>/<task_id>"}' | agents-daemon task dismiss   # TaskDismissRequest → {}
printf '%s' '{"ref":"sid:<session_id>"}' | agents-daemon task dismiss              # セッションの作業と、それを端点に持つ辺
printf '%s' '{"ref":"pr:<owner>/<repo>#<n>"}' | agents-daemon task dismiss         # 済んだ issue / PR を端点に持つ辺
```

- アプリの `Remove` と `Dismiss ended (n)` (1 つずつ呼ぶ) が使う。終了したセッションの
  タスクの記録 (完了しているかを問わない) か作業の記録 (`sid:`、#368) を消す
- `issue:` / `pr:` は写しが merged / closed のものだけ受け、その参照を端点に持つ辺を消す。daemon の掃除が消すのは
  済んだ参照を before に持つ辺のうち導いたもの以外で、PR からそれを出したセッションへ導いた辺と、済んだ参照が
  after に残る辺はこれで外す。外した PR からは、外した辺の `sid:` へも PR を出したセッションへも導き直さない
- セッションの終了は動いている daemon の status.json で確かめ、確かめられなければ消さずに exit 1 で理由を出す
- 確かめた後に記録が書き換わっていれば (resume したセッションの書き込み)、記録も辺も消さずに成功で返り、理由は
  `*.dismiss.failed` としてログにだけ残る。`park adopt` も同じで、メモを置かずに記録を残す
- 消した記録は戻せない。メモとして残すなら `Memo` (`park adopt`。`sid:` も受ける) を使う

### セッションの作業の記録を読む・題を直す

```sh
printf '%s' '{"session_id":"<session_id>"}' | agents-daemon work get                       # WorkGetRequest → Work
printf '%s' '{"session_id":"<session_id>","subject":"直した題"}' | agents-daemon work set   # WorkSetRequest → Work
```

- 作業の記録 (`work/<session_id>.json`) は hook が書く: 最初の prompt の 1 行目が題 (origin prompt)、Stop ごとの最後の
  応答の 1 行目が要約、turns、始まりと終わり。model が Task 系ツールを打たなくても、prompt を打ったセッションは依存図に
  作業のノード (`sid:<session_id>`) で載り、終了しても 7 日残る
- `subject` を書くと出どころが human になり、以後の hook と companion は書き換えない (アプリの「題を直す」が使う)。
  `inferred` は companion (mod) が会話から推定した題で、人が直していなければアプリはこちらを題にし、「会話から自動で
  付けた題 · 直す」の chip (押すと直せる) を添える

### 同じリポジトリで動くほかのセッションを読む

```sh
printf '%s' '{"session_id":"<自分の session_id>","cwd":"<自分の cwd>"}' | agents-daemon peers   # PeersRequest → RepoPeerList
```

- 載るのは daemon が見ている rex の pane のセッションだけで、worktree のセッションも元のリポジトリに数える
- mod がファイルを触る tool と Bash の結果のたびに読み、まだ伝えていないセッションの名前、状態、題、cwd、branch を
  その結果で model に伝える。同じセッションを伝えるのは 1 回で、compact の後は伝え直す。1 つの結果に添える知らせは
  1 つだけで、パーキングのメモを添えた結果では伝えず、次の結果へ回す
- 伝えたセッションの ID は `logs --events` の `mod.peers` に残る

### 渡した先の様子を読む

```sh
printf '%s' '{}' | agents-daemon handoffs   # HandoffsRequest → HandoffList
```

- 呼んだセッションが `spawn` か `park hand` で起こした・渡した先を、その先が起こした先まで含めて返す。
  別のリポジトリへ渡した先も載り、渡していないセッションは載らない
- 1 件ごとに、題、状態、cwd と branch、出した PR、置いた open のメモ、渡した経路 (`via`) と段数 (`depth`) が付く
- 状態の `exited` は終了、`unknown` は daemon がまだ見ていない (起こした直後、daemon が動いていない)
- `returned` が true の先は、呼んだセッションへ `park hand` でメモを渡し返している。同じ作業を渡し合っていないかを確かめる
- 起こした側は `spawn` と `park hand` を打った Bash の環境の `CLAUDE_CODE_SESSION_ID` から記録する (`lineage/`)。
  依存図のアプリから起こしたセッションは、どのセッションの渡した先にもならない。`SendMessage` と `tell` は記録しない
- 終了した先は、台帳から消えるまで (終了から 7 日) 載る。ほかのセッションの渡した先は `session_id` を書いて読む

### `--json`

root のグローバルオプション。付けると、人が読む形の代わりに JSON を 1 つ stdout に出す。
元から JSON を出す `deps`、`peers`、`handoffs`、`park`、`edge`、`task`、`work`、`spawn` は付けても変わらない。
stdout を Claude Code や mod が読む hook 用のコマンド (`statusline`、`ingest-statusline`、`ingest-task`、`ingest-work`、`event-log`) と、
子プロセスの出力を流すだけの `update` は対応しない。付けると、文字の出力を JSON と思い込んで読む事故を避けるため
error で止まる。flag の組み合わせで JSON にできないもの (`daemon --foreground`、
`dream harvest --detach`) も同じ。

| コマンド | JSON の中身 |
| -------- | ----------- |
| `doctor` | 節ごとの診断 |
| `status` | 稼働状況、snapshot、ログの末尾 |
| `logs` | ログのパスと末尾の行 (`lines`) |
| `stop` | 止めた daemon (`was_running`、`pid`) |
| `daemon --ensure` | 何をしたか (`action`: `started` / `already_running` / `outside_rex`) |
| `dream harvest` / `mine` / `stage` | `--verbose` と同じ処理のサマリ |
| `dream adopt` | 候補と作業ブランチ、branch を作ったか |
| `dream forget` | 消した (dry-run なら消すはずだった) パス |
| `dream policy` | config.json の `dream.policy` が指す規約のファイルを連結したもの (`--json` が無くても JSON) |
| `version` | 建てた元の plugin の version |

```sh
agents-daemon --json doctor | jq '.premises.findings'   # rex の前提の点検だけを取り出す
agents-daemon --json status | jq '.snapshot.panes'      # 監視中の pane
```

### 診断

```sh
agents-daemon doctor                         # 前提条件の診断
agents-daemon status                         # 稼働状況と監視中の pane
agents-daemon logs -n 80                     # 起動と終了、掃除、辺の結びつけ、エラー
```

`doctor` は rex の server への到達性と、Claude pane の一覧 (`session_id` が引けなければ `(なし)`、transcript の末尾、
block の高さ) を出す。
peer messaging と dream の規約 (config.json の `dream.policy` が読めるか) も出す。
rex の block の外では exit 1 で止まる (確かめ方は `agents-daemon:setup` skill の 2 段目)。
「rex の前提」の節に `⚠` が出たら、rex のバージョンで daemon が読む欄が変わった疑いがある。daemon 側の追従が要るので
issue にする。

## 設定

`${XDG_CONFIG_HOME:-~/.config}/agents-daemon/config.json` は dream だけが読み、使うキーは `dream.policy` だけになる。
最上位のほかのキーは無視し、`dream` の下の未知のキーはエラーにする。
形と、キーが無い・規約を読めないときの挙動は dream skill の [policy.md](../../dream/references/policy.md) にある。

利用者が settings の `env` に置く環境変数は [README の「設定」](../../../README.md#設定) にある。

### 置き場を決める環境変数

どれも無ければ既定の置き場を使う。

- `CLAUDE_CONFIG_DIR`: Claude Code の設定ディレクトリ。無ければ `~/.claude`
- `XDG_CONFIG_HOME` / `XDG_STATE_HOME` / `XDG_CACHE_HOME`: 設定・state・バイナリの置き場。`HOME` は既定の起点。
  絶対パスでない値 (相対、空白だけ) は無いものとして扱い、`HOME` も絶対パスでなければ置き場を決められずに失敗する
- `REX_BIN_PATH`: spawn した session の包みが実行する rex のバイナリ。無ければ PATH と rex の既定の置き場から探す

### Claude Code と rex が渡す環境変数

利用者は置かない。

- `REX_SERVER`: rex の control API の socket (`unix://` の URL)。無ければ `~/Library/Application Support/rex/server.sock`
- `REX_BLOCK`: rex が端末に入れる自分の block。rex の中かの判定と `spawn` の足し先の既定に使う。Go のコードで読むのは
  `rexplace` だけで、ほかに spawn の包みの sh が読む。block の中かの確かめ方は `agents-daemon:setup` skill の 2 段目にある
- `CLAUDE_CODE_SESSION_ID`: `edge` と `scripts/get-session-id.sh` が自分のセッションを指す
- `CLAUDE_CODE_MESSAGING_SOCKET` / `CLAUDE_CODE_TMPDIR`: `doctor` が peer messaging の socket を点検する
- `COLUMNS`: `statusline` の幅
- `AGENTS_DAEMON_SHARED_REX_SESSION`: 共有の rex session にタブとして起きた印。タブの包みが置き、SessionStart hook と
  タブの名前を付け直す mod が読む

### Claude Code の設定ディレクトリから読むもの

`CLAUDE_CONFIG_DIR` (無ければ `~/.claude`) の配下を、Claude Code が書いた形のまま読む。書き換えるのは auto memory を消す
`dream forget` だけ。dream が読む置き場は dream skill の [cli.md](../../dream/references/cli.md) の各 Flags にある。

| パス | 読み手 | 読むもの |
| ---- | ------ | -------- |
| `settings.json` | `spawn`、`park hand` | `env.CLAUDE_CODE_SUBAGENT_MODEL` だけ |
| `sessions/` | daemon、`doctor`、`statusline` | セッションの登録簿 (pid、session id、名前) |
| `projects/` | `doctor`、`tell` | transcript |
| `plugins/installed_plugins.json` | `update` | plugin の install 先 |

## 依存図のアプリ (agent-tasks)

SessionStart hook が plugin のソースから建てて、`~/Applications/agent-tasks.app` に置く。
macOS 以外の環境と、Go toolchain か Xcode Command Line Tools が欠けた Mac では、建てずに `build.log` に 1 行残す。
アプリがまだ建っていない最初のセッションでは開かず、次のセッションから開く。新しいバージョンへの入れ替わりは
[plugin の更新後に daemon を入れ替える](#plugin-の更新後に-daemon-を入れ替える) にある。

- アプリはバイナリのサブコマンドを呼ぶだけで、状態はバイナリが持つ。数秒おきに `deps` を読み直し、操作は stdin の JSON で
  渡す。ログに添える操作主体は `app`
- 生きているセッションへの指示と依頼は、`tell` が pane の入力欄に文面を入力し、Enter を送って届ける。
  利用者の答えを待つ prompt が開いている pane、上限の画面が出ている pane、入力欄に書きかけの文がある pane には送らず、
  理由を文面の下に出す
- メモやタスクを新しいセッションへ渡すときは、rex の session を新しく作り、その中で Claude Code を起動する
- 単体ビューの端末のアイコンのボタンは、`focus` でそのセッションの pane の居る window を Rex.app に表示し、Rex.app を手前に
  出す。PR のノードでは、その PR を作ったセッションが生きていればその pane を開く。Rex.app の Settings で Remote Control を
  有効にしておく (無効だと Rex.app が断る)
- 英字のキーの長押しは、アクセント記号の候補ではなく文字の繰り返しになる。候補を出したいときは
  `defaults write com.github.usadamasa.agents-daemon.agent-tasks ApplePressAndHoldEnabled -bool true` で戻す

## 既知の制約

- 起こし方によっては `stop` の SIGTERM が届かない。SessionStart hook から起動された
  デーモンには届く (実測)。一方、エージェントセッションの Bash ツールがバックグラウンド
  ジョブとして起こしたデーモンへは `operation not permitted` で弾かれる。デーモン側の
  シグナル処理・PID ファイルの後始末・終了ログはいずれも正常なので、落ちているのは
  送信側だけ。弾かれたら通常のターミナルから実行するか、Claude の pane が
  30 分間 0 件のときの自己終了に任せる。
- plugin を有効にしていない環境では動かない。hook が配線されないため、デーモンが起きない。
- SessionStart hook は、daemon のバイナリを plugin の版の GitHub Release から取り、plugin と一緒に配る
  `release-binaries.sha256` と sha256 が合うときだけ使う。Release がまだ無い、network に出られない、sha256 が
  合わないときは `go build` で用意する (`$STATE/logs/build.log` に理由が 1 行残る)。
  そのとき `go` が PATH に無ければ `build.log` に ERROR を残し、デーモンは起きない。
  go が古いだけなら toolchain を取りに行く。取得にも失敗したときは「build の失敗から建て直す」。
- rex が要る。rex の server に到達できないときデーモンは起動せず、rex の block の外のセッションの
  SessionStart では起こさない。Ghostty 単体では pane を列挙する手段も文面を打つ手段も無い。
- 利用上限で止まったセッションの再開は Claude Code 本体の auto-continue に任せる。daemon は再開させない。
- block とセッションの対応は `context/<sid>.json` の `multiplexer` (statusline が継いだ環境の rex の block を書く) で引く。
  `tell` と `focus` はこの記録だけで宛先の pane を決めるので、statusline の配線が要る。daemon は、記録の無い pane を
  rex の前景の pid で Claude Code の登録簿 (`~/.claude/sessions/<pid>.json`) から補う (`doctor` の pane 一覧の
  `registry`)。claude を wrapper の shell から起動すると pid が合わず、補えない。
- SessionStart から statusline の初回描画までの数秒は対応が無い。sidecar は statusline が書くため。
  daemon は tick ごとに引き直すので、その後の tick から見える。
- pane の中で tmux が動いていると `tell` の文面が入力行へ届かない。agent teams
  (`tmux -L claude-swarm-*`) を開いたセッションの pane に `send-text` すると、
  文字列は tmux 側でフォーカスを持つペイン (teammate 一覧など) に吸われ、Claude の
  入力行は空のままになる (実測)。
- rex は常に可視領域だけを読む。scrollback を読む手段が無い。
- rex の状態は Claude Code の OSC 7501 の報告に頼る。どの状況でどの値が来るかは公式ドキュメントに無く、
  Claude Code のバージョンで変わりうる。
- `tell` が prompt を理由に送らないのは、`blocked` の kind が `permission` / `question` / `auth` のときだけ。
  kind の無い `blocked` (Session paused などの dialog) は、画面に入力欄が見えていれば送る。
- rex 側の制約 (可視領域だけ) が今のバージョンでも残っているかは、
  `agents-daemon:peer-sessions` skill の `references/rex.md` の「使い方・不具合・新機能の情報源」で
  docs と feedback を引いて確かめる。
