#!/bin/bash
# plugin-build.sh
# agents-daemon の成果物 (daemon と依存図のアプリ) をすべて建てる、plugin 共通の名前のビルドの入口。
# 置き場は hooks/lib/daemon-bin.sh が決める。CLAUDE_PLUGIN_DATA は使わない。
# 1 つが失敗しても残りを建て、失敗があれば最後に 1 で終わる。
# --artifact-only を付けないと、ほかのビルドが動いているときに建てずに 0 で終わる。
set -euo pipefail

HOOKS_DIR=$(cd "$(dirname "$0")/../hooks" && pwd)
readonly HOOKS_DIR

rc=0
"$HOOKS_DIR/build-daemon.sh" --artifact-only || rc=1
"$HOOKS_DIR/build-gui.sh" --artifact-only || rc=1
exit "$rc"
