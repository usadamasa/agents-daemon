# AGENTS.md

Claude Code のセッション群のそばに常駐し、セッションの中からはできないことを背後で担うデーモンの Claude Code plugin。
担うのはセッションを跨いだ状態の集約、時間で動く掃除、多重化ツール rex への操作。
Go のデーモンと、それを配線する hook・skill を持つ。役割の区分と「本体ができることは本体に任せる」境界は
README の「役割」が持つ。機能を足す・外す判断はそこに照らす。

この plugin の利用者は usadamasa 本人だけ。不特定多数の利用者の手元環境 (Go のバージョン、`GOTOOLCHAIN` の設定など) との
互換は考慮しない。

## レイアウト

`cmd/` は `internal/` の本体を組み立てる層で、この上下は崩さない。`internal/` のパッケージは、`internal/` の中の
非テストの呼び手が 1 つならその呼び手の下に入れ子にする。呼び手が `cmd/` の cli だけなら `internal/` 直下に置く。
複数の読み手がいる書式は、書き手の下に読み書きを置く (`internal/dream/harvest/record`)。
パッケージは依存のクラスタから読み直した家族 (handoff、runtime、dream、statusline) か、どの家族からも
使われる共有層のどれかに属し、`.go-arch-lint.yml` の component がその境界を守る (#300)。runtime の家族は
`internal/runtime/` の下に集め、ほかの家族と共有層は `internal/` 直下に並ぶ。新しいパッケージは
どの家族か共有層かを決めて component の `in` に足さないと、`task lint` の `analyze-arch-lint` が uncovered で落ちる。

| パス | 中身 |
| ---- | ---- |
| `.claude-plugin/plugin.json` | plugin manifest。version の実体はここ 1 箇所 |
| `hooks/hooks.json` | hook の配線と mod の読み込み |
| `hooks/*.sh`, `hooks/lib/` | SessionStart・Stop・PostToolUse の hook。stdin をバイナリへ渡すか、環境変数を見て固定の案内を出すだけ |
| `hooks/*.ts`, `hooks/*.tsx` | mod (park の tool、メモと辺と同じ repo のセッションの通知、作業の題の推定、タブの名前の追従、Task 系ツールの配置、アプリを開く command)。入口は `hooks/register.ts` |
| `hooks/protocol.ts` | 実行時に要る schema (park の tool の inputSchema)。`task protocol:generate` が生成する |
| `types/index.d.ts` | mod が `$.state` に置く値の型と、生成の印の間に schema から生成した JSON の型 |
| `skills/` | plugin が配る利用者向けの skill |
| `cmd/agents-daemon/` | main と root の登録。コマンドの組み立ては `cmd/agents-daemon/internal/<family>cli` |
| `internal/` | daemon の本体。各パッケージの責務は package doc、家族の境界は `.go-arch-lint.yml` |
| `internal/protocol/protocol.schema.json` | mod とバイナリが受け渡す JSON の形の定義。Go の型 (`types.go`) の生成元 |
| `docs/state-files.md` | 出力されるファイルの、書く主体と消す主体の索引 |
| `release-binaries.sha256` | Release に載せる daemon のバイナリの sha256。手元の hook が、取った物と照合する (「Release のバイナリ」節) |
| `tools/` | 保守用の Go の道具。daemon のバイナリにも plugin にも入れない |
| `tests/` | hook と script の bats テスト |
| `ci/mod-types/` | `task typecheck` が使う mod の型の写し (`task mod-types:sync`) |
| `models/README.md`、`models/conformance*.md` | モデルの性質と、それを実装で担保するテストの対応。担保がまだ無い性質は `conformance_todo.md` に置く。直す手順は `maintaining-model-conformance` skill |
| `models/handoff/`、`models/work/` | メモの受け渡しとセッションの作業の記録の TLA+ のモデル (`task model-check`) |
| `models/refstate/` | 外部の参照 (issue / PR) の状態を引いて依存図へ写し、済んだ参照の辺を消す TLA+ のモデル |
| `models/rexlist/` | rex の全列挙と、その途中の session の close の交錯の TLA+ のモデル |
| `models/rexwatch/` | rex の購読で保つ block の cache が、全列挙・Fill・event の交錯の後に rex へ追いつく TLA+ のモデル |
| `models/daemonlife/` | daemon の起動・入れ替わり・`stop`・`--ensure` と lock・PID ファイルの交錯の TLA+ のモデル |
| `models/harvest/` | 並行の dream harvest が同じ日付の記録のファイルを書き直す交錯の TLA+ のモデル |
| `models/logrotate/` | 並行の書き手がログを日付の境目で退避する交錯の TLA+ のモデル |
| `models/buildlock/` | daemon の build の mkdir の lock と stamp の置き換えの交錯の TLA+ のモデル |
| `models/noterepo/` | 依存図の辺の note の `#N` を補う repo を、端点の参照の番号で決める TLA+ のモデル |
| `models/prlink/` | PR からそれを出したセッションへの辺を daemon が導く TLA+ のモデル |
| `models/spawnedclose/` | 起こした rex session を close で畳む手順と、包み・reaper・利用者が同じ session を閉じる交錯の TLA+ のモデル |
| `models/card/` | 記録の更新と保持期間の掃除から依存図のカードの状態を導く TLA+ のモデル |
| `models/lineage/` | 作業を渡す操作と系譜の記録、待ちの辺から、渡し返しと待ちの輪を読む側が見せる TLA+ のモデル |
| `models/reapcount/` | 起こした rex session の block を数えてから閉じる手順と、その間に足されるタブの交錯の TLA+ のモデル |
| `flake.nix` | 開発ツールの devShell |
| `.claude/skills/` | この repo の保守用 skill。plugin には同梱しない |

## 検証

```sh
task test                                   # test:go と test:bats
task test:go                                # go test -race ./... (-trimpath で worktree をまたいで cache を当てる)
task test:bats                              # bats tests/ を CPU の数で並列に回す (BATS_JOBS)
task fuzz                                   # go の fuzz target を 1 つずつ回す (FUZZTIME で時間)
task model-check                            # models/ の TLA+ を TLC で回す (CI は models/ に触れる PR で回す)
task conformance                            # モデルの性質と実装の担保の対応を点検する (task test:go にも入る)
task conformance:todo                       # 担保がまだ無い性質の一覧 (models/conformance_todo.md) を作り直す
task lint                                   # Go の全静的解析 (go vet を含む)。devShell のツールが要る
task vulncheck                              # govulncheck の symbol モード (task lint が呼ぶ)
task typecheck                              # mod の型検査 (tsc)
task protocol:generate                      # schema を変えたら Go の型と mod の型を作り直す
task release-verify                         # 隔離した環境で実データの複製に当てる (手元だけ)
task release:checksums                      # daemon に入る Go を変えたら release-binaries.sha256 を作り直す (:check は確かめるだけ)
task shellcheck                             # hook、script、bats の helper と代役
claude plugin validate --strict .           # plugin manifest と hooks.json
claude plugin validate --strict skills      # skill の frontmatter
claude plugin validate --strict .claude/skills  # 保守用 skill の frontmatter
claude plugin test .                        # mod (hooks/*.test.tsx) のテスト
```

`invariants_test.go` と `fuzz_test.go` は「どの入力でも破ってはいけないこと」を書いた実行できる仕様。
反例が出たらコードを直すか挙動を正当化し、性質を弱めて通さない。

## mod とバイナリの約束

mod が呼ぶコマンドは入力を stdin の JSON で受け、出力を JSON で返す。形は `protocol.schema.json` の `$defs` が
1 箇所で持ち、Go の型と mod の型はどちらも schema から生成する。schema を変えたら `task protocol:generate` を打ち、
食い違いは `go build` と tsc に拾わせる。バイナリは入力を schema で確かめてから読む。
`ParkingItem` と `Edge` は state に書くファイル (`parking/`、`edges/`) の形でもあるので、schema を変えると
書き済みのファイルの読み方も変わる。

バイナリの置き場 (`${XDG_CACHE_HOME:-~/.cache}/agents-daemon/bin/agents-daemon`) は `hooks/lib/daemon-bin.sh`、
`hooks/daemon-bin.ts`、`Taskfile.yml` の `install`、`gui/service.go` が同じ規則で持つ。変えるときは 4 つを揃える。
依存図のアプリ (`gui/`) は `hooks/build-gui.sh` が同じ cache と `~/Applications/agent-tasks.app` に置く
(置き場は `daemon-bin.sh` が持ち、開く側の `hooks/open-app.ts` と `gui/upgrade.go` が同じ規則で `.app` を指す)。

## 文章を書くときの決めごと

- 句読点は全角の「。」「、」を使う。半角の「｡」「､」は使わない (md、コメント、ログとエラーの文面のどれも)。
- 実装のパッケージは `internal/` からのパスではなくパッケージ名で指す (`detect`、`rex/blockstate`)。名前だけで
  一意に決まらないものは親を 1 つ添える (`tasklog/record`、`deps/graph`)。ファイル名まで要るときはパッケージからの相対
  (`detect/turn_test.go`)。パスを書くのはこのファイルと `.go-arch-lint.yml` とコマンド
  (`go run ./cmd/agents-daemon`) だけ。

## hook を書くときの決めごと

- hook の stdout は Claude Code が読む。SessionStart の stdout は会話の context へ入るので、ログは stderr へ出す。
- SessionStart は 5 秒以内に返す。`go build` のような重い処理は `nohup ... </dev/null >>log 2>&1 &` で detach する。
- hook は `${CLAUDE_PLUGIN_ROOT}` に頼らず、自分の位置 (`$(dirname "$0")`) から plugin root を解決する。
  hooks.json では `"\"${CLAUDE_PLUGIN_ROOT}/hooks/...\""` と引用符で囲む (validate が未引用を警告する)。
- データを読む・加工する処理 (JSON) はバイナリのサブコマンドに持たせ、hook や statusline は stdin を渡すだけにする
  (`ingest-statusline`)。bash 3.2 と jq で timestamp や大きなファイルを扱わない。
- hook から多重化ツールを叩かない。hook は Claude Code の PATH を継承し、非対話で起動されたセッションでは
  homebrew のパスが載らない。多重化ツールへの操作は daemon に持たせる。
- Stop hook で transcript のターンの最後の応答を読まない。transcript は非同期に書かれ、Stop の時点では
  最後の応答を含まないことがある (Claude Code の hooks のドキュメント)。

## skill を書くときの決めごと

- script は `"${CLAUDE_PLUGIN_ROOT}/scripts/..."` と書く。置換されるのは Claude が読む本文だけで、
  Bash の環境変数としては export されない。frontmatter で置換されるかは確かめていないので、
  `allowed-tools` にパスを書かない。
- skill 間の参照とスラッシュコマンドは名前空間付きで書く (`agents-daemon:setup`、
  `/agents-daemon:setup`)。bare 名は `~/.claude/skills/` に残った旧コピーへ当たる。
- skill 内の references は相対リンクで書き、読む手順は `Read` で書く。
- この repo を保守する手順 (利用者の運用ではなく maintainer だけが使うもの) の skill は `.claude/skills/` に置き、
  plugin の `skills/` には入れない。`skills/` に置くと install した全セッションに description が載り、
  validate と tagpr のリリースにも乗る。名前には作業の性質 (追従、changelog など) を入れる。
  frontmatter は `claude plugin validate --strict .claude/skills` で確かめる。

## Claude Code の挙動を書くときの決めごと

- 画面の文言、hook の発火条件、statusline の field、OSC のように Claude Code の版で変わりうる挙動を docs・コメント・
  fixture に書くときは、その前提を述べた箇所に marker を 1 行置く。形は `cc-premise: <version> <topic> [メモ]`
  (Go と sh はコメント、md は `<!-- -->`)。`<version>` は最後に確かめた Claude Code の版、`<topic>` は
  `.claude/skills/catching-up-with-claude-code-changelog/SKILL.md` の topic 一覧のどれか。
  skill がこの marker を grep して、更新後に見直す箇所の一覧にする。確かめ直したら `<version>` を上げる。
- rex の版で変わりうる挙動 (`program_status` の record の中身、CLI の引数と exit code、control API の method と error) も同じ形で
  `rex-premise: <version> <topic> [メモ]` を置く。`<version>` は Mac の app の版 (`1.0.0`、1.0 より前は `preview.30`。Server & CLI の版ではない)、`<topic>` は
  `program_status`、`cli`、`api` のどれか。rex を上げたら `.claude/skills/catching-up-with-rex-changelog/SKILL.md` の手順で
  一覧し、changelog (superlogical MCP の `read_changelog`) と実機の応答に突き合わせる。

## state を書くときの決めごと

- ランタイム状態は `~/.claude/` に置かず XDG (`internal/apppath`) に置く。環境から埋める入口は `apppath.FromEnv` だけ。
  読むだけの Claude Code の設定ディレクトリは `apppath.ClaudeConfigDir` で決める。
- 書くファイルを足すときは、同じ PR で消す仕組みと `docs/state-files.md` の行を足す。中身と書く時機は実体のパッケージの doc に書く。
- 削除は daemon 自身が mtime で行う (`internal/runtime/daemon/housekeeping.go`)。保持期間は定数にし、根拠をコメントに書く。
- 旧バージョンが書いた state と消した設定キーへの後方互換は取らない。利用者は作者だけで、残り物は手で消せる。
  機能を消すときは、読み書き・掃除 (prune)・設定キーから名前ごと消し、残り物の消し方を PR 本文に 1 行書く。
  旧バージョンが書いたものを消すだけの枝は残さない。update の直後に旧バージョンの plugin のまま動くセッションが
  新しいバイナリと共存する状態 (`hooks/lib/daemon-bin.sh`) は、この対象外。

## PR を作るときの決めごと

- 本文に、閉じる issue を `Closes #N` で 1 行ずつ書く。pr-labels workflow が issue の種類と area のラベルを PR へ写し、
  release note の category になる。
- issue を閉じない PR は、`gh pr create --label` で種類と area のラベルを付けて作る。選び方は `github-ops:labeling-github-issues` skill、
  area の表は `triaging-issues` skill。
- マージは merge commit で行う (`gh pr merge --merge`)。

## リリース

tagpr (`.tagpr`、`.github/workflows/tagpr.yaml`) がリリース PR を作る。`version` は手で上げない。
tag に **`v` を付けない。** `v2026.0926.0` は Go module が major 2026 の semver と解釈して拒否する。

### Release のバイナリ

tagpr がタグを打つと、tagpr workflow の release-assets job が daemon を OS と CPU ごとに作り、draft の Release へ載せてから公開する
(usadamasa/gh-manage の `release-go-binaries` action)。利用者の手元では `hooks/build-daemon.sh` が plugin の版の Release から取り、
plugin と一緒に配る `release-binaries.sha256` と sha256 が合うときだけ使う。合わなければ go でビルドする。
依存図のアプリ (`gui/`) は cgo を使うので Release に載せず、今までどおり手元で建てる。

daemon に入る Go のソース、`go.mod`、`go.sum` を変えたら、同じ PR で `task release:checksums` を実行して
`release-binaries.sha256` を更新する。CI の release-binaries job が同じ action で作り直して突き合わせる。
ビルドは同じ commit から同じ byte 列になるように組んであり、引数は `scripts/release-checksums.sh` と action の `build.sh` で揃える。
そのため daemon のバイナリには version を埋めない。`agents-daemon version` は実行ファイルの隣の stamp (`agents-daemon.version`) を読む。
`task install` は手元のソースを建てるので、Release を見ない (`AGENTS_DAEMON_BUILD_FROM_SOURCE`)。

### リリース PR の検証

リリース PR をマージする前に、前の tag からの差分のリスクを見て、隔離した環境での検証を回すかを決める。
実データや実機の環境でしか出ない不具合がありうる差分なら回し、`task release-verify:status REF=<リリース PR の head>` が
exit 0 になってからマージする。手順は `verifying-release-in-isolation` skill。

リリース PR の merge 後の plugin 更新と動いている daemon の入れ替えは、`update` サブコマンドが 1 回で行う。
sandbox が `~/.claude/plugins` と `~/.cache/agents-daemon` への書き込みを止めるので、利用者が `!` で打つ。
バイナリは PATH に無いので、利用者へ渡すコマンドは置き場のパスから書く。

```sh
! ~/.cache/agents-daemon/bin/agents-daemon update
```

何をするかは `skills/agents-daemon/references/operations.md` の「plugin の更新後に daemon を入れ替える」。
