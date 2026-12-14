# skill レイヤーの手順

対象はグローバル skill (`~/.claude/skills/*/SKILL.md` と、[利用者の規約](../SKILL.md#利用者の規約) の `skillDirs` が
指す `<dir>/*/SKILL.md`) とプロジェクト skill (`<repo>/.claude/skills/*/SKILL.md`)。

skill 本体の「手順」を dream で書き換えるのは、下位レイヤーの知見を受け入れるときだけ。
機能の改修そのものは dream の仕事ではない。

思想は SKILL.md の「統合の思想」にある。ここはその適用手順を持つ。

## body への受け入れ

auto memory から統合する判定と手順は [layer-auto-memory](layer-auto-memory.md) が持つ。
skill 側で見るのは、受け入れた記述が既存の節と重複していないか、既存の節を置き換えるべきかの一点。

CLAUDE.md と重複していたら CLAUDE.md 側を skill 名参照へ置き換える
([layer-claude-md](layer-claude-md.md))。skill 側を削らない。

## description の見直し

`description` を **増減の両方向** で見直す。description は全 skill ぶんが毎ターン注入されるため、
索引と同じく lean に保つ。
書き方は、skill を書く規範の skill (利用者の規約の `skillGuides`) のうち、範囲 (`scope`) が対象の skill と
合うものに従う。

dream で特に見るのは **本文の変更が description に染み出していないか** の一点。

| 本文側で起きたこと | description の扱い |
|---|---|
| 機能を足した | 「いつ使うか」の判断が変わらないなら伸ばさない。伸びていれば戻す |
| `references/` へ分離した | 分離した内容の記述を description からも落とす |
| 何も変わっていないが起動されない | ここで初めて「いつ使うか」を**補う** |

## 変更の検証

skill 本体を書き換える候補 (`kind: skill_body`) は、skill を書く規範の skill に従って書く。
使う規範は、利用者の規約の `skillGuides` のうち範囲が対象の skill と合うもので、その規範が求める検証も通す。
採用は、ほかの候補と同じく diff をユーザーが読んで決める ([pipeline](pipeline.md) の「本環境での実施モデル」)。
