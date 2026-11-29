// 評価器の判定を、人の目隠しの判定 (fixtures/quality/judgments.json、較正の組は calibration.json) と突き合わせる。
// 食い違う組は KNOWN に名前で持つ。指標や compare を変えて一致が増えたら KNOWN から外し、新しく食い違ったら落とす。
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { compare, measure } from "../src/quality.js";
import { thaw } from "./quality-cases.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const read = (f) => JSON.parse(fs.readFileSync(path.join(here, "fixtures", "quality", f), "utf8"));
const pairs = read("calibration.json");
const judgments = read("judgments.json");

// 2026-11-29 の最初の較正で人と食い違った組。どれも同じ種類の食い違いが 1 組だけなので、順位は変えていない。
const KNOWN = [
  // 人は差を見なかった。評価器は途中の折れ点が枠の線のそばにあることで後者を良いとする。
  "synthetic-far-bend-off-line",
  // 人は差を見なかった。評価器は縦の区間を足した分の折れで前者を良いとする。
  "synthetic-far-vertical-entry",
  // 人は横が 12% 長くても折れの少ない後者を選んだ。評価器は横の移動量で前者を良いとする。
  "conflict-travel-bends",
];

test("評価器は較正の組で、KNOWN の組を除いて人の判定と一致する", () => {
  const disagree = [];
  for (const p of pairs) {
    const history = judgments[p.id];
    if (!history) continue;
    const human = history.at(-1).human;
    const v = compare(measure(thaw(p.b)), measure(thaw(p.a)));
    const machine = v.better === null ? "same" : v.better === "a" ? "b" : "a";
    if (human !== machine) disagree.push(p.id);
  }
  assert.deepEqual(disagree.sort(), [...KNOWN].sort());
});

test("較正の記録はどの組にも答えがある", () => {
  assert.deepEqual(pairs.map((p) => p.id).filter((id) => !judgments[id]), []);
});
