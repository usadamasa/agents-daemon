// 配置の評価の図ごとに、今の指標と基準を並べ、compare の判定を出す。--write で今の値を基準に書く。
// --deps <file> は `agents-daemon deps` の出力を、完了を隠した図と出した図で測って出す (基準とは比べない)。
// --dump <file> は図ごとの形状を JSON ({ id: 凍結した scene }) に書く。変更の前後で書き、judge-page.mjs で人の評価にかける。
// 使い方: node gui/frontend/scripts/quality.mjs [--write | --deps <file> | --dump <file>]
import fs from "node:fs";
import { METRICS, compare, measure } from "../src/quality.js";
import { BASELINE, cases, depsScene, freeze } from "../test/quality-cases.js";

const dumpAt = process.argv.indexOf("--dump");
if (dumpAt >= 0) {
  fs.writeFileSync(process.argv[dumpAt + 1], `${JSON.stringify(Object.fromEntries(cases().map(([id, s]) => [id, freeze(s)])))}\n`);
  process.exit(0);
}

const depsAt = process.argv.indexOf("--deps");
if (depsAt >= 0) {
  const data = JSON.parse(fs.readFileSync(process.argv[depsAt + 1], "utf8"));
  for (const showCompleted of [false, true]) console.log(`${showCompleted ? "完了を出す" : "完了を隠す"}: ${JSON.stringify(measure(depsScene(data, showCompleted)))}`);
  process.exit(0);
}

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
