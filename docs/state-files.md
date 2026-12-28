# 出力されるファイル

ファイルを書く主体と消す主体の索引。中身、書く時機、保持期間の値は実体のパッケージが持つ。
`$STATE` は `${XDG_STATE_HOME:-~/.local/state}/agents-daemon/`、`$BIN` は `${XDG_CACHE_HOME:-~/.cache}/agents-daemon/bin/`。

| パス | 書く主体 | 消す主体 | 実体 |
| ---- | ---- | ---- | ---- |
| `${XDG_CONFIG_HOME:-~/.config}/agents-daemon/config.json` | 人間 | 消さない | `dream/policy` |
| `$STATE/context/<session_id>.json` | `statusline`、`ingest-statusline` | daemon | `sessioncontext` |
| `$STATE/cost/<YYYY-MM-DD>/<session_id>.json` | `statusline` | `statusline` | `statusline/spend` |
| `$STATE/tasks/<session_id>/<task_id>.json`、`…/todos.json` | `ingest-task` | daemon、`park adopt`、`task dismiss` | `tasklog` |
| `$STATE/tasks/<session_id>/<task_id>.deleted` | `ingest-task` (TaskUpdate の deleted) | daemon、同じ id の TaskCreate | `tasklog` |
| `$STATE/tasks/<session_id>/<tool_use_id>.listing` | `ingest-task` (TaskList の PreToolUse) | 同じ TaskList の PostToolUse、daemon | `tasklog` |
| `$STATE/work/<session_id>.json` | `ingest-work`、`work set` | daemon、`park adopt`、`task dismiss` | `worklog` |
| `$STATE/parking/<id>.json` | `park add` / `set` / `discard` / `withdraw` / `adopt` | daemon | `parking` |
| `$STATE/edges/<id>.json` | `edge add` / `rm`、daemon (端点の結びつけ、PR への辺) | daemon、`edge rm`、`task dismiss` | `edge`、`refpoll` |
| `$STATE/edges/<id>.declined` | `edge rm` (`sid:` → `pr:` の辺) | daemon、`edge add` | `edge` |
| `$STATE/{work,parking,edges}/.lock` | 同じディレクトリの記録を書く主体 | 消さない | `worklog`、`parking`、`edge` |
| `$STATE/sessions/<session_id>.json` | daemon | daemon | `ledger` |
| `$STATE/lineage/<id>.json` | `spawn`、`park hand` | daemon | `lineage` |
| `$STATE/spawned-sessions/<id>.json` | `spawned-session mark` (spawn の包み) | daemon の reaper、`spawned-session close` (古さでは消さない) | `spawnedsession` |
| `$STATE/refs/<id>.json` | daemon | daemon | `refstate` |
| `$STATE/daemon.lock` | daemon | 消さない | `daemonstate` |
| `$STATE/daemon.pid` | daemon | daemon、`stop` | `daemonstate` |
| `$STATE/status.json` | daemon | 上書き | `daemonstate` |
| `$STATE/logs/daemon.log`、`…/events.log` | daemon、`eventlog` を使う CLI と mod | rotate | `applog`、`eventlog` |
| `$STATE/logs/*.log.YYYY-MM-DD` | rotate | daemon | `applog` |
| `$STATE/logs/build.log` | `hooks/build-daemon.sh`、`hooks/build-gui.sh` | 消さない | `hooks/lib/daemon-bin.sh` |
| `$STATE/build.failed`、`$STATE/build-gui.failed` | 同上 | 同じ script が建てられたとき | `hooks/lib/go-build.sh` |
| `$STATE/logs/dream-harvest.log` | `dream harvest` (Stop hook) | 消さない | `dream/harvest` |
| `$STATE/dream/harvest/<YYYY-MM-DD>.jsonl`、`…/candidates/` | `dream harvest`、`dream mine` | `dream harvest` | `dream` |
| `$STATE/dream/harvest-state.json` | `dream harvest` | 上書き | `dream` |
| `$STATE/gui/restore.json` | agent-tasks (入れ替わる直前) | 次に起きた agent-tasks | `gui/upgrade.go` |
| `$BIN/agents-daemon`、`….version` | `hooks/build-daemon.sh` | 消さない | `hooks/lib/daemon-bin.sh` |
| `$BIN/agent-tasks`、`….version`、`~/Applications/agent-tasks.app` | `hooks/build-gui.sh` | 消さない | `hooks/build-gui.sh` |
| `$BIN/.build.lock`、`.build-gui.lock` と、その `….reap`、`….stale` | 同上の 2 つの script | 同じ script が抜けるとき。残骸は次の build | `hooks/lib/build-lock.sh` |
| `$BIN/../release-verify/<tree>/` | `task release-verify` | `task release-verify:down` (検証が通れば自動) | `tools/release-verify` |
| `$BIN/../release-verify/records/<tree>.json` | `task release-verify` と `:approve` | 次に記録を書くとき | `tools/release-verify` |
