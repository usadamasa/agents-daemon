#!/usr/bin/env bats
# mod の tool.call の matcher は、自分の tool を mcp__<plugin 名>__<tool 名> の文字列で直に書く。
# plugin 名が plugin.json と食い違うと hook が外れ、tool の呼び出しに誰も答えない。
# tool 名の食い違いは hooks/park.test.tsx が拾う (mod のテストは JSON を import できない)。

setup() {
  REPO_ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
}

@test "mod が書く自分の tool の matcher は、plugin.json の名前で始まる" {
  local name matchers
  name=$(jq -r .name "$REPO_ROOT/.claude-plugin/plugin.json")
  matchers=$(grep -hoE "tool: 'mcp__[^']+'" "$REPO_ROOT"/hooks/*.ts "$REPO_ROOT"/hooks/*.tsx)
  [ -n "$matchers" ]
  run grep -vF "tool: 'mcp__${name}__" <<<"$matchers"
  [ "$output" = "" ]
}
