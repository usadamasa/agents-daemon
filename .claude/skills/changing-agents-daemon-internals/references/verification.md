# 検証用コマンドと実機での検証

利用者向けのコマンドの一覧は plugin の `agents-daemon:agents-daemon` skill の
[operations.md](../../../../skills/agents-daemon/references/operations.md)。ここには daemon の観測と送信を確かめる道具と、
実機で通すときの順序を置く。

## 検証用コマンド

```sh
agents-daemon doctor                    # 前提条件の診断 (pane ごとの transcript の末尾とその分類を含む)
agents-daemon daemon --foreground --dry-run  # このプロセスで回し、起こした session の後片付けだけをしない
```

`statusLine.command` から呼ばれる `statusline` は stdin の JSON を受けて state file を書き、描画を stdout に出す。
手で叩くなら `COLUMNS=200 agents-daemon statusline < in.json` で渡す (COLUMNS が無ければ full の 3 行)。
自前の statusline から呼ぶ `ingest-statusline` は state file を書くだけで stdout には何も出さない。
どちらも失敗しても exit 0 で終わる (理由は stderr)。

`doctor` の「rex の前提」の節は、rex を上げた直後に全 pane が `unknown` になったときの最初の手がかりになる
(`rex/premise`)。末尾の「peer messaging」は Claude Code のセッション内 (Bash ツール) から呼んだときだけ意味を持つ
(切り分けは `agents-daemon:setup` skill の `references/peer-messaging.md`)。

## 実機での検証順序

1. `task install` (リポジトリの clone で、hook と同じ cache のパスへ建てる)。共有のバイナリを差し替えたくなければ
   worktree から `go run ./cmd/agents-daemon …` で代える
2. `doctor` — 前提が揃っているか。pane ごとに transcript の末尾を読め、普通に終わった turn が `none` と分類されること
3. `daemon --foreground --dry-run` — 実 pane を列挙し、`status` に Claude の pane が並ぶこと

## clone の hook・mod・skill を読み込んで試す

このリポジトリは marketplace.json を持たないので、`--plugin-dir` でセッション単位に読み込む。編集は install し直さずに
反映される。install 済みの plugin と二重に hook が走らないよう、確認中は install 済みの方を無効にする。
`<marketplace>` は `claude plugin list` が示す `agents-daemon@` の後ろの名前。

```sh
claude plugin disable agents-daemon@<marketplace>
claude --plugin-dir "$PWD"
claude plugin enable agents-daemon@<marketplace>   # 済んだら戻す
```

## 建てたバイナリは共有の置き場を差し替える

`task install` と `hooks/build-daemon.sh` は、hook と全セッションの mod と daemon が使う同じ置き場
(`${XDG_CACHE_HOME:-~/.cache}/agents-daemon/bin/`) へ建てる。差し替わると、動いている daemon は自分で入れ替わる
(`daemon/selfupdate.go`)。

- `task install` の stamp には clone の plugin.json の version が書かれる。install 済みの plugin と version が同じなら
  次の SessionStart でも建て直されず、clone のバイナリが動き続ける
- worktree を `claude --plugin-dir <worktree>` で読んだセッションも同じ置き場を使い、stamp が古ければ worktree の
  コードで建て直す。CLI の受け方を変えたバイナリは install 済みの mod とかみ合わなくなる。state も共有なので、
  検証で置いたメモや辺は実際の依存図に入る
- 検証の後は、置いたメモと辺を捨て、install 済みのバージョンへ建て直す。sandbox が `~/.cache/agents-daemon` への
  書き込みを止めるので、利用者が `! ~/.cache/agents-daemon/bin/agents-daemon update` と打つ (update は version を
  比べずに建て直す)

共有の置き場を差し替えたくなければ、`go run ./cmd/agents-daemon …` か次の節の手順で試す。

## 動いている daemon とかち合わずに試す

worktree で建てたバイナリを実機の rex で試すときは、利用者の daemon と state を分ける。

```sh
go build -o ./tmp/ad ./cmd/agents-daemon
cp ./tmp/ad ~/tmp/ad-<topic>
XDG_STATE_HOME=~/tmp/state-<topic> ~/tmp/ad-<topic> daemon --foreground
```

- `XDG_STATE_HOME` を分けると `daemon.lock` も分かれ、動いている daemon と並んで起きる。印のファイルを書くサブコマンド
  (`spawned-session mark` など) も同じ `XDG_STATE_HOME` で呼ぶ
- バイナリは `~/tmp` へ写して呼ぶ。worktree のパスは `github.com` を含み、Bash の guard が git の操作と見なして止める
- 済んだら `cc-rm tmp ~/tmp/ad-<topic> ~/tmp/state-<topic>` で消す

## 実機で通すこと

送信の経路と画面の読み取り元は、fake ではなく実機で 1 度は通す。多重化ツールの応答の解釈違いや
読み取り元の範囲 ([program-status.md](program-status.md) の「画面のモード」) は、`--dry-run` だけでは踏めない。
上限の entry の形は実機の transcript から写したものを `transcript/testdata` に固定してあり (2.1.239 の seven_day、
2.1.251 の Fable、2.1.283 の Request rejected 429、2.1.289 の five_hour、2.1.309 の server_error)、
`detect` のテストの fixture もそこから写している。2.1.300 以降の実機で上限を踏んだ transcript はまだ無く、
次に踏んだときに、そのセッションの transcript の末尾を `doctor` で確かめる。
