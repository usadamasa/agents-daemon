import { test } from "node:test";
import assert from "node:assert/strict";
import { NODE_H, layout, scene } from "../src/layout.js";
import { measure } from "../src/quality.js";
import { crossedTree, farTree, wideTree } from "./trees.js";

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

const spanOf = (boxes, key) => {
  const b = boxes.get(key);
  return { left: b.x - b.width / 2, right: b.x + b.width / 2 };
};

// 中身がどの辺ともつながらない区切りは、辺のある区切りのあいだに挟まれると、その塊の一部に読まれる (配置の評価の
// 較正で、人はつながらない箱を端に置く配置を選んだ)。
test("layout は中身がどの辺ともつながらない区切りを、兄弟の区切りの右端に置く", () => {
  const { tree, links, depth } = crossedTree();
  const { boxes } = layout(tree, links, depth);
  const windows = tree.frames.filter((f) => f.parent).map((f) => f.key);
  const g = spanOf(boxes, "\0s\0G");
  for (const w of windows.filter((k) => k !== "\0s\0G")) assert.ok(spanOf(boxes, w).right <= g.left, `${JSON.stringify(w)} ${JSON.stringify(spanOf(boxes, w))} G ${JSON.stringify(g)}`);
});

// 待ちの輪の辺 (段が下へ進まない辺) は dagre に渡さないので、dagre の graph の上ではその端のノードに辺が無い。
// それでも描く辺はあるので、つながらない区切りとして端へ寄せない。段を共有しない区切りは上下に積まれるので、
// どの区切りも段 1 に箱を持たせる。
test("layout は待ちの輪の辺だけを持つ区切りを、つながらない区切りとして扱わない", () => {
  const top = "\0s";
  const windows = ["A", "B", "C", "D"];
  const frames = [{ key: top, label: "session", level: "h2" }, ...windows.map((w) => ({ key: `${top}\0${w}`, label: w, level: "h3", parent: top }))];
  const members = [
    ["c0", 1, "C"],
    ["b0", 1, "B"],
    ["a0", 0, "A"],
    ["a1", 1, "A"],
    ["d0", 0, "D"],
    ["d1", 1, "D"],
  ];
  const links = [
    ["a0", "a1"],
    ["b0", "a0"],
    ["d0", "d1"],
  ].map(([before, after]) => ({ before, after, kind: "edge" }));
  const tree = { nodes: members.map(([key]) => ({ key })), frames, parentOf: new Map(members.map(([key, , w]) => [key, `${top}\0${w}`])) };
  const { boxes } = layout(tree, links, new Map(members.map(([key, d]) => [key, d])));
  const c = spanOf(boxes, `${top}\0C`);
  for (const w of ["A", "B", "D"]) assert.ok(spanOf(boxes, `${top}\0${w}`).right <= c.left, `${w} ${JSON.stringify(spanOf(boxes, `${top}\0${w}`))} C ${JSON.stringify(c)}`);
});

// 辺のある箱と同じ区切りにいる辺の無い箱は、区切りの外へ出せない。左右を辺のある箱に挟まれたときだけ、区切りの
// いちばん下の段へ沈める。挟まれていない箱まで沈めると、区切りが横に広がって図全体の並びが組み替わる
// (配置の評価で、人は crossedTree の lone で沈めた配置を、farTree で沈めない配置を選んだ)。
test("layout は辺のある箱に左右を挟まれた辺の無い箱を、同じ区切りのいちばん下の段へ沈める", () => {
  const { tree, links, depth } = crossedTree({ lone: true });
  const { pos } = layout(tree, links, depth);
  assert.equal(pos.get("lane2").y, pos.get("lane1").y);
});

test("layout は挟まれていない辺の無い箱を沈めない", () => {
  const { tree, links, depth } = farTree();
  const { pos } = layout(tree, links, depth);
  assert.equal(pos.get("h").y, pos.get("a").y);
});

const fitted = (s, view) => Math.min(1, view.width / s.width, view.height / (s.height + (view.below ?? 0)));

test("layout は窓に収まらない横長の図で、つながらない区切りを辺のある区切りの下へ折り返し、全体表示の拡大率を上げる", () => {
  const { tree, links, depth, loners, linkedWindows } = wideTree();
  const view = { width: 1288, height: 420 };
  const flat = layout(tree, links, depth);
  const got = layout(tree, links, depth, view);
  assert.ok(fitted(got, view) > fitted(flat, view) * 1.5, `${fitted(flat, view)} -> ${fitted(got, view)}`);
  const bottom = Math.max(...linkedWindows.map((w) => got.boxes.get(w).y + got.boxes.get(w).height / 2));
  for (const w of loners) assert.ok(got.boxes.get(w).y - got.boxes.get(w).height / 2 >= bottom, w);
  // 1 行に収まるなら行を増やさない。
  assert.equal(new Set(loners.map((w) => Math.round(got.boxes.get(w).y))).size, 1);
});

test("layout は 100% で窓に収まる図のつながらない区切りを折り返さない", () => {
  const { tree, links, depth } = wideTree();
  const flat = layout(tree, links, depth);
  const got = layout(tree, links, depth, { width: 5000, height: 800 });
  assert.deepEqual([...got.pos].map(([k, p]) => [k, p.x, p.y]), [...flat.pos].map(([k, p]) => [k, p.x, p.y]));
});

// below は図の下に並ぶ枠の高さ。高さで拡大率が決まる窓では、折り返して高さを増やすと図が小さくなる。
test("layout は図の下に並ぶ枠の高さも数えて、拡大率が下がる折り返しを選ばない", () => {
  const { tree, links, depth, loners } = wideTree();
  const rows = (view) => new Set(["f0", ...loners.map((w) => `n${w.split("\0").at(-1)}`)].map((k) => Math.round(layout(tree, links, depth, view).pos.get(k).y))).size;
  assert.equal(rows({ width: 4000, height: 600, below: 0 }), 2);
  assert.equal(rows({ width: 4000, height: 600, below: 400 }), 1);
});

// つながらない区切りが同じ段から居なくなると、隣の段への辺の中の点が 1 つになり、行き先へ寝たまま入る。
// dagre の端は箱の横の縁に乗ることがあるので、箱の縁を越えて戻る線になっていないことも確かめる。
test("scene は折り返した図で、1 つの箱に集まる辺を縦に入れ、点列を下へだけ進める", () => {
  const { tree, links, depth } = wideTree();
  const s = scene(tree, links, depth, { width: 1288, height: 420 });
  assert.equal(measure(s).slantEntries, 0);
  for (const e of s.edges) e.points.slice(1).forEach((p, i) => assert.ok(p.y > e.points[i].y, `${e.before}>${e.after} ${JSON.stringify(e.points)}`));
});

// 人の評価で、折り返しの無い farTree は中の点を分けない線が選ばれた。
test("scene は折り返さない図の辺の点を増やさない", () => {
  const { tree, links, depth } = farTree();
  const counts = (s) => s.edges.map((e) => e.points.length);
  const { g } = layout(tree, links, depth);
  assert.deepEqual(counts(scene(tree, links, depth, { width: 6000, height: 6000 })), links.map((l) => g.edge(l.before, l.after).points.length));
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
