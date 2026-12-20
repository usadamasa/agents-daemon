---
name: diagnosing-agents-daemon
description: agents-daemon の不具合の原因を実装の中で切り分けるとき、症状からコードのどこを見るかを決めるときに使う。利用者の側の対処だけで済む症状は agents-daemon:agents-daemon skill の担当。
---

# diagnosing-agents-daemon

症状の名前からは見当の付かない入口だけを持つ。仕組みは、指した先の package doc と `hooks/*.ts` の冒頭にある。

| 症状 | 最初に見るところ |
| ---- | ---- |
| 依存図のノードや辺がおかしい | `agents-daemon deps` の JSON。ここで正しければアプリ (`gui/`)、違えば `deps/graph` と `edge` |
| アプリからの操作や mod の通知が届かない | `agents-daemon logs --events`。拒んだ理由が行に残る |
| 上限で止まったかの判定が違う | `doctor` の pane 一覧の「末尾の entry」と `detect` |
| `agent_status` が `unknown`、または実際と違う | `doctor` の「rex の前提」。`⚠` が出たら catching-up-with-rex-changelog skill へ移る。出なければ `rex/blockstate` の `ToPane` と [program-status.md](../../../internal/runtime/backend/rex/blockstate/program-status.md) |
| pane の状態が遅れて届く、届かない | `daemon.log` の購読が切れた理由。次に `rex/watch` |
| `session_id=(なし)` | `sessioncontext` (statusline の記録) と `claudesessions` (登録簿での補い) |
| 直したコードが動いていない | 建てたバイナリの stamp。verifying-daemon-on-rex skill |
