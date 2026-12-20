// 同じノードだけを待たせるノードを縦に積み、列ごとに線を 1 本に束ねる配置 (layout.js の stacks)。
import { test } from "node:test";
import assert from "node:assert/strict";
import { NODE_H, NODE_W, scene } from "../src/layout.js";
import { measure } from "../src/quality.js";
import { cut } from "../src/stacks.js";
import { SEEDS, forSeeds, randomFigure } from "./random.js";
import { crossedTree, fanTree } from "./trees.js";

const VIEW = { width: 1288, height: 403 };
const fitted = (s, view) => Math.min(1, view.width / s.width, view.height / (s.height + (view.below ?? 0)));
const card = (p) => ({ left: p.x - NODE_W / 2, right: p.x + NODE_W / 2, top: p.y - NODE_H / 2, bottom: p.y + NODE_H / 2 });
const box = (b) => ({ left: b.x - b.width / 2, right: b.x + b.width / 2, top: b.y - b.height / 2, bottom: b.y + b.height / 2 });
const within = (p, q) => p.left >= q.left && p.right <= q.right && p.top >= q.top && p.bottom <= q.bottom;
const apart = (p, q) => p.left >= q.right || q.left >= p.right || p.top >= q.bottom || q.top >= p.bottom;

test("同じノードへ集まるノードの多い図は、縦に積んで全体表示の拡大率を 1.4 倍より大きくする", () => {
  const { tree, links, depth } = fanTree();
  const [flat, got] = [scene(tree, links, depth), scene(tree, links, depth, VIEW)];
  assert.ok(fitted(got, VIEW) > fitted(flat, VIEW) * 1.4, `${fitted(flat, VIEW)} -> ${fitted(got, VIEW)}`);
});

test("積んだ列は、列の下辺の中央から行き先へ線を 1 本だけ出し、どの元の辺もちょうど 1 本の線に入る", () => {
  const { tree, links, depth, sources } = fanTree();
  const { edges, stacks } = scene(tree, links, depth, VIEW);
  const into = edges.filter((e) => e.after === "sink");
  assert.deepEqual(into.flatMap((e) => e.stack ?? [e.before]).sort(), sources);
  for (const st of stacks) {
    const e = into.find((l) => l.stack?.includes(st.keys[0]));
    assert.deepEqual(e.stack, st.keys);
    assert.deepEqual(e.points[0], { x: st.x, y: st.y + st.height / 2 });
  }
});

test("種類の違う辺を持つノードは、同じ列に積まない", () => {
  const { tree, links, depth } = fanTree();
  const { stacks, edges } = scene(tree, links, depth, VIEW);
  assert.ok(stacks.length > 0 && stacks.every((st) => !st.keys.includes("f0")));
  assert.equal(edges.find((e) => e.before === "f0").kind, "edge");
  const laned = links.map((l) => ({ ...l, lane: l.before === "f3" ? "chain" : "" }));
  assert.ok(scene(tree, laned, depth, VIEW).stacks.every((st) => !st.keys.includes("f3")));
});

test("完了していないノードは、積んだ列の行き先に近い下へ寄せる", () => {
  const { tree, links, depth } = fanTree();
  const { stacks, pos } = scene(tree, links, depth, VIEW);
  const st = stacks.find((x) => x.keys.includes("f8"));
  assert.equal(pos.get("f8").y, Math.max(...st.keys.map((k) => pos.get(k).y)));
});

test("組は、列の数を増やさずに高さの差が 1 個以内になるよう分ける", () => {
  for (let n = 2; n <= 12; n++) {
    const group = Array.from({ length: n }, (_, i) => ({ key: `n${i}`, link: {} }));
    for (let high = 2; high <= 5; high++) {
      const sizes = cut([group], high).map((st) => st.keys.length);
      const singles = n - sizes.reduce((a, b) => a + b, 0);
      const all = [...sizes, ...Array(singles).fill(1)];
      assert.equal(all.length, Math.ceil(n / high), `n=${n} high=${high} ${all}`);
      assert.ok(Math.max(...all) - Math.min(...all) <= 1, `n=${n} high=${high} ${all}`);
    }
  }
});

test("100% で収まる図と、見える領域を渡さない図は積まない", () => {
  const { tree, links, depth } = fanTree();
  assert.deepEqual(scene(tree, links, depth).stacks, []);
  assert.deepEqual(scene(tree, links, depth, { width: 6000, height: 900 }).stacks, []);
});

test("ほかにも辺を持つノードは積まない", () => {
  const { tree, links, depth } = crossedTree();
  assert.deepEqual(scene(tree, links, depth, { width: 400, height: 400 }).stacks, []);
});

test("積んだ図の線は、縦に入り、ほかのカードの上を通らず、どのカードも辺の無いカードとして数えない", () => {
  const { tree, links, depth } = fanTree();
  const s = scene(tree, links, depth, VIEW);
  const m = measure(s);
  assert.deepEqual([m.overlap, m.nodeHits, m.crossings, m.slantEntries, m.isolatedInside], [0, 0, 0, 0, 0]);
  for (const e of s.edges) e.points.slice(1).forEach((p, i) => assert.ok(p.y > e.points[i].y, `${e.before}>${e.after} ${JSON.stringify(e.points)}`));
});

// withFan は乱択の図のノードへ、同じ枠のノードから集まる辺を足した図。
function withFan(r) {
  const fig = randomFigure(r, { cycles: r.bool(0.3) });
  const target = r.pick(fig.tree.nodes.filter((n) => fig.depth.get(n.key) > 0).map((n) => n.key).concat("new"));
  const parent = fig.tree.parentOf.get(target) ?? fig.tree.frames[0].key;
  const add = (key, depth) => {
    fig.tree.nodes.push({ key, state: r.bool() ? "completed" : "working" });
    fig.tree.parentOf.set(key, parent);
    fig.depth.set(key, depth);
  };
  if (target === "new") add("new", 1);
  for (let i = r.int(3, 10); i > 0; i--) {
    add(`s${i}`, 0);
    fig.links.push({ before: `s${i}`, after: target, kind: r.bool(0.8) ? "task" : "edge" });
  }
  return fig;
}

test("任意の図で、積んでもカードと枠は重ならず、列は親の枠に収まり、どの辺も 1 回だけ描かれ、拡大率は下がらない", () => {
  let stacked = 0;
  const seeds = SEEDS / 5;
  forSeeds(seeds, (r) => {
    const fig = withFan(r);
    const view = { width: r.int(300, 2500), height: r.int(200, 1200) };
    const input = `${JSON.stringify(view)} ${JSON.stringify({ links: fig.links, parentOf: [...fig.tree.parentOf], depth: [...fig.depth] })}`;
    const s = scene(fig.tree, fig.links, fig.depth, view);
    if (s.stacks.length > 0) stacked++;
    assert.ok(fitted(s, view) >= fitted(scene(fig.tree, fig.links, fig.depth), view) - 1e-6, input);
    const cards = fig.tree.nodes.map((n) => [n.key, card(s.pos.get(n.key))]);
    for (const [i, [a, p]] of cards.entries()) for (const [b, q] of cards.slice(i + 1)) assert.ok(apart(p, q), `${a} と ${b} が重なる ${input}`);
    for (const st of s.stacks) {
      for (const [k, c] of cards) assert.ok(st.keys.includes(k) ? within(c, box(st)) : apart(c, box(st)), `${k} と列 ${st.keys} ${input}`);
      assert.ok(within(box(st), box(s.boxes.get(fig.tree.parentOf.get(st.keys[0])))), `列 ${st.keys} が枠の外 ${input}`);
    }
    const drawn = s.edges.flatMap((e) => (e.stack ?? [e.before]).map((k) => `${k}>${e.after}`)).sort();
    assert.deepEqual(drawn, fig.links.map((l) => `${l.before}>${l.after}`).sort(), input);
    // 待ちの輪の辺 (段が下へ進まない辺) のほかは、行き先を越えて戻らない。
    for (const e of s.edges.filter((l) => fig.depth.get(l.after) > fig.depth.get(l.before))) {
      e.points.slice(1).forEach((p, i) => assert.ok(p.y >= e.points[i].y, `${e.before}>${e.after} ${JSON.stringify(e.points)} ${input}`));
    }
  });
  assert.ok(stacked > seeds / 4, `積んだ図が ${stacked} 個しか無い`);
});
