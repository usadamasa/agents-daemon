# agents-daemon のコマンド・設定・制約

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
agents-daemon inspect --pane <block id>        # 生きた block の画面と transcript の末尾を分類する (送信はしない)
agents-daemon simulate [--send]                # 使い捨て pane を作り、上限の判定から送信までを end-to-end で確かめる
agents-daemon stop                             # SIGTERM を送って停止
agents-daemon update                           # plugin を更新し、daemon を建て直す (下の「plugin の更新後に daemon を入れ替える」)
agents-daemon version                          # 建てた元の plugin の version
COLUMNS=200 agents-daemon statusline < in.json # statusline を描画し、state file も書く (statusLine.command が呼ぶ)
agents-daemon ingest-statusline < in.json      # statusline の stdin から state file だけを書く (自前の statusline が呼ぶ)
agents-daemon dream harvest --incremental      # 直近の transcript を集める (Stop hook が --detach 付きで呼ぶ)
agents-daemon dream mine|stage|adopt|forget    # 記憶階層の consolidation の実行系 (agents-daemon:dream skill)
agents-daemon dream policy                     # config.json の dream.policy が指す規約のファイルを読み、合わせた結果を JSON で出す
agents-daemon prune-worktrees [--dry-run]      # 放置された Claude Code の worktree を回収する (SessionStart hook が --hook 付きで呼ぶ)
agents-daemon edge add|rm|list                 # セッションをまたぐ作業の依存を書く・消す・一覧する (下の「セッションをまたぐ辺を書く」)
agents-daemon park list|set                    # パーキングのメモを一覧する・書き換える (stdin の JSON で受ける)
agents-daemon park hand < request.json         # メモを取って渡し、届かなければ戻す (アプリが呼ぶ)
agents-daemon spawn < request.json             # 本文を最初のターンにした Claude Code を repo を cwd にして rex に起こす (アプリと peer-sessions skill が呼ぶ)。足し先の既定は起こす側の block の居る session のタブ、rex の block の外なら新しい session
agents-daemon tell < request.json              # 生きているセッションの入力欄に文面を打つ (アプリが呼ぶ)
agents-daemon focus < request.json             # 生きているセッションの pane の居る window を Rex.app に表示させる (アプリが呼ぶ。Rex.app の Remote Control が要る)
agents-daemon desktop list|resume              # Desktop で始めたセッションを rex で続ける (下の「Desktop のセッションを rex で続ける」)
```

アプリと mod が呼ぶコマンドは、入力を stdin の JSON で受ける。対象は `deps`、`park`、`edge add` / `rm`、
`task dismiss`、`work set` / `get`、`spawn`、`tell`、`focus`、`event-log` になる。
形は `internal/protocol/protocol.schema.json` が持つ。

### `--dry-run`

検知も判定も本番と同じ経路で行い、**pane への送信とラベル更新と、起こした session の後片付けだけをしない**。
「本来なら何を送っていたか」「どの session を閉じていたか」がログに残る。

稼働中のセッションへ誤ってプロンプトを打ち込む事故は取り返しがつかないため、
送信経路そのものを塞げる状態を用意してある。`--ensure` から detach 起動するときも
このフラグは引き継がれる (引き継がないと `--ensure --dry-run` が実際には送信する
デーモンを生む、という最も危険な取り違えになる)。

SessionStart hook は `--dry-run` **なし**で配線してある。検知の挙動を疑ったときや、
設定を変えて様子を見たいときに、手動で `--foreground --dry-run` を回す使い方を想定している。

### plugin の更新後に daemon を入れ替える

`claude plugin update` はバイナリを建て直さない。建て直すのは次の SessionStart hook で、
それまで動いている daemon は古い版のまま。セッションを開き直さずに plugin の更新から入れ替えまでを済ませるには、
`update` を打つ。

```sh
~/.cache/agents-daemon/bin/agents-daemon update
```

`claude plugin marketplace update`、`claude plugin update` を走らせ、更新した版でバイナリを建て直す。
段が失敗したら後の段は走らせない。動いている daemon は差し替えを次の tick で検知して自分で入れ替わる。
依存図のアプリ (`~/Applications/agent-tasks.app`) も続けて建て直す。開いているアプリは数秒のうちにヘッダーへ
緑のボタン「↻ Update <バージョン>」を出し、押すと窓の位置と大きさ、選んでいたもの、打ちかけの指示と補足、完了の表示、
repo の絞り込み、スクロール位置を引き継いで新しいバージョンに入れ替わる。
開いている窓のバージョンは窓の title (`agent-tasks <バージョン>`) とアプリのメニューの About に出る。
`agents-daemon version` が plugin の版を出し、`logs` に「実行ファイルが更新されたため入れ替わります」が出れば
済んでいる。Claude Code の sandbox は `~/.claude/plugins` と `~/.cache/agents-daemon` に書けないので、
利用者が `!` で打つ。

起動中のセッションは、起動したときの版の hook と mod を使い続ける。hook (タスクの記録など) は新しいバイナリへ
そのまま渡すので止まらない。mod は古い版の形の JSON を送り、新しいバイナリの schema に合わなければ弾かれる。
mod の失敗が出たセッションは開き直す。開き直す手順は `agents-daemon:restarting-session` skill にある。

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

### 放置された worktree を回収する

普段は SessionStart hook が `prune-worktrees --hook` で、今開いたリポジトリの `.claude/worktrees/` 配下を回収する
(回収したときだけ systemMessage が出る)。今すぐ回収したい、しきい値を変えたい、未コミットの変更ごと消したいときは
リポジトリの中で直に叩く。

```sh
~/.cache/agents-daemon/bin/agents-daemon prune-worktrees --dry-run          # 対象を表示するだけ
~/.cache/agents-daemon/bin/agents-daemon prune-worktrees                    # 7 日以上触っていないものを回収
~/.cache/agents-daemon/bin/agents-daemon prune-worktrees --min-age-days 0   # 作りたてでも回収
~/.cache/agents-daemon/bin/agents-daemon prune-worktrees --force            # 未コミットの変更や届かない HEAD があっても回収
```

回収するのは、lock が無いか foreground セッションの lock の PID が不在で、最終更新 (ルートの mtime・HEAD の
コミット日時・管理 index の mtime の最大) が `--min-age-days` より古く、未コミットの変更が無く、HEAD がどれかの ref から
届くもの。ブランチは残す。detached HEAD でコミットしたままの worktree は、消すとそのコミットを辿れなくなるので残す。
自分が中にいる worktree、人手の lock (理由が `claude <session|agent> <name> (pid N[ start …])` の書式から外れるものを含む)、
subagent の lock (`claude agent`。本体の sweep の担当) には触らない。

Claude Code の sandbox の中で叩くと、`git worktree remove` は main worktree の `.git/worktrees/` と兄弟の worktree
ディレクトリに書く。worktree の中から叩くと cwd の外への書き込みになるので、sandbox の書き込み許可
(`sandbox.filesystem.allowWrite`) にリポジトリの親ディレクトリが入っていないリポジトリでは `operation not permitted`
になる。その場合は利用者が `!` で打つか、main worktree を cwd にして叩く。

### Desktop のセッションを rex で続ける

Claude Code Desktop で始めたセッションは rex の外で動くので、daemon の pane 一覧にも peer の手順にも載らない。
rex の画面で続けたいときは、Desktop で閉じてから rex の新しい session で resume し直す (#130)。同じセッションを
Desktop と rex の 2 つで開くと transcript に両方の発言が混ざるので、Desktop で開いたままのものは開かない。

```sh
! ~/.cache/agents-daemon/bin/agents-daemon desktop list                        # Desktop で開いているセッション
! ~/.cache/agents-daemon/bin/agents-daemon desktop resume --wait 10m <session_id>  # Desktop で閉じるのを待って開く
! ~/.cache/agents-daemon/bin/agents-daemon desktop resume <session_id>         # もう閉じたものを開く
```

- cwd は `--cwd`、Desktop で開いていれば登録簿、閉じていれば transcript (`projects/<project>/<session_id>.jsonl`) から決める。
  閉じたセッションは `desktop list` に出ないので、session ID は Desktop を閉じる前に `list` で控えるか、`--wait` を使う。
- Desktop へ戻すときは、rex で開いたセッションで `/desktop` を打つ。rex で開いている間に `claude --desktop --resume <id>` を
  打つと、CLI 本体が「open in another terminal」で止める。
- process の生存を signal 0 で確かめる。sandbox の中では全部の pid が `operation not permitted` で「開いている」と読めて
  しまうので、`!` で sandbox の外から打つ。
<!-- cc-premise: 2.1.325 desktop Desktop で閉じたセッションは CLI の claude --resume で続きが開き、/desktop で戻せる (#130 で実測) -->

### セッションをまたぐ辺を書く

作業を別のセッションへ渡す側が、渡すときに「何の後か」を書く (#134)。辺の形と参照の書式はこの節が持つ。
どの向きの辺を書くか、after に置くタスクの選び方、peer の成果が PR になったときの付け替えは
`agents-daemon:peer-sessions` skill の「依存の辺を書く」が持つ。
辺は「before が済まないと after を始められない」を表す。結果は JSON で stdout に出る。
渡す操作から両端を自動で決めることはせず、辺の無い生きているセッションへ `SendMessage` で送ると、
その tool の結果で送った model に辺の書き方を伝える (#172)。

アプリと mod が呼ぶコマンド (`deps`、`park`、`edge add` / `rm`、`task dismiss`、`work set` / `get`、`spawn`、`tell`、`focus`、`event-log`) は入力を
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
```

- メモは種類 `kind` (aside / scope / preference) と出自 `origin` を持つ。`placed` は model が park tool で置いたメモ、
  `adopted` は終了したセッションの未完了のタスクをアプリの `Memo` (`park adopt`) で
  移したメモ (種類は scope)
- handed のメモは宛先 `handed_to` (`sid:<session_id>` か、新しく起こしたセッションの `repo:<path>`) を持つ。
  アプリは保持期間 (7 日) の間、`sid:` の宛先をそのセッションのノード (無ければそのセッションのタスクのノード) の
  `Memos received` に、`repo:` の宛先をパーキングロットのその repo の `Handed` の節に出す
- メモを渡すのはアプリの `Task` と `Issue` (`park hand`)。取る (handed)、送る (生きているセッションの
  入力欄に `tell` で打つか、`spawn` で新しいセッションを起こす)、届かなければ戻す (open) を 1 回で行う。文面を
  入力欄に打った後に止まった (Enter を送らなかった) ときは、残った文面が Enter で届くので handed のまま残す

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

### `--json`

root のグローバルオプション。付けると、人が読む形の代わりに JSON を 1 つ stdout に出す。
元から JSON を出す `deps`、`park`、`edge`、`task`、`work`、`spawn` は付けても変わらない。
stdout を Claude Code や mod が読む hook 用のコマンド (`statusline`、`ingest-statusline`、`ingest-task`、`ingest-work`、`ingest-turn-failure`、`ingest-quota-resume`、`event-log`) と、
子プロセスの出力を流すだけの `update` は対応しない。付けると、文字の出力を JSON と思い込んで読む事故を避けるため
error で止まる。flag の組み合わせで JSON にできないもの (`daemon --foreground`、`prune-worktrees --hook`、
`dream harvest --detach`) も同じ。

| コマンド | JSON の中身 |
| -------- | ----------- |
| `doctor` | 節ごとの診断 |
| `status` | 稼働状況、snapshot、ログの末尾 |
| `logs` | ログのパスと末尾の行 (`lines`) |
| `inspect` | transcript の末尾 (`transcript`) とその判定 (`kind`)、daemon の扱い (`plan`: `wait` / `weekly-far` / `stale-turn` / `hard-cap` / `none`)、起床時刻と出所 (`wake`)、record、画面の通知欄の判定 (`hint`) と走査した行 |
| `simulate` | 作った pane、観測した agent、各 Tick の outcome と送るはずだったもの (`ticks`)、後始末 |
| `stop` | 止めた daemon (`was_running`、`pid`) |
| `daemon --ensure` | 何をしたか (`action`: `started` / `already_running` / `outside_rex`) |
| `prune-worktrees` | worktree ごとの判定 (`removed` / `would_remove` / `kept` と理由) |
| `dream harvest` / `mine` / `stage` | `--verbose` と同じ処理のサマリ |
| `dream adopt` | 候補と作業ブランチ、branch を作ったか |
| `dream forget` | 消した (dry-run なら消すはずだった) パス |
| `dream policy` | config.json の `dream.policy` が指す規約のファイルを連結したもの (`--json` が無くても JSON) |
| `version` | 建てた元の plugin の version |

```sh
agents-daemon --json doctor | jq '.premises.findings'   # rex の前提の点検だけを取り出す
agents-daemon --json status | jq '.snapshot.panes'      # 監視中の pane
agents-daemon --json inspect --pane <block id> | jq '{kind, plan, hint, entry: .transcript.last_entry.error, wake: .wake.wake_at}'
```

### 診断

```sh
agents-daemon doctor                         # 前提条件の診断
agents-daemon status                         # 稼働状況と監視中の pane
agents-daemon logs -n 80                     # 上限の検知、再開の送信、エラー
agents-daemon daemon --foreground --dry-run  # 送信せずに検知だけを流して様子を見る
```

`doctor` は rex の server への到達性と、Claude pane の一覧 (`session_id` が引けなければ `(なし)`、block の高さ) を出す。
peer messaging と dream の規約 (config.json の `dream.policy` が読めるか) も出す。
rex の block の外では exit 1 で止まる (確かめ方は `agents-daemon:setup` skill の 2 段目)。
「rex の前提」の節に `⚠` が出たら、rex の版で daemon が読む欄が変わった疑いがある。daemon 側の追従が要るので
issue にする。

## 設定

`${XDG_CONFIG_HOME:-~/.config}/agents-daemon/config.json`。ファイルが無ければ全て既定値。
不正な値はそのキーだけ既定値に落ちる (タイプミス 1 つで監視が丸ごと止まらないようにするため)。
時間のキー (秒・分・ミリ秒) は 10 年を超える値も既定値に落ちる。
デーモンは毎 tick 読み直すので、編集は数秒で反映される。再起動は要らない。

| キー | 既定 | 意味 |
| ---- | ---- | ---- |
| `enabled` | `true` | 全体スイッチ |
| `pollIntervalSeconds` | `5` | 各 pane を見る間隔 |
| `marginSeconds` | `60` | 解除時刻に足す余裕 |
| `maxRetries` | `5` | クールダウンに入るまでの再開試行回数 |
| `retryMessage` | `Continue where you left off.` | 再開時に送る文面 |
| `readLines` | `25` | 待機明けに画面を読む行数 (可視領域の末尾から) |
| `detectionTailLines` | `15` | 通知欄の判定に使う末尾行数 |
| `handleTransient` | `true` | 一時的なサーバーエラーも扱う |
| `transientWaitSeconds` | `60` | 一時エラーのバックオフ基準 |
| `transientMaxWaitSeconds` | `300` | バックオフの上限 |
| `dismissMenu` | `true` | 送信前に Escape を送る |
| `menuDismissDelayMs` | `300` | Escape の後の待ち |
| `submitDelayMs` | `400` | テキストと Enter の間の待ち |
| `idleShutdownMinutes` | `30` | Claude pane が 0 のまま続いたら自己終了する |
| `deferToNativeAutoContinue` | `true` | ネイティブの auto-continue が再開を予約している間は手を出さない |

dream が読む `dream.policy` は、daemon の設定と違って既定値に落ちない。キーが無ければ dream のコマンドは規約なしで動き、
キーがあるのに規約が読めなければ dream のコマンドがエラーで止まる。dream skill は `skillGuides` が空なら進まない。
形と挙動は [README の「利用者の設定」](../../../README.md#利用者の設定) にある。

### 送る文面

`retryMessage` で変える。上限の検知語 (`limit` / `rate` 等) を含めてはいけない。
送った文面が画面に残り、daemon がそれを上限と読み違える。

上限かどうかは画面ではなく transcript の末尾の entry で決めるので、画面に残った文面で待機に入ることは無い。
ただし待機明けに通知欄 (Enter 待ち、auto-continue の予約) を読むので、その 2 行の形は避ける。
入力欄にエコーされた文面を通知欄と読む値は、daemon が既定値に落とす。

## 既知の制約

- **起こし方によっては `stop` の SIGTERM が届かない。** SessionStart hook から起動された
  デーモンには届く (実測)。一方、エージェントセッションの Bash ツールがバックグラウンド
  ジョブとして起こしたデーモンへは `operation not permitted` で弾かれる。デーモン側の
  シグナル処理・PID ファイルの後始末・終了ログはいずれも正常なので、落ちているのは
  送信側だけ。弾かれたら通常のターミナルから実行するか、`idleShutdownMinutes` による
  自己終了に任せる。
- **plugin を有効にしていない環境では動かない。** hook が配線されないため、デーモンが起きない。
  config.json だけ置いても何も起きない。
- **Go が無いとバイナリが建たない。** SessionStart hook は `go build` でバイナリを用意する。
  `go` が PATH に無ければ `$STATE/logs/build.log` に ERROR を残し、デーモンは起きない。
  go が古いだけなら toolchain を取りに行く。取得にも失敗したときは「build の失敗から建て直す」。
- **rex が要る。** rex の server に到達できないときデーモンは起動せず、rex の block の外のセッションの
  SessionStart では起こさない。Ghostty 単体では pane へキーを送る手段が無いため、この機能は成立しない。
- **session_id が引けない pane は上限を判定しない。** block とセッションの対応は `context/<sid>.json` の
  `multiplexer` (statusline が継いだ環境の rex の block を書く) で引き、無ければ rex の前景の pid で Claude Code の
  登録簿 (`~/.claude/sessions/<pid>.json`) から補う。どちらも引けなければ transcript を読めないので手を出さない
  (`doctor` の pane 一覧に `⚠`、status.json に `detect_reason`)。claude を wrapper の shell から起動すると
  pid が合わず、statusline の配線が要る。
- **statusline を切っていても判定は変わらない。** 上限かどうかと解除時刻は transcript の末尾の entry から取る。
  `rate-limits/` の state は daemon が読まない (statusline の配線の確認に `doctor` が出すだけ)。
- **SessionStart から statusline の初回描画までの数秒は対応が無い。** sidecar は statusline が書くため。
  daemon は tick ごとに引き直すので、その後の tick から見える。
- **上限中に開いた新規セッションは、プロンプトを打って弾かれていないと再開しても
  始まらない。** `retryMessage` は「続き」を頼む文面で、何も無いセッションでは
  続きが無い。弾かれたプロンプトがあればそれが会話に残っているので進む。
- **ネイティブの auto-continue が再開を予約している間は何もしない。** 既定ではそちらに任せる
  (`deferToNativeAutoContinue`)。ネイティブが降りた画面から改めて拾う。
- **週の上限は解除が 24 時間以内のときだけ待つ。** それより先なら待たず記録だけ残し (`weekly-cap`)、毎 tick 見直して
  24 時間以内に入った tick で待機に入る。本体の auto-continue が降りる線と同じ。
- **解除から 24 時間より経った上限には送らない。** daemon の起動前や `claude --resume` の前に止まったまま誰も戻っていない
  pane に再開の文面を送らないため (`stale-turn`)。解除時刻の無い一時エラーは entry の時刻で見る。
- **spend limit / usage credit では待機に入らない。** 待っても解除されないため。
  `/usage-credits` での引き上げは人間の操作なので、このツールは何もしない。
- **Fable の週次上限でも待機に入らない。** 5 時間ウィンドウの解除では解けず、続きを別モデルにするか
  使用クレジットで続けるかは利用者が選ぶため。上限のダイアログには何も送らない。
- **pane の中で tmux が動いていると送信が入力行へ届かない。** agent teams
  (`tmux -L claude-swarm-*`) を開いたセッションの pane に `send-text` すると、
  文字列は tmux 側でフォーカスを持つペイン (teammate 一覧など) に吸われ、Claude の
  入力行は空のままになる (実測)。この形の pane には再開が届かない。
- **rex は常に可視領域だけを読む。** scrollback を読む手段が無い。画面を読むのは待機明けに送るキーを選ぶ
  通知欄 (prompt のすぐ上の 2 行) だけなので、block の高さで検知が変わることは無い。
- **待機中のラベルは出ない。** 表示に使える `block rename` は利用者が付けた label を潰すため。
  待機の状況は `agents-daemon status` で見る。
- **rex の状態は Claude Code の OSC 7501 の報告に頼る。** どの状況でどの値が来るかは公式ドキュメントに無く、
  Claude Code の版で変わりうる。
- **kind の無い `blocked` (Session paused などの dialog) が開いた pane にも再開を送る。** 送らないのは kind が
  `permission` / `question` / `auth` のときだけ。上限到達時の record が kind 無しの `blocked` で来るかを
  実測していないため、全部の `blocked` を止めると上限からの再開そのものが止まりかねない (#77)。
  上限を踏んだときの record は daemon.log の「待機に入りました」の行に `agent_status=… kind=… msg="…"` で残る。
- rex 側の制約 (可視領域だけ、ラベルが出ない) が今の版でも残っているかは、
  `agents-daemon:peer-sessions` skill の `references/rex.md` の「使い方・不具合・新機能の情報源」で
  docs と feedback を引いて確かめる。
