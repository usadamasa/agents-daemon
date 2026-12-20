#!/bin/bash
set -euo pipefail
# analyze-modularity.sh
# `analyze-modularity --strict --quiet` を、base の commit で測ったレポートと比べて回す。`task lint` が呼ぶ。
# 揮発の窓は判定する変更自身の commit も含むので、base から D を悪くしたパッケージだけを落とす。
#
# BASE_SHA は比べる先。CI は pull_request の base.sha か push の before を渡す。
# 未設定なら origin/main との merge-base と比べる。空かすべて 0 (新しいブランチの最初の push) なら比べない。
# base も今の checkout の flake.lock が固定する、PATH の同じバイナリで測る。
# パッケージの統合は、両方を import している呼び手の Ce と I を下げて D を悪くすることがある。

cd "$(dirname "$0")/.."

if [ -z "${BASE_SHA+x}" ]; then
  BASE_SHA=$(git merge-base HEAD origin/main)
fi
readonly BASE_SHA

case "$BASE_SHA" in
  "" | 0000000*)
    printf '%s\n' "analyze-modularity: 比べる base が無いので --baseline なしで判定する" >&2
    exec analyze-modularity --strict --quiet .
    ;;
esac

work=$(mktemp -d)
readonly work
cleanup() {
  if ! git worktree remove --force "$work/base"; then
    printf '%s\n' "analyze-modularity: base の worktree を消せなかった: $work/base" >&2
  fi
  rm -rf "$work"
}
trap cleanup EXIT

git worktree add --quiet --detach "$work/base" "$BASE_SHA"
analyze-modularity "$work/base" > "$work/base.json"
analyze-modularity --strict --quiet --baseline "$work/base.json" .
