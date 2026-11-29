// 人の評価の答えを、評価器の判定 (compare(b, a)) と突き合わせる。答えは ArtifactData の list に out_dir を付けて
// 保存した文書のファイル (<dir>/judgments/<token>.json) から読む。
// 使い方:
//   node gui/frontend/scripts/judge-score.mjs --key <key.json> --answers <dir> --pairs <calibration.json> [--record <judgments.json>]
//   node gui/frontend/scripts/judge-score.mjs --key <key.json> --answers <dir> --before <dump.json> --after <dump.json>
// --record は突き合わせた結果を較正の記録 (組の id ごとの答え) へ足す。終了コードは、食い違った組があれば 1。
import fs from "node:fs";
import path from "node:path";
import { compare, measure } from "../src/quality.js";
import { thaw } from "../test/quality-cases.js";

const arg = (name) => {
  const i = process.argv.indexOf(name);
  return i >= 0 ? process.argv[i + 1] : undefined;
};
const read = (f) => JSON.parse(fs.readFileSync(f, "utf8"));

const key = read(arg("--key"));
const scenes = new Map();
if (arg("--pairs")) {
  for (const p of read(arg("--pairs"))) scenes.set(p.id, { a: p.a, b: p.b });
} else {
  const before = read(arg("--before"));
  const after = read(arg("--after"));
  for (const id of Object.keys(after)) if (before[id]) scenes.set(id, { a: before[id], b: after[id] });
}

const dir = path.join(arg("--answers"), "judgments");
const rows = [];
for (const [token, k] of Object.entries(key.pairs)) {
  const file = path.join(dir, `${token}.json`);
  if (!fs.existsSync(file)) {
    rows.push({ id: k.id, missing: true });
    continue;
  }
  const doc = read(file);
  const ans = doc.data ?? doc;
  const right = k.left === "a" ? "b" : "a";
  const human = ans.choice === "same" ? null : ans.choice === "left" ? k.left : right;
  const s = scenes.get(k.id);
  const v = compare(measure(thaw(s.b)), measure(thaw(s.a)));
  const machine = v.better === null ? null : v.better === "a" ? "b" : "a";
  // 図の形 (縦横比) の問いは、aspect (16:10 からのずれ) の小さいほうと比べる。差が 5 未満なら同じとみなす。
  const toSide = (c) => (c === undefined ? undefined : c === "same" ? "same" : c === "left" ? k.left : right);
  const [aa, ab] = [measure(thaw(s.a)).aspect, measure(thaw(s.b)).aspect];
  const shapeMachine = Math.abs(aa - ab) < 5 ? "same" : aa < ab ? "a" : "b";
  rows.push({
    id: k.id,
    human: human ?? "same",
    machine: machine ?? "same",
    metric: v.metric,
    agree: human === machine,
    shape: toSide(ans.shape),
    shapeMachine,
    aspect: [aa, ab],
    traceCorrect: ans.trace === k.answer,
    tracedSide: k.traced === "left" ? k.left : right,
    traceMs: ans.traceMs,
    felt: ans.felt,
    choiceMs: ans.choiceMs,
    at: ans.at,
    comments: (ans.comments ?? []).map((c) => ({ side: c.side === "left" ? k.left : right, x: c.x, y: c.y, text: c.text })),
  });
}

for (const r of rows) {
  if (r.missing) console.log(`${r.id}: 答えなし`);
  else console.log(`${r.id}: 人=${r.human} 評価器=${r.machine}${r.metric ? ` (${r.metric})` : ""} ${r.agree ? "一致" : "食い違い"} | たどる問い ${r.traceCorrect ? "正解" : "不正解"} (${r.tracedSide} 側、${r.traceMs}ms) 気分 ${r.felt}`);
  if (r.shape) console.log(`  図の形: 人=${r.shape} 縦横比=${r.shapeMachine} (16:10 からのずれ a ${r.aspect[0]} / b ${r.aspect[1]}) ${r.shape === r.shapeMachine ? "一致" : "食い違い"}`);
  for (const c of r.comments ?? []) console.log(`  コメント ${c.side} (${c.x}, ${c.y}): ${c.text}`);
}
const answered = rows.filter((r) => !r.missing);
console.log(`一致 ${answered.filter((r) => r.agree).length} / ${answered.length}、答えなし ${rows.length - answered.length}`);

const record = arg("--record");
if (record) {
  const old = fs.existsSync(record) ? read(record) : {};
  for (const r of answered) {
    const { id, agree, machine, metric, shapeMachine, aspect, ...rest } = r;
    old[id] = [...(old[id] ?? []), { ...rest, seed: key.seed }];
  }
  fs.writeFileSync(record, `${JSON.stringify(old, null, 2)}\n`);
}
process.exit(answered.some((r) => !r.agree) ? 1 : 0);
