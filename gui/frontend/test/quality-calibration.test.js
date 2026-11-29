// 評価器の判定を、人の目隠しの判定 (fixtures/quality/judgments.json、較正の組は calibration.json) と突き合わせる。
// 食い違う組は KNOWN に名前で持つ。指標や compare を変えて一致が増えたら KNOWN から外し、新しく食い違ったら落とす。
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { compare, compareShape, measure } from "../src/quality.js";
import { thaw } from "./quality-cases.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const read = (f) => JSON.parse(fs.readFileSync(path.join(here, "fixtures", "quality", f), "utf8"));
const pairs = read("calibration.json");
const judgments = read("judgments.json");

// 人と食い違う組 (2026-11-29 の 1 回目と 2 回目の較正)。同じ種類の食い違いが 2 組以上同じ向きに出ていないか、
// 同じ組の判定が割れているので、順位を変えていない。
const KNOWN = [
  // 人は差を見なかった。評価器は途中の折れ点が枠の線のそばにあることで後者を良いとする。
  "synthetic-far-bend-off-line",
  // 込み入った図の 1 本だけを縦で入れた組で、人は差を見なかった。評価器は寝て入る辺の数で後者を良いとする。
  // 寝て入る辺だけを変えたほかの組では、人は 5 組とも縦で入るほうを選んだ。
  "synthetic-far-vertical-entry",
  // 人は 1 回目に横が 12% 長くても折れの少ない後者を選び、左右反転の再出題では前者を選んだ。
  "conflict-travel-bends",
  // 人は横が 1.5 倍でも折れの少ない後者を選んだ。2.5 倍と 4 倍では近いほうを選んだ。
  "synthetic-travel-bends-1.5x",
  // 4 回目: 人は読みやすさに差を見なかったが、図の形の問いでは「どの辺ともつながらない箱が中央にある」ことを理由に
  // 後者を選んだ。5 回目の左右反転の再出題では、読みやすさの問いでも後者を選んだ。評価器は isolatedInside で後者を良いとする。
  "conflict-aspect-real",
  // 3 回目 (1.6〜2.4 倍と、1.5 倍・2.5 倍の再出題)。判定者は途中で基準を変えたと述べている。前半の 4 組は図全体の
  // 横幅で選び (1.8 倍の組に「線のジグザグより図全体が横長なのが気になる」とコメント)、後半の 3 組は読みやすさで
  // 「差は無い」とした。1.6 倍は横に長いほうを選んだ。
  "synthetic-travel-bends-1.6x",
  "synthetic-travel-bends-2.4x",
  "repeat-synthetic-travel-bends-1.5x",
  "repeat-synthetic-travel-bends-2.5x",
  // lane2 の案の比較。farTree の h を区切りの下の段へ沈めると交差は 2 から 0 に減るが、区切りが横に広がって図全体の
  // 並びが組み替わり、人は沈めない配置を選んだ。評価器は交差で沈めた配置を良いとする。
  "lane2-far-sink",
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

// 図の形の問い (ノート PC の画面に出したとき形が気にならないのはどちらか) と compareShape が食い違う組。
const KNOWN_SHAPE = [
  // 16:10 から 169 と 64 ずれた組。人は差を見なかった。両方とも大きくずれている。
  "synthetic-aspect-12-chains-extreme",
  // 人は形でなく、どの辺ともつながらない箱が図の中央に置かれていることを理由に、ずれの大きいほうを選んだ。
  "conflict-aspect-real",
  // 5 回目。次の 2 組も、つながらない箱を外に置いてずれの大きくなったほうを、形の問いでも選んだ。
  "repeat-conflict-aspect-real",
  "synthetic-isolated-in-fan-extreme",
  // 縦横比の同じ組で、人は角に着かないほうを形の問いでも選んだ。
  "synthetic-corner-extreme",
  // lane2 の案の比較の 3 組。ずれの差が 7〜19 あるが、人は形に差を見なかった。
  "lane2-crossed-lone-sink",
  "lane2-crossed-lone-sink-vs-frame-end",
  "lane2-far-sink",
];

test("図の形の判定は、KNOWN_SHAPE の組を除いて人の判定と一致する", () => {
  const disagree = [];
  for (const p of pairs) {
    const shape = judgments[p.id]?.at(-1).shape;
    if (!shape) continue;
    const v = compareShape(measure(thaw(p.b)), measure(thaw(p.a)));
    const machine = v.better === null ? "same" : v.better === "a" ? "b" : "a";
    if (shape !== machine) disagree.push(p.id);
  }
  assert.deepEqual(disagree.sort(), [...KNOWN_SHAPE].sort());
});

test("較正の記録はどの組にも答えがある", () => {
  assert.deepEqual(pairs.map((p) => p.id).filter((id) => !judgments[id]), []);
});
