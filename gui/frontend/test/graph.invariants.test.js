import { test } from "node:test";
import assert from "node:assert/strict";
import { Graph } from "../src/graph.js";
import { SEEDS, forSeeds } from "./random.js";

const node = (key, extra = {}) => ({ key, kind: "task", state: "pending", title: key, live: true, depth: 0, downstream: 0, parked: 0, memos: [], blocked_by: [], deadlock: false, halted: false, stuck: false, endpoint: true, ...extra });

// longest は keys の段を、edges ([before, after]) をたどった最長の深さ (根が 0) で数える。edges は輪を持たない。
function longest(keys, edges) {
  const depth = new Map(keys.map((k) => [k, 0]));
  for (let round = 0; round < keys.length; round++) {
    for (const [a, b] of edges) depth.set(b, Math.max(depth.get(b), depth.get(a) + 1));
  }
  return depth;
}

// randomData は乱択の DAG と、バイナリが組むのと同じ形の folded を返す。folded は完了を隠したノードと、
// 完了のノードだけを通り抜けて見えるノードどうしを結ぶ辺と、その図で数え直した段。
function randomData(r) {
  const n = r.int(1, 9);
  const keys = Array.from({ length: n }, (_, i) => `N${i}`);
  const edges = [];
  for (let i = 0; i < n; i++) for (let j = i + 1; j < n; j++) if (r.bool(0.3)) edges.push([keys[i], keys[j]]);
  const completed = new Set(keys.filter(() => r.bool(0.4)));
  const full = longest(keys, edges);
  const nodes = r.shuffle(keys).map((k) => node(k, { depth: full.get(k), state: completed.has(k) ? "completed" : "pending" }));
  const visible = keys.filter((k) => !completed.has(k));
  // through は from から完了のノードだけを 1 つ以上通り抜けて着く見えるノード。
  const through = (from) => {
    const out = new Set();
    const stack = edges.filter(([a, b]) => a === from && completed.has(b)).map(([, b]) => b);
    const seen = new Set();
    while (stack.length > 0) {
      const k = stack.pop();
      if (seen.has(k)) continue;
      seen.add(k);
      for (const [a, b] of edges) {
        if (a !== k) continue;
        if (completed.has(b)) stack.push(b);
        else out.add(b);
      }
    }
    return out;
  };
  const foldedLinks = visible.flatMap((a) => [...through(a)].map((b) => ({ before: a, after: b, via: ["?"] })));
  const shown = [...edges.filter(([a, b]) => !completed.has(a) && !completed.has(b)), ...foldedLinks.map((l) => [l.before, l.after])];
  const folded = longest(visible, shown);
  return {
    nodes,
    links: edges.map(([before, after]) => ({ before, after, kind: "task" })),
    folded: { nodes: visible.map((key) => ({ key, depth: folded.get(key) })), links: foldedLinks },
  };
}

// view の辺の両端は、完了を出すか隠すかに依らず view.nodes にあり、段 (depth) を持つ。folded の無い JSON と
// folded.nodes の無い JSON (古いバイナリ) でも同じ。端の欠けた辺は描くときに位置を引けず、図の描画が落ちる。
test("view: 完了の表示と folded の有無に依らず、辺の両端は view のノードにあり段を持つ", () => {
  forSeeds(SEEDS, (r) => {
    const data = randomData(r);
    const variant = r.pick(["folded", "none", "links-only"]);
    if (variant === "none") delete data.folded;
    if (variant === "links-only") data.folded = { links: data.folded.links };
    const input = JSON.stringify({ variant, data });
    for (const showCompleted of [true, false]) {
      const { nodes, links, depth } = new Graph(data).view(showCompleted);
      const keys = new Set(nodes.map((n) => n.key));
      for (const l of links) {
        assert.ok(keys.has(l.before) && keys.has(l.after), `${l.before}>${l.after} の端が nodes に無い showCompleted=${showCompleted} ${input}`);
        assert.ok(depth.has(l.before) && depth.has(l.after), `${l.before}>${l.after} の端に段が無い showCompleted=${showCompleted} ${input}`);
      }
    }
  });
});

// 完了を隠した図の段は 0 から最大まで欠番が無く、描く辺はどれも段を下へ進む。段が空くと、空いた段をまたぐ辺の
// 端が 1 点に集まる (#395、#413)。
test("view: 完了を隠した図の段は 0 から最大まで欠番が無く、描く辺はどれも段を下へ進む (#395)", () => {
  forSeeds(SEEDS, (r) => {
    const data = randomData(r);
    const { nodes, links, depth } = new Graph(data).view(false);
    const input = JSON.stringify(data);
    assert.deepEqual(new Set(nodes.map((n) => n.key)), new Set(data.folded.nodes.map((n) => n.key)), input);
    const levels = new Set(depth.values());
    for (let d = 0; d < levels.size; d++) assert.ok(levels.has(d), `段 ${d} が欠ける ${JSON.stringify([...depth])} ${input}`);
    for (const l of links) assert.ok(depth.get(l.after) > depth.get(l.before), `${l.before}>${l.after} ${JSON.stringify([...depth])} ${input}`);
  });
});
