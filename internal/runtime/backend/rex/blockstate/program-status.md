# Claude Code が rex に見せる状態の実測

Claude Code が OSC 7501 で申告する `program_status` の record を、状況ごとに測った値。
Claude Code と rex の docs に無く、バイナリの読みと実測から取った。protocol の仕様は
[rex の docs](https://www.superlogical.com/rex/docs/build/program-status) にある。

## 状況と record の対応

<!-- cc-premise: 2.1.316 osc7501 state / app / kind の値と画面の状況の対応 (バイナリの builder と実測) -->
<!-- rex-premise: 1.0.0 program_status rex は process 名から record を補わない。owner.pid が record に付く -->

| Claude Code の状況 | `state` | `kind` |
| ---- | ---- | ---- |
| 起動直後、利用者が止めた (Esc)、permission prompt を断った後 | `idle` | - |
| 作業中 (`msg` は今の作業) | `working` | - |
| ターンを終えて入力待ち (`msg` は要約) | `done` | - |
| permission prompt、sandbox の network 要求、worker の要求 | `blocked` | `permission` |
| 利用者の入力待ち (MCP の elicitation など。AskUserQuestion がここに入るかは未確認) | `blocked` | `question` |
| 認証失敗でターンが終わり、まだ sign in していない | `blocked` | `auth` |
| その他の dialog (trust dialog、Session paused など) | `blocked` | 無し |
| API error でターンが終わった (`msg` は失敗の理由の 1 行目) | `error` | - |

<!-- cc-premise: 2.1.316 osc7501 上限で止まった turn の state (バイナリの読み。実測は lower-priority の 1 件だけ) -->

上限で止まった turn も API error として終わり、次の turn が始まるまで `error` になる (バイナリの読み。auto-continue の
予約の有無では変わらない)。ただし、session limit の後に lower-priority mode へ入った画面で `idle` を 1 件実測していて、
理由は分かっていない。上限かどうかを record で決めず、transcript で決める (`detect`)。

## 画面のモード

<!-- cc-premise: 2.1.302 limit-screen Claude Code は alternate screen (?1049h) で描く -->
<!-- cc-premise: 2.1.304 limit-screen 起動直後の trust dialog は primary screen、本体の画面は alternate (?1049)。/exit で primary に戻す -->

本体の画面は alternate screen、起動直後の trust dialog と `/exit` の後は primary screen になる。alternate screen では
block の可視の行しか読めない。SIGKILL では alternate screen も record も残るので、Claude Code の終了は `screen` で
見分けられず、foreground の pid と record の owner を突き合わせて見る。
