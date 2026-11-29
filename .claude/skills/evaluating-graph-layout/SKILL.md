---
name: evaluating-graph-layout
description: 依存図のアプリ (gui/) の線のある図の配置 (箱、枠、辺の経路) を変える変更が、図を読みやすくしたか悪くしたかを判定するとき、配置の ratchet のテストが落ちたとき、実アプリで読みにくい配置を見つけて記録したいときに使う。
---

# evaluating-graph-layout

依存図の配置の良し悪しを、指標 (`gui/frontend/src/quality.js`) と人の目隠しの判定で確かめる。
実アプリの見た目 (線の濃さ、色) の確認は agents-daemon の `verifying-agent-tasks-gui` skill が持つ。

## 症状から行動を引く

| 見たもの | 行動 |
| --- | --- |
| `quality-ratchet.test.js` が「悪くなった」で落ちる | 「指標の差を読む」で原因の指標を見て、配置を直す。悪化を受け入れるかは利用者が決める |
| `quality-ratchet.test.js` が「良くなった」で落ちる | 「人の評価にかける」を済ませてから基準を書き換える |
| 実アプリで読みにくい配置を見つけた | 「悪い配置を記録する」 |
| `quality-history.test.js` が落ちる | 指標か `compare` の変更が過去の直しの判定を変えた。予測を指標に合わせて書き換えず、利用者へ所見として返す |

## 指標の差を読む

```sh
node gui/frontend/scripts/quality.mjs
```

図ごとに「同じ」「良くなった (指標)」「悪くなった (指標)」と、値の変わった指標を出す。括弧の指標は、
`compare` が勝ち負けを決めた最上位の指標になる。比べる順は `quality.js` の `METRICS` が持つ。
横の移動量 (`travel`) は差が 5% 以内なら同じとみなし、次の指標へ進む。面積 (`area`) は値だけで比べない。
`slantEntries` は縦から 30 度より寝て箱へ入る辺の数。
`aspect` (図全体の縦横比の、ラップトップの画面の 16:10 からのずれ) は読みやすさとは別の物差しで、`compareShape` が比べる。
人の評価のページも、読みやすさと図の形を別の問いで聞く。

測る図は `gui/frontend/test/quality-cases.js` の `cases` にある。

## 人の評価にかける

配置を変えた PR で、指標が変わった図だけを目隠しで判定してもらう。

コマンドは 1 行ずつ別の Bash 呼び出しで打つ (`git` は sandbox の外で動くので、`&&` やパイプでつながない)。

1. 置き場を作る: `mkdir -p ./tmp/judge/base`
2. 変更後の形状を書き出す: `node gui/frontend/scripts/quality.mjs --dump ./tmp/judge/after.json`
3. main を最新にする: `git fetch origin main`
4. main の `gui/frontend` を取り出して、その script で形状を書き出す。
   - `git archive --output=./tmp/judge/base.tar origin/main gui/frontend/src gui/frontend/test gui/frontend/scripts`
   - `tar -xf ./tmp/judge/base.tar -C ./tmp/judge/base`
   - `node ./tmp/judge/base/gui/frontend/scripts/quality.mjs --dump ./tmp/judge/before.json`
5. ページを作る: `node gui/frontend/scripts/judge-page.mjs --before ./tmp/judge/before.json --after ./tmp/judge/after.json --out ./tmp/judge/pr.html --key ./tmp/judge/pr-key.json`
   組になるのは指標が変わった図だけ。key のファイルは、答えを突き合わせるまで消さない。
6. `./tmp/judge/pr.html` を Artifact ツールで `capabilities: {db: {}}` を付けて publish し、リンクを利用者へ渡す。
   どちらが変更後かは伝えない。答えを待つ間、基準は書き換えない。
7. 答えを取る: ArtifactData の `list` で collection `judgments` を `out_dir: ./tmp/judge/answers` 付きで読む。
8. 突き合わせる: `node gui/frontend/scripts/judge-score.mjs --key ./tmp/judge/pr-key.json --answers ./tmp/judge/answers --before ./tmp/judge/before.json --after ./tmp/judge/after.json`
   組ごとに人の判定と評価器の判定、たどる問いの正誤と時間、分かった気分 (1〜7)、図の形の判定と `aspect` の比較、
   図に置かれたコメントを出す。
   人の「差は無い」は、評価器が引き分けのときだけ一致に数える。食い違いがあると終了コードが 1 になる。
9. 全組が一致したら `node gui/frontend/scripts/quality.mjs --write` で基準を書き換え、配置の変更とは別の commit にする。
   食い違った組があれば基準を書き換えず、8 の出力の該当行を利用者へ返す。
10. PR の「検証」に、8 の一致の件数と、食い違った組の行を書く。

## 悪い配置を記録する

1. その時点の依存図を書き出す: `{}` だけのファイル `./tmp/empty.json` を Write ツールで作り、
   `~/.cache/agents-daemon/bin/agents-daemon deps < ./tmp/empty.json > ./tmp/judge/deps-live.json` を打つ。
2. 指標を見る: `node gui/frontend/scripts/quality.mjs --deps ./tmp/judge/deps-live.json`
3. fixture にする: 悪さの出る部分のノードと辺と window を、`test/trees.js` の形 (key と題を匿名にした写し) で
   書き起こし、`quality-cases.js` の `cases` に足して `quality.mjs --write` で基準を足す。
   実データの題やセッション名は commit しない。

## 較正

指標の優先順と許容幅 (5%) は仮の値で、人の判定から決め直す。較正の組は
`gui/frontend/test/fixtures/quality/calibration.json` にあり、`judge-page.mjs --pairs` でページにする。
答えは `judge-score.mjs --pairs ... --record gui/frontend/test/fixtures/quality/judgments.json` で突き合わせ、
組の id ごとの記録として commit する。
1 人の判定で優先順を変えるのは、同じ種類の食い違いが 2 組以上で同じ向きに出たときだけにする。
左右反転の再出題 (`repeat-` の組) で判定が割れたら、その判定者の答えでは順位を動かさない。

## APPENDIX: なぜこの手順か

- 目隠しにするのは、変更後と分かっている図を良く見てしまう偏りを避けるため。
- 1 組ごとに片側だけで先にたどる問いに答えてもらうのは、同じグラフの 2 つ目を見るときには答えを知っているため。
- 指標だけで基準を書き換えないのは、指標が過去に人の気づいた悪さから作られており、新しい種類の悪さを
  良いと判定しうるため。
