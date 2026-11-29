import { test } from "node:test";
import assert from "node:assert/strict";
import { NODE_H, layout, scene } from "../src/layout.js";
import { crossedTree, farTree } from "./trees.js";

// 2 本の線は同じ高さの水平線で重なって交わるので、点列の線分の交差では判定できない。受ける側の左右の順で確かめる。
for (const lone of [false, true]) {
  test(`layout は同じ区切りの隣どうしのノードを、入ってくる辺が交差しない順に並べる (lone=${lone})`, () => {
    const { tree, links, depth } = crossedTree({ lone });
    const { pos } = layout(tree, links, depth);
    assert.ok(pos.get("p1").x < pos.get("wPR").x, `p1=${pos.get("p1").x} wPR=${pos.get("wPR").x}`);
    assert.ok(pos.get("lane3").x < pos.get("lane1").x, `lane3=${pos.get("lane3").x} lane1=${pos.get("lane1").x}`);
  });
}

test("layout は辺でつながる隣の段の区切りどうしの間に、ほかの区切りを挟まない", () => {
  const { tree, links, depth, frameOf, windows } = farTree();
  const { boxes } = layout(tree, links, depth);
  const span = (key) => {
    const b = boxes.get(key);
    return { left: b.x - b.width / 2, right: b.x + b.width / 2 };
  };
  const [from, to] = [span(frameOf("a")), span(frameOf("u"))].sort((p, q) => p.left - q.left);
  const between = windows.filter((w) => {
    const s = span(w);
    return s.left >= from.right && s.right <= to.left;
  });
  assert.deepEqual(between, [], `gh=${JSON.stringify(span(frameOf("a")))} uc=${JSON.stringify(span(frameOf("u")))}`);
});

// 区切りを寄せると、段を共有しない区切りどうしが同じ横の範囲で上下に積まれる。積んだ区切りの矩形が重ならないことを確かめる。
test("layout は区切りを寄せても、兄弟の区切りの矩形を重ねない", () => {
  const { tree, links, depth, windows } = farTree();
  const { boxes } = layout(tree, links, depth);
  const rect = (key) => {
    const b = boxes.get(key);
    return { key, left: b.x - b.width / 2, right: b.x + b.width / 2, top: b.y - b.height / 2, bottom: b.y + b.height / 2 };
  };
  const rects = windows.map(rect);
  for (const [i, p] of rects.entries()) {
    for (const q of rects.slice(i + 1)) {
      const overlap = p.left < q.right && q.left < p.right && p.top < q.bottom && q.top < p.bottom;
      assert.ok(!overlap, `${JSON.stringify(p)} ${JSON.stringify(q)}`);
    }
  }
});

// scene は描く形状そのもの。待ちの輪の辺も含め、どの辺も端をノードの下辺・上辺に置き、端の隣の点を枠の上下の線に
// 残さない (spreadPorts に枠と pad を渡した結果)。
test("scene は待ちの輪の辺も含めて全部の辺を返し、端をノードの下辺と上辺に置き、端の隣の点を枠の線から離す", () => {
  const { tree, links, depth } = farTree();
  const cyclic = [...links, { before: "p55", after: "u", kind: "edge" }];
  const { pos, boxes, edges } = scene(tree, cyclic, depth);
  assert.deepEqual(
    edges.map((e) => `${e.before}>${e.after}:${e.kind}`).sort(),
    cyclic.map((l) => `${l.before}>${l.after}:${l.kind}`).sort(),
  );
  for (const e of edges) {
    const [first, last] = [e.points[0], e.points.at(-1)];
    assert.equal(first.y, pos.get(e.before).y + NODE_H / 2, `${e.before}>${e.after} start`);
    assert.equal(last.y, pos.get(e.after).y - NODE_H / 2, `${e.before}>${e.after} end`);
    for (const p of e.points.length >= 4 ? [e.points[1], e.points.at(-2)] : []) {
      for (const b of boxes.values()) {
        const onLine = Math.abs(p.x - b.x) <= b.width / 2 && [b.y - b.height / 2, b.y + b.height / 2].some((y) => Math.abs(p.y - y) < 0.5);
        assert.ok(!onLine, `${e.before}>${e.after} ${JSON.stringify(p)} on ${JSON.stringify(b)}`);
      }
    }
  }
});
