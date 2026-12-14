---
name: catching-up-with-claude-code-changelog
description: >-
  Claude Code (`claude` CLI) が更新されたあと、agents-daemon が Claude Code に置いている前提を CHANGELOG・バイナリ・
  公式 docs と突き合わせて追従するときに使う。daemon の機能が本体の新機能 (idle compaction、auto-continue、
  retry watchdog など) と重なる・衝突する、`detect` パッケージが拾う画面の文言が変わった、statusline や hook の
  新しい field で daemon を簡単にできる、本体の新機能を daemon の新機能のアイデアにしたい、といった場面。
  「Claude Code の更新で daemon が陳腐化していないか」「新しい版でできるようになったことは」「CHANGELOG を
  追って」「文言が変わっていないか」で引く。
---

# Claude Code の CHANGELOG に追従する

agents-daemon は Claude Code の「文書化されていない挙動」(画面の文言、hook の発火条件、statusline の stdin、
OSC 7501) の上に建っている。Claude Code が更新されたら、この repo が置いている前提を 3 つの一次資料と突き合わせ、
本体に入った新機能を daemon の機能のアイデア元としても読む。

| 資料 | 何が分かるか | 読み方 |
| ---- | ---- | ---- |
| CHANGELOG (GitHub raw) | 版ごとの追加・変更。flag 付きの新機能もここに載る | 範囲の版を全行読む。要約で済ませない |
| install 済みバイナリ | 画面に出る文言、設定キー、env 名、flag 名、既定値 | `rg -a -o -N` で前後の文脈ごと抜く |
| 公式 docs | hook の input field、statusline の field、設定の説明 | WebFetch を `offset` で分けて読む |

着地は「見つけたものを issue にするかどうか」。レポートを書いてから、項目ごとに issue にする・PR にする・
レポートに残すだけ、を利用者と決める。挙動が変わる対処をその場で実装しない (既存の挙動を変える変更は利用者の判断)。

## 手順

### 1. 範囲を決める

```sh
ls -lt ~/.local/share/claude/versions/
claude --version
```

mtime が install 日。前回のレポート (`./tmp/claude-code-drift/<YYYY-MM-DD>.md`) の範囲の次の版から今の版まで。
前回が無ければ利用者の指定 (「直近 1 週間」など) の期間に install された版。

### 2. CHANGELOG を落として範囲を読む

```sh
mkdir -p ./tmp/claude-code-drift
curl -fsSL https://raw.githubusercontent.com/anthropics/claude-code/main/CHANGELOG.md \
  -o ./tmp/claude-code-drift/CHANGELOG.md
rg -n '^## ' ./tmp/claude-code-drift/CHANGELOG.md | head -20
```

`## <version>` の行番号で範囲を切り、Read で全行読む (1 版で 200 行になることがあるので `offset` / `limit` で分ける)。
WebFetch は 100K 文字で切れて要約を返すので使わない。`code.claude.com/docs/en/whats-new/2026-wNN.md` は
index に載る週しか存在せず、404 が普通。

読みながら 2 つの目で拾う。

- **前提に当たるか**: 下の「前提の洗い出し」で出した版の引用と検索語に当たる項目
- **アイデアになるか**: daemon が pane 越しにやっていることを本体が直接できるようになった項目。hook の新 event や
  新 field、statusline の新 field、新しい設定キー、OSC、`claude` のサブコマンドが当たる。daemon の役割の区分
  (README「役割」: 止まったセッションへの働きかけ、セッションを跨いだ状態の集約、時間で動く掃除、多重化ツールへの操作) の
  どれかに属するものを候補にする。compact と prompt cache は本体に任せると決めた (#59) ので、
  その周りの変化は「daemon の守備範囲が戻るか」ではなく「docs の説明が古くなっていないか」の目で読む

該当しない項目 (mods、cloud sessions、Slack、Code Review、VS Code) は飛ばしてよい。

### 3. バイナリで文言と既定値を突き合わせる

CHANGELOG に該当が無くても行う。文言の変更は CHANGELOG に載らない。
`detect` パッケージの正規表現と test fixture (`native_continue_test.go` のバナー一覧、`footer_test.go` の通知欄、
`native_retry_test.go` のスピナー、`lower_priority_test.go`、`turn_test.go` の hard cap の本文) が、今のバイナリの
文言を拾うかを見る。上限かどうかは transcript の entry (`transcript/testdata`) で決めるので、entry の形 (`error`、
`quotaLimits`) が変わっていないかも `transcript` のテストと合わせて見る。

```sh
B=~/.local/share/claude/versions/<version>
rg -a -o -N '.{0,80}(Usage limit|hit your .{3,30} limit|press enter to|Automatic continue).{0,80}' "$B" | sort -u
rg -a -o -N '.{0,60}[Cc]ompacted.{0,80}' "$B" | sort -u
rg -a -o -N '.{0,160}(<CHANGELOG で見た設定キーや env 名>).{0,200}' "$B" | sort -u
```

- 新しい文言が出たら、`detect/detect.go` のパターンに実際に当ててみる。確かめ方は fixture を一時的に足して
  `detect` パッケージの `go test` を回し、結果を見たら戻す。fixture を残すかは別の変更としてレポートに書く。
  レポートには「当たる / 当たらない」まで書く。
- 新機能の既定値と flag 名 (`tengu_*`) はバイナリから読めるが、**flag の有効・無効は手元では確かめられない**
  (`~/.claude/statsig/` のキャッシュは key がハッシュ)。「on paper」と「動いている」を分けて書く。
- zsh で `echo ===X===` は `=cmd` 展開に当たる。区切りは `printf '%s\n' '--- X ---'`。

### 4. docs で field と発火条件を突き合わせる

これも CHANGELOG の該当の有無によらず行う。offset は目安で、返ってきた要約に目当ての節の見出しが無ければ
100000 ずらして読み直す。

| ページ | 見る節 | 突き合わせる先 |
| ---- | ---- | ---- |
| `https://code.claude.com/docs/en/hooks.md` (27 万文字。SessionStart は先頭付近) | SessionStart の input と stdout の扱い、hook timeout | `hooks/*.sh`、`architecture.md` [2] |
| `https://code.claude.com/docs/en/statusline.md` | 「When the status line updates」、JSON の field 表、`rate_limits` の節 | `sessionstate`、`architecture.md` [1] |
| `https://code.claude.com/docs/en/settings-reference.md`、`env-vars.md` | usage limit、retry の設定キー | `monitor`、`detect`、`config` |

### 5. mod の型の写しを上げる

`task typecheck` (CI の `mod typecheck` も) は `ci/mod-types/` に写した型で tsc を回す。
型は対話セッションが mod を hot-reload したときだけ `.claude-plugin/types/` に書かれ、
CI と worktree では用意できないため ([sync-mod-types.sh](../../../scripts/sync-mod-types.sh) の冒頭)。
写しの版は `ci/mod-types/claude-code/index.d.ts` の 1 行目にある。今の版より古ければ上げる。

```sh
claude --plugin-dir .          # 対話で起こして終える。.claude-plugin/types/ が今の版で書き直される
task mod-types:sync            # 写した版を 1 行出す
task typecheck
```

型の誤りが出たら、本体の API の変化として手順 6 のレポートの 1 か 3 に書く。直すのは別の PR にする。
写しの更新だけなら `chore(ci): mod の型の写しを <version> に上げる` の PR にする。

### 6. レポートを書く

`./tmp/claude-code-drift/<YYYY-MM-DD>.md`。節は次の順。空の節も見出しだけ残す (「確認したが無かった」が伝わる)。

1. 競合・陳腐化のおそれ: 本体の新機能が daemon の経路と重なるもの。どの段 (1〜3 段目、transcript の判定、待機明けの画面、hook) に当たるか、
   flag 待ちか、window の大きさなど条件、対処の選択肢
2. 取り込める新機能 (アイデア): 本体の新 field・新 event・新コマンドで daemon の役目を直接果たせるもの、
   daemon に足せる機能。何を置き換えるか、何が簡単になるかを 1〜2 行
3. 前提が古くなっていた: 今回の範囲より前からの変化で、references の記述が成り立たないもの。別件として分ける
4. 文言の確認: 表で「バイナリの文言 / detect / 判定」。変更不要も明示する (書かないと未確認に読める)
5. docs の直し: references の記述と docs の食い違い。コードは変わらないもの
6. 確認して変更不要と判断したもの: 1 行ずつ根拠つき
7. 手順上の落とし穴: 次回の自分へ

### 7. issue にするか決める

レポートの要点を利用者へ伝え、1〜3 の各項目を次のどれにするか決めてもらう。

| 行き先 | 対象 | やること |
| ---- | ---- | ---- |
| issue | 挙動が変わる対処、設計の変更、新機能のアイデア | 本文を `./tmp` に Write し `gh issue create --body-file`。背景 (CHANGELOG の引用、バイナリの既定値)、検討すること、検証項目、レポートのパスを入れる |
| PR | docs の直し (5) | `docs/` ブランチで直して Draft PR。issue 番号があれば本文で指す |
| レポートのみ | 変更不要 (4、6)、flag 待ちで様子見のもの | 何もしない。次回のレポートが参照する |

issue と PR の本文は日本語。既存の issue と重ならないか `gh issue list` で見てから立てる。

## 前提の洗い出し

前提の一覧を手で持たない。Claude Code の版で変わりうる挙動を述べた箇所には marker が 1 行ある
(AGENTS.md「Claude Code の挙動を書くときの決めごと」)。

```text
cc-premise: <version> <topic> [メモ]
```

- `<version>`: その前提を最後に確かめた Claude Code の版 (`2.1.296`)
- `<topic>`: 下の表の 1 語
- メモ: 任意。人が読むためのもので、機械は読まない
- Go と sh はコメント行、md は `<!-- cc-premise: … -->` の 1 行

```sh
rg -n -o 'cc-premise: [0-9.]+ [a-z0-9-]+.*' --glob '!tmp/**' . | sort -t' ' -k3,3 -k2,2V
```

これが「どこに、どの版まで確かめた前提があるか」の一覧。topic ごとに並ぶ。

- `<version>` が今回の範囲の始まりより古い marker が点検の対象。topic の検索語で CHANGELOG を引き、
  手順 3・4 で突き合わせる
- 確かめ直して変更不要だった marker は `<version>` を今の版へ上げる。この差分が点検の証跡になる
- 前提が崩れていたら、直す PR か issue に marker のある行を指す
- 表に無い topic が出てきたら、この表に足す (`awk '{print $3}' | sort -u` で漏れを見る)

| topic | 前提が支える機能 | CHANGELOG の検索語 |
| ---- | ---- | ---- |
| `limit-screen` | 上限の検知と再開 | usage limit, rate limit, auto-continue, continuing automatically, press enter, spend limit, usage credits, autoContinueAtUsageLimit, rate-limit-options |
| `transient` | transient の引き取り | API Error, overloaded, 529, retry, backoff, RETRY_WATCHDOG |
| `statusline` | statusline の sidecar | status line, statusline, rate_limits, context_window |
| `hooks` | hook の配線 | UserPromptSubmit, Stop hook, StopFailure, SessionStart, Notification, quota_auto_resume, onFailure, hook timeout |
| `osc7501` | 多重化ツールへの状態の報告 | OSC 7501, Program Status, terminal, title |
| `peer-messaging` | 別セッションへの送受信 | ListAgents, SendMessage, messaging socket, cross-session |
| `sandbox` | `dream forget` を sandbox の外で動かす設定と rex の socket の許可 (setup skill) | excludedCommands, sandbox, excluded command, allowUnsandboxedCommands, Strict sandbox, allowUnixSockets |
| `mods` | パーキングロットと通知の mod (`hooks/park.tsx`、`hooks/notice.ts`、`hooks/handoff-notice.ts`): tool.register、tool.call の結果の context | mods, plugin modules, tool.register, tool.call, --plugin-dir |
| `tools` | タスクの記録 (`ingest-task`) が拾う Task 系ツールと TodoWrite の有無と入出力 | TaskCreate, TaskUpdate, TaskList, TodoWrite, CLAUDE_CODE_ENABLE_TODO_TOOLS, tasks |
| `worktrees` | worktree の中で起こした fork の扱い (restarting-session skill) | worktree, worktrees, cleanupPeriodDays, EnterWorktree, --worktree, worktree lock, sweep |
| `bash-env` | Bash ツールの環境から自分の session_id を引く (`edge add` の task 欄、[get-session-id.sh](../../../scripts/get-session-id.sh)) | CLAUDE_CODE_SESSION_ID, Bash tool, environment variable, env |
| `plugins` | `dream check` が名前空間つきの skill 名を引く `plugins/installed_plugins.json` の形と、plugin の `skills/<name>`・`commands/<name>.md` の置き場 | installed_plugins, installPath, plugin cache, plugin skills, plugin commands |
| `cli` | `spawn` が組む `claude` の引数 (`--session-id`、`--model`、最初のターンの本文、`--resume` と `--fork-session`) | --session-id, --resume, --fork-session, --model, --name, prompt argument |
| `remote-control` | セッションの再起動 (restarting-session skill) で Remote Control がどのプロセスに付くか | Remote Control, remote-control, bridge |
| `desktop` | Desktop で始めたセッションを rex で続ける (`desktop list` / `resume`): 登録簿の `entrypoint`、transcript の置き場と `cwd`、`--resume` と `/desktop` での行き来 | Desktop, claude-desktop, entrypoint, --resume, /desktop, --desktop, teleport, sessions |
| `memory` | dream skill が auto memory の索引 (`MEMORY.md`) を剪定する目安: セッション開始時に読み込まれる量 | auto memory, MEMORY.md, memory directory, autoMemory |
| `input-line` | `tell` が送る前に読む入力欄 (`❯` の行、空なら NBSP、複数行は bracketed paste、次の prompt の提案は薄字で打つと消える) | prompt input, input box, placeholder, paste, bracketed paste, multiline, suggestion, suggested prompt, ghost text, dim |

## やらないこと

- 範囲外の版や、daemon と無関係な項目の整理。レポートが長くなるだけで判断材料は増えない。
- 見つけた競合をその場で直す。挙動が変わるので利用者の判断。docs の食い違いも同じ PR に混ぜず、別の PR にする。
- CHANGELOG を WebFetch の要約で読む。flag 付きの 1 行 (「Both need v2.1.290 or later」のような) が落ちる。
