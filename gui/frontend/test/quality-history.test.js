// 過去に配置の欠陥を直した PR の前後の形状で、評価器 (measure と compare) が直した後を良いと判定するかを確かめる。
// 形状は fixtures/quality/pairs.json に凍結してある (各 PR の第 1 親と merge commit のコードで描いたもの。
// #760 の前は layout.js が app.js の中にあったので、後の layout.js から customOrder を外して描いた)。
// 期待は評価器を書く前に決めた予測で、外れたら指標を合わせ込まずに所見として扱う。
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { compare, measure } from "../src/quality.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const pairs = JSON.parse(fs.readFileSync(path.join(here, "fixtures", "quality", "pairs.json"), "utf8"));
const shape = (s) => ({ pos: new Map(Object.entries(s.pos)), boxes: new Map(s.boxes.map((b, i) => [`f${i}`, b])), edges: s.edges });
const pair = (id) => {
  const p = pairs.find((q) => q.id === id);
  return { before: measure(shape(p.before)), after: measure(shape(p.after)) };
};

// [id, 直した後が勝つと予測した指標 (null は勝ち負けが付かない予測), 減ると予測した指標]
const predictions = [
  ["760-crossed", "crossings", ["crossings"]],
  ["760-crossed-lone", "crossings", ["crossings"]],
  ["766-far", "unrelatedFrames", ["unrelatedFrames", "travel"]],
  ["755-in", "crossings", ["crossings", "foldbacks"]],
  ["755-out", "crossings", ["crossings", "foldbacks"]],
  ["758-s1", "crossings", ["crossings"]],
  ["767-frames", "borderBends", ["borderBends"]],
  ["767-two", "borderBends", ["borderBends"]],
];

for (const [id, metric, drops] of predictions) {
  test(`評価器は #${id} の直した後を ${metric} で良いと判定する`, () => {
    const { before, after } = pair(id);
    assert.deepEqual(compare(after, before), { better: "a", metric }, JSON.stringify({ before, after }));
    for (const k of drops) assert.ok(after[k] < before[k], `${k}: ${before[k]} -> ${after[k]}`);
  });
}

// #767 は枠の線のそばの折れだけを直した。layout から描いた図では、直した後が負けないと予測した。
test("評価器は #767-crossed の直した後を悪いと判定しない", () => {
  const { before, after } = pair("767-crossed");
  assert.notEqual(compare(after, before).better, "b", JSON.stringify({ before, after }));
});

// 予測が外れた所見: farTree では、#767 が u→t5 の折れ点を枠の上辺から 13px 持ち上げ、その先の斜線が u→t7 の斜線と
// 1px ほどの間隔で並んで 2 か所で交わる。直す前は交わらない。評価器はこの悪化を交差で拾い、直した後を悪いと判定する。
test("評価器は #767-far の直した後を、枠の線のそばの折れは減るが交差が増えるので悪いと判定する", () => {
  const { before, after } = pair("767-far");
  assert.deepEqual(compare(after, before), { better: "b", metric: "crossings" }, JSON.stringify({ before, after }));
  assert.ok(after.borderBends < before.borderBends, `borderBends: ${before.borderBends} -> ${after.borderBends}`);
});

// 対照: 同じ形状どうしは引き分け、左右を反転した形状は全指標が同じ値になる。何でも後を良いと言う評価器を落とす。
const mirror = (s) => {
  const flip = (p) => ({ ...p, x: -p.x });
  return {
    pos: Object.fromEntries(Object.entries(s.pos).map(([k, p]) => [k, flip(p)])),
    boxes: s.boxes.map(flip),
    edges: s.edges.map((e) => ({ ...e, points: e.points.map(flip) })),
  };
};
for (const p of pairs) {
  test(`評価器は #${p.id} の同じ形状を引き分けにし、左右の反転で値を変えない`, () => {
    for (const side of [p.before, p.after]) {
      const m = measure(shape(side));
      assert.deepEqual(compare(m, measure(shape(side))), { better: null, metric: null });
      assert.deepEqual(measure(shape(mirror(side))), m);
    }
  });
}
