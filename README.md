# agents-daemon

Claude Code のセッション群のそばに常駐し、セッションの中からはできないことを背後で担うデーモンと、
それを配線する Claude Code plugin。端末多重化ツール rex の block 越しにセッションを見て、働きかける。

## 役割

Claude Code のセッションは自分以外のセッションの状態を知らず、時間が経っても勝手には動かず、自分の pane の外の端末を
触れない。agents-daemon はセッションの外に 1 プロセスだけ常駐し、この「中からはできないこと」を引き受ける。
機能を足すときは、下の表の区分のどれかに属するかで判断する。

| 区分 | 今ある機能 |
| ---- | ---- |
| セッションを跨いだ状態の集約 | statusline の記録、タスクと作業と依存の辺をまとめた依存図、脇のメモを置くパーキングロット、同じリポジトリで動くほかのセッションの通知、記憶の consolidation (dream) |
| 時間で動く掃除 | 保持期間を過ぎたログと記録の削除、空になった rex session の後片付け |
| 多重化ツールへの操作 | rex の block の列挙と画面の読み取り、文面の送信、新しいセッションの起動 |

境界は 1 つ。**Claude Code 本体が自分でできることは本体に任せる**。
利用上限で止まったセッションの再開、context の compact、prompt cache の失効への対処は本体が担う。
本体が同じことをするようになった機能は、この境界に従って外す。

## 前提

- **rex**: daemon は rex の control API で block を見て送信する。rex の block の外で始めたセッションは daemon を起こさない。
- **statusline の配線**: block とセッションの対応を statusline が書く記録から引く。配線は下のセットアップで行う。
- **Go toolchain**: SessionStart hook は、daemon のバイナリを plugin の版の GitHub Release から取る。取れないときと、
  依存図のアプリは、plugin のソースから建てる。無ければ `brew install go` などで入れる。
  `go.mod` より古い Go でも、要るバージョンの toolchain を go が取得する。
- **jq**: hook が JSON を読む。
- **Xcode Command Line Tools**: 依存図のアプリを建てるときだけ要る (`xcode-select --install`)。

## インストールとセットアップ

1. plugin を install し、rex の block の中で Claude Code を起動する。hook が裏でバイナリを建て、daemon を起こす。
2. `/agents-daemon:setup` を実行する。前提がそろっているかを確かめ、足りない配線を足す案を出す。
   sandbox の中で使うときに settings へ足す行も、この skill の references
   ([rex](skills/setup/references/rex.md)、[peer messaging](skills/setup/references/peer-messaging.md)、
   [dream forget](skills/setup/references/dream-forget.md)) にある。

更新の手順と build が失敗したときの建て直しは [operations.md](skills/agents-daemon/references/operations.md) にある。

## 設定

Claude Code の settings の `env` に置く。

| 変数 | 意味 | 無いとき |
| ---- | ---- | -------- |
| `CLAUDE_CODE_SUBAGENT_MODEL` | `spawn` が起こすセッションの model | model の指定が無い `spawn` は失敗する |
| `CLAUDE_CODE_ENABLE_TODO_TOOLS` | `1` で Task 系ツールを有効にする (Claude Code が読む) | 依存図にタスクが載らない |
| `CLAUDE_STATUSLINE_SPEND_CAP` | statusline に出す消費の月額上限 (USD の整数) | 消費を表示しない |
| `AGENTS_DAEMON_OPEN_APP` | `0` でセッションの開始時に依存図のアプリを開かない | 開く |

`~/.config/agents-daemon/config.json` は dream の規約のパス (`dream.policy`) だけを持つ。
形は [policy.md](skills/dream/references/policy.md) にある。

## 依存図のアプリ

`agent-tasks` は、セッションをまたぐタスクの依存をノードと辺で描く macOS のアプリ。
対話のセッションが始まると、前面を奪わずに開く。閉じた後は `/agent-tasks` で開き直す。

## 開発

[Nix](https://nixos.org/) (flakes)、[direnv](https://direnv.net/)、
[nix-direnv](https://github.com/nix-community/nix-direnv) を使い、開発ツールを `flake.nix` の devShell に揃える。

```sh
direnv allow
task test    # go test と bats
task lint    # Go の静的解析
task --list  # ほかのコマンド (依存図のアプリは gui:*)
```

## 詳細

- [operations.md](skills/agents-daemon/references/operations.md): コマンド、設定、依存図のアプリ、既知の制約
- [setup skill](skills/setup/SKILL.md): 前提の確認と配線
- [AGENTS.md](AGENTS.md): レイアウト、検証、決めごと、リリース

## License

MIT
