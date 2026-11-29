// 配置の評価の図ごとに、今の指標と基準を並べ、compare の判定を出す。--write で今の値を基準に書く。
// 使い方: node gui/frontend/scripts/quality.mjs [--write]
import fs from "node:fs";
import { METRICS, compare, measure } from "../src/quality.js";
import { BASELINE, cases } from "../test/quality-cases.js";

const baseline = fs.existsSync(BASELINE) ? JSON.parse(fs.readFileSync(BASELINE, "utf8")) : {};
const now = Object.fromEntries(cases().map(([id, s]) => [id, measure(s)]));

for (const [id, m] of Object.entries(now)) {
  const base = baseline[id];
  if (!base) {
    console.log(`${id}: 基準なし ${JSON.stringify(m)}`);
    continue;
  }
  const { better, metric } = compare(m, base);
  const verdict = better === null ? "同じ" : better === "a" ? `良くなった (${metric})` : `悪くなった (${metric})`;
  const diff = METRICS.filter((k) => m[k] !== base[k]).map((k) => `${k} ${base[k]} -> ${m[k]}`);
  console.log(`${id}: ${verdict}${diff.length > 0 ? ` | ${diff.join(", ")}` : ""}`);
}

if (process.argv.includes("--write")) {
  fs.writeFileSync(BASELINE, `${JSON.stringify(now, null, 2)}\n`);
  console.log(`基準を書いた: ${BASELINE}`);
}
