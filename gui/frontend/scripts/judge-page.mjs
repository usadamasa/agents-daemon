// 人の評価のページを作る。同じグラフの 2 つの配置 (a、b) の組を、どちらがどちらか分からない形で 1 組ずつ見せ、
// 答えをページの db (collection "judgments") に残す。組と左右の対応と、たどる問いの正解は --key のファイルにだけ書く。
// 使い方:
//   node gui/frontend/scripts/judge-page.mjs --pairs <calibration.json> --out <page.html> --key <key.json> [--seed N]
//   node gui/frontend/scripts/judge-page.mjs --before <dump.json> --after <dump.json> --out ... --key ... [--seed N]
// --pairs は [{ id, a, b }] (a、b は凍結した scene)。--before と --after は quality.mjs --dump の出力で、
// 指標が変わった図だけを組にする (a が before)。
import fs from "node:fs";
import { findJumps, jumpPath } from "../src/jumps.js";
import { NODE_H, NODE_W } from "../src/layout.js";
import { measure } from "../src/quality.js";
import { thaw } from "../test/quality-cases.js";

// app.js の JUMP_R と JUMP_MARGIN と同じ値。描く線をアプリにそろえる。
const JUMP_R = 8;
const JUMP_MARGIN = 20;

const arg = (name) => {
  const i = process.argv.indexOf(name);
  return i >= 0 ? process.argv[i + 1] : undefined;
};
const read = (f) => JSON.parse(fs.readFileSync(f, "utf8"));

let pairs;
if (arg("--pairs")) {
  pairs = read(arg("--pairs"));
} else {
  const before = read(arg("--before"));
  const after = read(arg("--after"));
  pairs = Object.keys(after)
    .filter((id) => before[id] && JSON.stringify(measure(thaw(before[id]))) !== JSON.stringify(measure(thaw(after[id]))))
    .map((id) => ({ id, a: before[id], b: after[id] }));
}

let state = Number(arg("--seed") ?? Date.now()) >>> 0;
const seed = state;
const random = () => ((state = (state * 1664525 + 1013904223) >>> 0) / 2 ** 32);
const pick = (xs) => xs[Math.floor(random() * xs.length)];
const token = () => Array.from({ length: 10 }, () => "abcdefghijkmnpqrstuvwxyz23456789"[Math.floor(random() * 32)]).join("");

// view は描く形 (viewBox、箱、枠、線の d) を返す。ノードの名前は labels で匿名にする。
function view(s, labels) {
  const xs = [];
  const ys = [];
  const add = (l, t, r, b) => xs.push(l, r) && ys.push(t, b);
  for (const p of Object.values(s.pos)) add(p.x - NODE_W / 2, p.y - NODE_H / 2, p.x + NODE_W / 2, p.y + NODE_H / 2);
  for (const f of s.boxes) add(f.x - f.width / 2, f.y - f.height / 2, f.x + f.width / 2, f.y + f.height / 2);
  for (const e of s.edges) for (const p of e.points) add(p.x, p.y, p.x, p.y);
  const pad = 24;
  const [x0, y0] = [Math.min(...xs) - pad, Math.min(...ys) - pad];
  const [w, h] = [Math.max(...xs) - x0 + pad, Math.max(...ys) - y0 + pad];
  const jumps = findJumps(
    s.edges.map((e) => e.points),
    { radius: JUMP_R, margin: JUMP_MARGIN },
  );
  return {
    box: [Math.round(x0), Math.round(y0), Math.round(w), Math.round(h)],
    frames: [...s.boxes, ...(s.stacks ?? [])].map((f) => [f.x - f.width / 2, f.y - f.height / 2, f.width, f.height].map(Math.round)),
    nodes: Object.entries(s.pos).map(([k, p]) => [Math.round(p.x - NODE_W / 2), Math.round(p.y - NODE_H / 2), labels.get(k)]),
    paths: s.edges.map((e, i) => jumpPath(e.points, jumps[i], JUMP_R)),
  };
}

// question はたどる問い (from から矢印の向きにたどって to に着くか) と正解。半分は着く組、半分は着かない組を選ぶ。
function question(s) {
  const next = new Map();
  for (const e of s.edges) next.set(e.before, [...(next.get(e.before) ?? []), e.after]);
  const reach = (k) => {
    const seen = new Set();
    const stack = [...(next.get(k) ?? [])];
    while (stack.length > 0) {
      const v = stack.pop();
      if (seen.has(v)) continue;
      seen.add(v);
      stack.push(...(next.get(v) ?? []));
    }
    return seen;
  };
  const keys = Object.keys(s.pos);
  const from = pick(keys.filter((k) => next.has(k)));
  const yes = [...reach(from)].filter((k) => k !== from);
  const no = keys.filter((k) => k !== from && !yes.includes(k));
  const answer = no.length === 0 || (yes.length > 0 && random() < 0.5);
  return { from, to: pick(answer ? yes : no), answer };
}

const page = [];
const key = { seed, pairs: {} };
for (const p of [...pairs].sort(() => random() - 0.5)) {
  const t = token();
  const flip = random() < 0.5;
  const [left, right] = flip ? [p.b, p.a] : [p.a, p.b];
  const keys = Object.keys(p.a.pos).sort(() => random() - 0.5);
  const labels = new Map(keys.map((k, i) => [k, i < 26 ? String.fromCharCode(65 + i) : `Z${i - 25}`]));
  const q = question(p.a);
  const traced = random() < 0.5 ? "left" : "right";
  page.push({ token: t, left: view(left, labels), right: view(right, labels), traced, from: labels.get(q.from), to: labels.get(q.to) });
  key.pairs[t] = { id: p.id, left: flip ? "b" : "a", traced, answer: q.answer ? "yes" : "no" };
}

const html = fs.readFileSync(new URL("./judge-page.html", import.meta.url), "utf8").replace("__DATA__", JSON.stringify(page).replaceAll("<", "\\u003c"));
fs.writeFileSync(arg("--out"), html);
fs.writeFileSync(arg("--key"), `${JSON.stringify(key, null, 2)}\n`);
console.log(`${page.length} 組 seed=${seed}`);
