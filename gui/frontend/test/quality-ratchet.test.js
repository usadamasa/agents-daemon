// 今の配置の指標を図ごとの基準 (fixtures/quality/baseline.json) と比べる。悪くなったら落とす。
// 良くなったときも落とし、基準の書き換え (`node gui/frontend/scripts/quality.mjs --write`) を求める。書き換えは
// 人の評価で良くなったと確かめてから行う (.claude/skills/evaluating-graph-layout)。
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import { compare, measure } from "../src/quality.js";
import { BASELINE, cases } from "./quality-cases.js";

const baseline = JSON.parse(fs.readFileSync(BASELINE, "utf8"));

for (const [id, s] of cases()) {
  test(`配置の指標は ${id} の基準から変わらない`, () => {
    const now = measure(s);
    const base = baseline[id];
    assert.ok(base, `${id} の基準が無い`);
    const verdict = compare(now, base);
    assert.notEqual(verdict.better, "b", `${id} は ${verdict.metric} で悪くなった: ${JSON.stringify({ base, now })}`);
    const changed = verdict.better === null ? "比べる順に入らない値が変わった" : `${verdict.metric} で良くなった`;
    assert.deepEqual(now, base, `${id} は ${changed}。人の評価を経て基準を書き換える`);
  });
}

test("基準には測る図だけがある", () => {
  assert.deepEqual(Object.keys(baseline).sort(), cases().map(([id]) => id).sort());
});
