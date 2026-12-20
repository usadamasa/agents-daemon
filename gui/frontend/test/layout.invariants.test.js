import { test } from "node:test";
import assert from "node:assert/strict";
import { MARGIN_X, MARGIN_Y, NODE_H, NODE_W, layout } from "../src/layout.js";
import { fitEdges } from "../src/ports.js";
import { SEEDS, forSeeds, randomFigure } from "./random.js";

const EPS = 1e-6;

const rect = (b) => ({ left: b.x - b.width / 2, right: b.x + b.width / 2, top: b.y - b.height / 2, bottom: b.y + b.height / 2 });
const describe = (fig) => JSON.stringify({ frames: fig.tree.frames.map((f) => [f.key, f.parent]), parentOf: [...fig.tree.parentOf], links: fig.links.map((l) => [l.before, l.after]), depth: [...fig.depth] });

// 待ちの輪を含む任意の図で、layout は投げずに全部のノードを置き、両端のある辺はどれも dagre の辺か、箱の中心どうしを
// 結ぶ辺 (back) のどちらか 1 つにだけ出る。段が下へ進まない辺を dagre に渡すと layout が落ち、図が更新されなくなる (#533)。
test("layout: 待ちの輪を含む任意の図で投げず、どの辺も dagre の辺か back のどちらか 1 つにだけ出る (#533)", () => {
  forSeeds(SEEDS, (r) => {
    const fig = randomFigure(r, { cycles: true });
    const input = describe(fig);
    let got;
    assert.doesNotThrow(() => {
      got = layout(fig.tree, fig.links, fig.depth);
    }, input);
    const { g, pos, back } = got;
    for (const n of fig.tree.nodes) assert.ok(Number.isFinite(pos.get(n.key)?.x) && Number.isFinite(pos.get(n.key)?.y), `${n.key} ${input}`);
    for (const l of fig.links) {
      const inBack = back.filter((b) => b.before === l.before && b.after === l.after).length;
      assert.equal((g.hasEdge(l.before, l.after) ? 1 : 0) + inBack, 1, `${l.before}>${l.after} ${input}`);
    }
  });
});

// 任意の図で、同じ親の枠どうしの矩形は重ならず、ノードの箱は親の枠の中に収まる (#766 で枠を寄せた後も)。
test("layout: 任意の図で、兄弟の枠の矩形は重ならず、ノードの箱は親の枠に収まる (#766)", () => {
  forSeeds(SEEDS, (r) => {
    const fig = randomFigure(r);
    const input = describe(fig);
    const { pos, boxes } = layout(fig.tree, fig.links, fig.depth);
    const frames = fig.tree.frames;
    for (const [i, f] of frames.entries()) {
      for (const h of frames.slice(i + 1)) {
        if (f.parent !== h.parent) continue;
        const [p, q] = [rect(boxes.get(f.key)), rect(boxes.get(h.key))];
        const overlap = p.left < q.right && q.left < p.right && p.top < q.bottom && q.top < p.bottom;
        assert.ok(!overlap, `${JSON.stringify(f.key)} ${JSON.stringify(p)} と ${JSON.stringify(h.key)} ${JSON.stringify(q)} が重なる ${input}`);
      }
    }
    for (const [key, parent] of fig.tree.parentOf) {
      const [n, f] = [rect({ ...pos.get(key), width: NODE_W, height: NODE_H }), rect(boxes.get(parent))];
      assert.ok(n.left >= f.left && n.right <= f.right && n.top >= f.top && n.bottom <= f.bottom, `${key} が ${JSON.stringify(parent)} の外 ${input}`);
    }
  });
});

// oneLinkFigure は session の枠 1 つに区切りを k 個並べ、区切りをまたぐ辺を 1 本だけ張った図。ほかのノードは辺を持たず
// (段はバイナリの数え方で 0)、どれかの区切りに入る。ノード、区切り、辺の入力の順は混ぜる。
function oneLinkFigure(r) {
  const top = "\0rex:S";
  const windows = Array.from({ length: r.int(3, 6) }, (_, i) => `${top}\0W${i}`);
  const [from, to] = r.shuffle(windows);
  const members = [
    ["a", 0, from],
    ["u", 1, to],
  ];
  for (const w of windows) for (let i = r.int(w === from || w === to ? 0 : 1, 2); i > 0; i--) members.push([`${w.slice(-2)}x${i}`, 0, w]);
  return {
    tree: {
      nodes: r.shuffle(members).map(([key]) => ({ key })),
      frames: r.shuffle([{ key: top, label: "S", level: "h2" }, ...windows.map((key) => ({ key, label: key.slice(-2), level: "h3", parent: top }))]),
      parentOf: new Map(members.map(([key, , w]) => [key, w])),
    },
    links: [{ before: "a", after: "u", kind: "edge" }],
    depth: new Map(members.map(([key, d]) => [key, d])),
    from,
    to,
    windows,
  };
}

// 区切りをまたぐ辺が 1 本だけの図では、辺でつながる 2 つの区切りの間に、ほかの区切りを挟まない。挟むと線が間の区切りの
// 上を長く横切る (#766)。
test("layout: 区切りをまたぐ辺が 1 本の図で、辺でつながる区切りの間にほかの区切りを挟まない (#766)", () => {
  forSeeds(SEEDS, (r) => {
    const fig = oneLinkFigure(r);
    const { boxes } = layout(fig.tree, fig.links, fig.depth);
    const span = (key) => rect(boxes.get(key));
    const [left, right] = [span(fig.from), span(fig.to)].sort((p, q) => p.left - q.left);
    const between = fig.windows.filter((w) => {
      const s = span(w);
      return s.left >= left.right && s.right <= right.left;
    });
    const spans = fig.windows.map((w) => `${w.slice(-2)}[${Math.round(span(w).left)},${Math.round(span(w).right)}]`).join(" ");
    assert.deepEqual(between, [], `a=${fig.from.slice(-2)} u=${fig.to.slice(-2)} ${spans} ${describe(fig)}`);
  });
});

// crossFigure は session の枠に、送り元の区切りを k 個と受け手の区切りを 1 つ並べ、各送り元の鎖の末尾から受け手の
// 区切りの同じ段のノードへ 1 対 1 の辺を張った図。受け手を送り元の順に並べれば、この辺どうしの交差は無くなる。
function crossFigure(r) {
  const top = "\0rex:S";
  const k = r.int(2, 4);
  const sink = `${top}\0H`;
  const members = [];
  const inner = [];
  const sources = [];
  // 送り元の区切りは、長さの違う鎖の末尾から受け手へ辺を出す。鎖の途中のノードは区切りの中の別のノードへも辺を出す。
  for (let i = 0; i < k; i++) {
    const w = `${top}\0P${i}`;
    const len = r.int(0, 2);
    for (let d = 0; d <= len; d++) {
      members.push([`p${i}_${d}`, d, w]);
      if (d > 0) inner.push([`p${i}_${d - 1}`, `p${i}_${d}`]);
      if (d < len && r.bool(0.4)) {
        members.push([`q${i}_${d}`, d + 1, w]);
        inner.push([`p${i}_${d}`, `q${i}_${d}`]);
      }
    }
    sources.push(`p${i}_${len}`);
  }
  const depthOf = new Map(members.map(([key, d]) => [key, d]));
  const level = Math.max(...sources.map((s) => depthOf.get(s))) + 1;
  const targets = r.shuffle(Array.from({ length: k }, (_, i) => `t${i}`));
  members.push(...targets.map((key) => [key, level, sink]));
  const windows = [...new Set(members.map(([, , w]) => w))];
  return {
    tree: {
      nodes: r.shuffle(members).map(([key]) => ({ key })),
      frames: r.shuffle([{ key: top, label: "S", level: "h2" }, ...windows.map((key) => ({ key, label: key.slice(-2), level: "h3", parent: top }))]),
      parentOf: new Map(members.map(([key, , w]) => [key, w])),
    },
    links: r.shuffle([...inner, ...sources.map((s, i) => [s, targets[i]])].map(([before, after]) => ({ before, after, kind: "edge" }))),
    cross: sources.map((s, i) => ({ before: s, after: targets[i] })),
    depth: new Map(members.map(([key, d]) => [key, d])),
  };
}

// laneFigure は layout.test.js の crossedTree (#760 の実データの写し) を、入力の順を混ぜ、lane2 の段と辺を選び直し、
// 辺の無い箱を足して作り直した図。区切り H の lane1 は区切り W の wPR から、lane3 は区切り P の p1 から
// 辺を受け、どちらも同じ段にある。
function laneFigure(r) {
  const top = "\0s";
  const windows = ["P", "W", "S", "O", "H", "G"];
  const members = [
    ["p0", 0, "P"],
    ["w0", 0, "W"],
    ["p1", 1, "P"],
    ["s0", 0, "S"],
    ["wPR", 1, "W"],
    ["s1", 1, "S"],
    ["o0", 0, "O"],
    ["sPR", 2, "S"],
    ["pPR", 2, "P"],
    ["lane1", 2, "H"],
    ["lane3", 2, "H"],
    ["lane2", r.int(0, 1), "H"],
    ["g0", 0, "G"],
  ];
  for (let i = r.int(0, 3); i > 0; i--) members.push([`x${i}`, r.int(0, 2), r.pick(windows)]);
  const pairs = [
    ["wPR", "lane1"],
    ["s1", "sPR"],
    ["w0", "wPR"],
    ["p1", "pPR"],
    ["p1", "lane3"],
    ["s0", "s1"],
    ["p0", "p1"],
  ];
  if (members.find(([k]) => k === "lane2")[1] === 1) pairs.push(["o0", "lane2"]);
  return {
    tree: {
      nodes: r.shuffle(members).map(([key]) => ({ key })),
      frames: r.shuffle([{ key: top, label: "session", level: "h2" }, ...windows.map((w) => ({ key: `${top}\0${w}`, label: w, level: "h3", parent: top }))]),
      parentOf: new Map(members.map(([key, , w]) => [key, `${top}\0${w}`])),
    },
    links: r.shuffle(pairs).map(([before, after]) => ({ before, after, kind: "edge" })),
    cross: [
      { before: "wPR", after: "lane1" },
      { before: "p1", after: "lane3" },
    ],
    depth: new Map(members.map(([key, d]) => [key, d])),
  };
}

// 送り元から受け手の区切りの同じ段のノードへの 1 対 1 の辺は交差しない。受け手の左右の順は送り元の左右の順と一致する
// (#760)。
test("layout: 別々の区切りから 1 つの区切りの同じ段へ入る 1 対 1 の辺は、受け手の並びで交差しない (#760)", () => {
  forSeeds(SEEDS, (r) => {
    const fig = r.bool() ? crossFigure(r) : laneFigure(r);
    const { pos } = layout(fig.tree, fig.links, fig.depth);
    const bySource = [...fig.cross].sort((a, b) => pos.get(a.before).x - pos.get(b.before).x);
    const xs = bySource.map((l) => pos.get(l.after).x);
    assert.deepEqual(xs, [...xs].sort((a, b) => a - b), `${JSON.stringify(bySource.map((l) => [l.before, pos.get(l.before).x, l.after, pos.get(l.after).x]))} ${describe(fig)}`);
  });
});

// 待ちの輪を含む任意の図で、ノードの箱どうしは重ならない。箱は図の大きさ (width、height) の内側にあり、dagre の辺の
// 点列は余白 (MARGIN_X、MARGIN_Y) の内側に収まる。はみ出した点列は図の外へ切れて描かれる (#405)。
test("layout: 任意の図で、ノードの箱は重ならず、箱は図の内側に、辺の点列は余白の内側に収まる", () => {
  forSeeds(SEEDS, (r) => {
    const fig = randomFigure(r, { cycles: r.bool(0.3) });
    const input = describe(fig);
    const { g, pos, width, height } = layout(fig.tree, fig.links, fig.depth);
    const boxes = fig.tree.nodes.map((n) => [n.key, rect({ ...pos.get(n.key), width: NODE_W, height: NODE_H })]);
    for (const [i, [a, p]] of boxes.entries()) {
      assert.ok(p.left >= 0 && p.top >= 0 && p.right <= width && p.bottom <= height, `${a} ${JSON.stringify(p)} が ${width}x${height} の外 ${input}`);
      for (const [b, q] of boxes.slice(i + 1)) {
        const overlap = p.left < q.right && q.left < p.right && p.top < q.bottom && q.top < p.bottom;
        assert.ok(!overlap, `${a} と ${b} の箱が重なる ${input}`);
      }
    }
    for (const e of g.edges()) {
      for (const pt of g.edge(e).points) {
        const ok = pt.x >= MARGIN_X - EPS && pt.x <= width - MARGIN_X + EPS && pt.y >= MARGIN_Y - EPS && pt.y <= height - MARGIN_Y + EPS;
        assert.ok(ok, `${e.v}>${e.w} の点 ${JSON.stringify(pt)} が余白の外 (${width}x${height}) ${input}`);
      }
    }
  });
});

// depth に無いノードがあっても layout は投げない。段を 0 として扱い、dagre へ渡す辺とその段の決め方が揃う。
// dagre の辺の minlen を段が満たさないと layout が落ち、図が更新されなくなる。
test("layout: depth に段の無いノードを含む図でも投げない", () => {
  forSeeds(SEEDS, (r) => {
    const fig = randomFigure(r, { cycles: r.bool(0.3) });
    for (const n of fig.tree.nodes) if (r.bool(0.3)) fig.depth.delete(n.key);
    const input = describe(fig);
    assert.doesNotThrow(() => layout(fig.tree, fig.links, fig.depth), input);
  });
});

// loneFigure は randomFigure の図の session に、中身がどの辺ともつながらない区切りと、session へ直に入る辺の無い箱を足した図。
function loneFigure(r) {
  const fig = randomFigure(r, { cycles: r.bool(0.3) });
  const tops = fig.tree.frames.filter((f) => f.level === "h2").map((f) => f.key);
  for (let i = r.int(2, 8); i > 0; i--) {
    const top = r.pick(tops);
    const parent = r.bool(0.8) ? `${top}\0L${i}` : top;
    if (parent !== top) fig.tree.frames.push({ key: parent, label: `L${i}`, level: "h3", parent: top });
    for (let j = r.int(1, 2); j > 0; j--) {
      const key = `x${i}_${j}`;
      fig.tree.nodes.push({ key });
      fig.tree.parentOf.set(key, parent);
      fig.depth.set(key, 0);
    }
  }
  return { ...fig, tree: { ...fig.tree, nodes: r.shuffle(fig.tree.nodes), frames: r.shuffle(fig.tree.frames) } };
}

// 窓の大きさを渡して折り返した図でも、箱と兄弟の枠は重ならず、箱は親の枠に収まり、全体表示の拡大率は折り返さない図を
// 下回らない。
test("layout: つながらない区切りの多い図を窓に合わせて折り返しても、箱と枠は重ならず、拡大率は下がらない", () => {
  let folded = 0;
  // 1 つの図で折り返しの候補の数だけ配置するので、seed を減らす。
  const seeds = SEEDS / 5;
  forSeeds(seeds, (r) => {
    const fig = loneFigure(r);
    const view = { width: r.int(300, 2500), height: r.int(200, 1200), below: r.bool() ? r.int(0, 400) : 0 };
    const input = `${JSON.stringify(view)} ${describe(fig)}`;
    const flat = layout(fig.tree, fig.links, fig.depth);
    const got = layout(fig.tree, fig.links, fig.depth, view);
    const fitted = (s) => Math.min(1, view.width / s.width, view.height / (s.height + view.below));
    assert.ok(fitted(got) >= fitted(flat) - EPS, `${fitted(flat)} -> ${fitted(got)} ${input}`);
    if (fitted(got) > fitted(flat) + EPS) folded++;
    const apart = (p, q) => p.left >= q.right || q.left >= p.right || p.top >= q.bottom || q.top >= p.bottom;
    const nodes = fig.tree.nodes.map((n) => [n.key, rect({ ...got.pos.get(n.key), width: NODE_W, height: NODE_H })]);
    for (const [i, [a, p]] of nodes.entries()) for (const [b, q] of nodes.slice(i + 1)) assert.ok(apart(p, q), `${a} と ${b} が重なる ${input}`);
    for (const [i, f] of fig.tree.frames.entries()) {
      for (const h of fig.tree.frames.slice(i + 1)) {
        if (f.parent === h.parent) assert.ok(apart(rect(got.boxes.get(f.key)), rect(got.boxes.get(h.key))), `${JSON.stringify(f.key)} と ${JSON.stringify(h.key)} が重なる ${input}`);
      }
    }
    for (const [key, n] of nodes) {
      const f = rect(got.boxes.get(fig.tree.parentOf.get(key)));
      assert.ok(n.left >= f.left && n.right <= f.right && n.top >= f.top && n.bottom <= f.bottom, `${key} が枠の外 ${input}`);
    }
  });
  assert.ok(folded > seeds / 4, `折り返した図が ${folded} 個しか無い`);
});

// fakeGraph は fitEdges が読む dagre の graph の口だけを持つ写し。
const fakeGraph = (label, nodes, edges) => ({
  graph: () => label,
  nodes: () => [...nodes.keys()],
  node: (v) => nodes.get(v),
  edges: () => edges.map((_, i) => i),
  edge: (i) => edges[i],
});

// fitEdges は図を縮めず、辺の点列を余白の内側へ収め、ノードと点列を同じだけ動かす (相対の位置を変えない)。
test("fitEdges: 図を縮めず、点列を余白の内側に収め、ノードと点列を同じだけ動かす", () => {
  forSeeds(SEEDS, (r) => {
    const label = { width: r.int(2 * MARGIN_X, 2000), height: r.int(2 * MARGIN_Y, 1500) };
    const coord = () => ({ x: r.int(-500, 2500), y: r.int(-500, 2000) });
    const nodes = new Map(Array.from({ length: r.int(1, 5) }, (_, i) => [`n${i}`, coord()]));
    const edges = Array.from({ length: r.int(0, 5) }, () => ({ points: Array.from({ length: r.int(2, 5) }, coord) }));
    const before = { ...label };
    const input = JSON.stringify({ label, nodes: [...nodes], edges });
    const first = nodes.get("n0");
    const rel = (p) => ({ x: p.x - first.x, y: p.y - first.y });
    const relBefore = edges.map((e) => e.points.map(rel));
    fitEdges(fakeGraph(label, nodes, edges), MARGIN_X, MARGIN_Y);
    assert.ok(label.width >= before.width && label.height >= before.height, `縮んだ ${JSON.stringify(label)} ${input}`);
    for (const e of edges) {
      for (const p of e.points) {
        const ok = p.x >= MARGIN_X - EPS && p.x <= label.width - MARGIN_X + EPS && p.y >= MARGIN_Y - EPS && p.y <= label.height - MARGIN_Y + EPS;
        assert.ok(ok, `点 ${JSON.stringify(p)} が余白の外 ${JSON.stringify(label)} ${input}`);
      }
    }
    assert.deepEqual(edges.map((e) => e.points.map(rel)), relBefore, input);
  });
});
