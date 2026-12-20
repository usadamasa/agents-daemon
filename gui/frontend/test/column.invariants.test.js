import { test } from "node:test";
import assert from "node:assert/strict";
import { GROUP_W, TONES, fitGroups, fitLimit, frameTree, groupHeight, groupSize, heads, partition, placeGroups, placeRefs, rexTones } from "../src/column.js";
import { SEEDS, forSeeds } from "./random.js";

// randomGroups は placeGroups に渡す枠の並び (カードの数と小見出しの有無)。
function randomGroups(r, max = 10) {
  return Array.from({ length: r.int(0, max) }, () => ({
    nodes: Array.from({ length: r.int(1, 6) }, (_, i) => ({ key: String(i) })),
    parts: r.bool() ? [{ label: "w", nodes: [] }] : [],
  }));
}

// placeGroups は groups と同じ順に左上を返し、置いた枠どうしは重ならない。行の先頭でない枠は、右端に左の余白を
// 足しても limit を超えない。bottom と right は全部の枠の下端と右端以上。枠が重なるとカードが重なって読めない。
test("placeGroups: 枠は読む順に置かれて重ならず、行の先頭以外は limit を超えず、bottom と right は全部の枠を含む", () => {
  forSeeds(SEEDS * 3, (r) => {
    const groups = randomGroups(r);
    const left = r.int(0, 100);
    const top = r.int(0, 500);
    const limit = r.int(0, 3000);
    const { places, right, bottom } = placeGroups(groups, left, top, limit);
    const input = JSON.stringify({ groups: groups.map((g) => [g.nodes.length, g.parts.length]), left, top, limit, places });
    assert.equal(places.length, groups.length, input);
    const rects = places.map((p, i) => ({ ...p, w: GROUP_W, h: groupHeight(groups[i].nodes.length, heads(groups[i])) }));
    for (const [i, a] of rects.entries()) {
      assert.ok(a.x >= left && a.y >= top, `${i} が左上の外 ${input}`);
      const prev = rects[i - 1];
      // 読む順: 同じ行なら右へ、次の行なら下へ進む。
      if (prev) assert.ok((a.y === prev.y && a.x > prev.x) || (a.y > prev.y && a.x === left), `${i} が読む順でない ${input}`);
      if (a.x > left) assert.ok(a.x + GROUP_W + left <= limit, `${i} が limit を超える ${input}`);
      assert.ok(bottom >= a.y + a.h && right >= a.x + a.w, `${i} が bottom か right の外 ${input}`);
      for (const [j, b] of rects.slice(i + 1).entries()) {
        const overlap = a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
        assert.ok(!overlap, `${i} と ${i + 1 + j} が重なる ${input}`);
      }
    }
  });
});

const STATES = ["pending", "in_progress", "working", "idle", "exited", "completed"];

// randomBoard は依存図のノードと辺。ノードはタスク、セッション、issue / PR の参照を混ぜ、rex の置き場を持つものと
// 持たないものを混ぜる。辺は両端がノードにあるものだけ。
function randomBoard(r) {
  const nodes = Array.from({ length: r.int(1, 12) }, (_, i) => {
    const kind = r.pick(["task", "task", "session", "ref"]);
    const sid = `s${r.int(0, 3)}`;
    const rex = r.bool(0.6) ? { session_id: `R${r.int(0, 2)}`, session_label: "R", window_id: r.pick(["", "w1", "w2"]), window_label: r.pick(["", "W"]) } : undefined;
    const base = { key: `${kind}:${i}`, kind, state: r.pick(STATES), session_id: sid, session: sid, live: r.bool(), rex };
    if (kind === "ref") return { ...base, key: `pr:o/r#${i + 1}`, ref_kind: r.pick(["pr", "issue"]), rex: undefined };
    return base;
  });
  const links = [];
  for (const a of nodes) for (const b of nodes) if (a !== b && r.bool(0.15)) links.push({ before: a.key, after: b.key, kind: "edge" });
  return { nodes, links, order: r.bool() ? r.shuffle(nodes.map((n) => n.key)).slice(0, r.int(0, nodes.length)) : undefined };
}

// partition は nodes を connected、free、ended へ互いに素に分け、和が nodes になる。placeRefs の anchor と unlinked は
// 互いに素。frameTree の枠の key は \0 で始まってノードの key と重ならず、どの枠にも子 (ノードか枠) が 1 つ以上あり、
// parentOf の値と枠の parent は枠にある。rexTones の色は [0, TONES)。欠けたノードはどこにも描かれず、子の無い枠は
// 空の箱として残る。
test("partition、placeRefs、frameTree、rexTones: ノードを漏れなく重ねずに分け、どの枠も実在の子と親を持つ", () => {
  forSeeds(SEEDS * 3, (r) => {
    const { nodes, links, order } = randomBoard(r);
    const input = JSON.stringify({ nodes, links, order });
    const { connected, free, ended } = partition(nodes, links, order);
    const parts = [...connected, ...free, ...ended].map((n) => n.key);
    assert.equal(new Set(parts).size, parts.length, `重なる ${input}`);
    assert.deepEqual([...parts].sort(), nodes.map((n) => n.key).sort(), `和が nodes でない ${input}`);
    const refs = placeRefs(nodes, links);
    for (const key of refs.anchor.keys()) assert.ok(!refs.unlinked.has(key), `${key} が anchor と unlinked の両方 ${input}`);
    const tree = frameTree(connected, free, r.bool() ? {} : undefined, refs);
    const frameKeys = new Set(tree.frames.map((f) => f.key));
    const nodeKeys = new Set(nodes.map((n) => n.key));
    for (const f of tree.frames) {
      assert.ok(f.key.startsWith("\0") && !nodeKeys.has(f.key), `枠の key ${JSON.stringify(f.key)} ${input}`);
      if (f.parent !== undefined) assert.ok(frameKeys.has(f.parent), `枠の親 ${JSON.stringify(f.parent)} が無い ${input}`);
      const children = [...tree.parentOf.values()].filter((p) => p === f.key).length + tree.frames.filter((c) => c.parent === f.key).length;
      assert.ok(children > 0, `枠 ${JSON.stringify(f.key)} に子が無い ${input}`);
    }
    for (const [key, parent] of tree.parentOf) {
      assert.ok(frameKeys.has(parent), `${key} の親 ${JSON.stringify(parent)} が枠に無い ${input}`);
      assert.ok(tree.nodes.some((n) => n.key === key), `${key} が図のノードに無い ${input}`);
    }
    for (const tone of rexTones(nodes).values()) assert.ok(Number.isInteger(tone) && tone >= 0 && tone < TONES, `色 ${tone} ${input}`);
  });
});

// fit は図全体 (線のある図と、その下に並べた枠) を view に収める拡大率。下限と 100% で切らない。
function fit(groups, limit, { left, top, bottom, graph, view }) {
  const placed = placeGroups(groups, left, top, limit);
  const width = Math.max(graph.width, placed.right + left);
  const height = Math.max(graph.height, placed.bottom + bottom);
  return Math.min(view.width / width, view.height / height);
}

// fitGroups は枠もカードも落とさず、どの枠も重ねず、枠の中を 1 列に積んだ並びより拡大率を下げない。
test("fitGroups: 枠とカードを保ち、枠は重ならず、1 列に積んだ並びより拡大率が下がらない", () => {
  forSeeds(SEEDS, (r) => {
    const groups = Array.from({ length: r.int(1, 6) }, (_, g) => {
      const parts = Array.from({ length: r.int(1, 3) }, (_, p) => ({ label: r.bool() ? `w${p}` : "", nodes: Array.from({ length: r.int(1, 8) }, (_, i) => ({ key: `${g}-${p}-${i}` })) }));
      return { parts, nodes: parts.flatMap((p) => p.nodes) };
    });
    const graph = r.bool() ? { width: 0, height: 0 } : { width: r.int(300, 4000), height: r.int(100, 2000) };
    const opts = { left: 64, top: graph.height > 0 ? graph.height : 24, bottom: 24, graph, view: { width: r.int(100, 3000), height: r.int(100, 2000) } };
    const input = JSON.stringify({ groups: groups.map((g) => g.parts.map((p) => p.nodes.length)), opts });
    const got = fitGroups(groups, opts);
    assert.deepEqual(got.groups.map((g) => g.nodes), groups.map((g) => g.nodes), input);
    const { places } = placeGroups(got.groups, opts.left, opts.top, got.limit);
    const rects = places.map((p, i) => ({ ...p, ...groupSize(got.groups[i]) }));
    for (const [i, a] of rects.entries()) {
      for (const b of rects.slice(i + 1)) {
        assert.ok(a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y || b.y + b.height <= a.y, `枠が重なる ${input}`);
      }
    }
    const zoom = (gs, limit) => Math.min(1, fit(gs, limit, opts));
    assert.ok(zoom(got.groups, got.limit) >= zoom(groups, fitLimit(groups, opts)) - 1e-12, input);
  });
});

// fitLimit で折り返した枠の並びは、列の数をどう選んだ並びよりも、図全体を見える領域に収める拡大率が小さくない
// (100% を超える分は同じとみる)。全体表示は線の有無に依らずこの並びを縮めて収める (#535、#536)。
test("fitLimit: 選んだ折り返しの拡大率は、limit を総当たりしたどの並びにも劣らない (#535)", () => {
  forSeeds(SEEDS, (r) => {
    const groups = Array.from({ length: r.int(1, 10) }, () => ({
      nodes: Array.from({ length: r.int(1, 6) }, (_, i) => ({ key: String(i) })),
      parts: r.bool() ? [{ label: "w", nodes: [] }] : [],
    }));
    const graph = r.bool() ? { width: 0, height: 0 } : { width: r.int(300, 3000), height: r.int(100, 2000) };
    const opts = { left: 64, top: graph.height > 0 ? graph.height : 24, bottom: 24, graph, view: { width: r.int(100, 3000), height: r.int(100, 2000) } };
    const got = Math.min(1, fit(groups, fitLimit(groups, opts), opts));
    const input = JSON.stringify({ groups: groups.map((g) => [g.nodes.length, g.parts.length]), opts });
    // limit を 1px ずつ総当たりする。全部を 1 行に並べる幅 (枠の間を GROUP_W とみた上限) までで、どの折り返しも現れる。
    for (let limit = 0; limit <= 2 * opts.left + 2 * groups.length * GROUP_W; limit++) {
      const other = Math.min(1, fit(groups, limit, opts));
      assert.ok(got >= other - 1e-12, `limit=${limit} の ${other} が選んだ ${got} より大きい ${input}`);
    }
  });
});
