---
name: verifying-daemon-on-rex
description: agents-daemon の変更を実機の rex と Claude Code で確かめるとき、手元で建てたバイナリや clone の hook・mod・skill を動かす前に使う。リリース PR の検証は verifying-release-in-isolation、依存図のアプリの見た目は verifying-agent-tasks-gui の担当。
---

# verifying-daemon-on-rex

送信の経路と画面の読み取りを変えたら、実機で 1 度は通す。rex の応答の解釈違いは、fake のテストと `--dry-run` では
見つからない。確かめる対象で手順を選ぶ。

| 確かめる対象 | 手順 |
| ---- | ---- |
| 1 回で終わるコマンド (`doctor`、`deps` など) | worktree から `go run ./cmd/agents-daemon …` |
| 常駐する daemon | 「利用者の daemon と分けて動かす」 |
| hook、mod、skill | 「clone を plugin として読み込む」 |

## 利用者の daemon と分けて動かす

```sh
go build -o ./tmp/ad ./cmd/agents-daemon
cp ./tmp/ad ~/tmp/ad-<topic>
XDG_STATE_HOME=~/tmp/state-<topic> ~/tmp/ad-<topic> daemon --foreground --dry-run
cc-rm tmp ~/tmp/ad-<topic> ~/tmp/state-<topic>   # 済んだら消す
```

- `XDG_STATE_HOME` を分けると lock も分かれ、動いている daemon と並んで起きる。`status` などの確かめるコマンドも
  同じ `XDG_STATE_HOME` で呼ぶ
- `~/tmp` へ写すのは、worktree のパスが `github.com` を含み、Bash の guard が git の操作と見なして止めるため
- `--dry-run` は起こした session の後片付けを止める。後片付けを確かめるときだけ外す

## clone を plugin として読み込む

hook が二重に動かないよう、install 済みの plugin を止めてから、rex の新しいタブで読み込む。
`disable` は利用者全体の設定で、ほかのセッションにも及ぶ。止める前に利用者へ確かめ、済んだらすぐ戻す。
`<marketplace>` は `claude plugin list` が示す `agents-daemon@` の後ろの名前。

```sh
claude plugin disable agents-daemon@<marketplace>
claude --plugin-dir "$PWD"
claude plugin enable agents-daemon@<marketplace>   # 済んだら戻す
```

この読み込み方と `task install` は、全セッションが使うバイナリの置き場と state を共有する。

- clone の version が今の stamp より新しければ、SessionStart hook が共有のバイナリを clone のコードで建て直す。
  `task install` は version が同じでも建て直す
- 差し替わったバイナリは、install 済みの plugin の version が stamp より新しくなるまで、SessionStart では元に戻らない
- 検証で置いたメモと辺は、実際の依存図に入る

済んだら、置いたメモと辺を捨てる。バイナリを差し替えたときは、install 済みのバージョンへ建て直すよう利用者に頼む
(sandbox がバイナリの置き場への書き込みを止めるため)。

```sh
! ~/.cache/agents-daemon/bin/agents-daemon update
```
