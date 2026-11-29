import { test } from "node:test";
import assert from "node:assert/strict";
import { GROUP_W, fitLimit, placeGroups } from "../src/column.js";
import { SEEDS, forSeeds } from "./random.js";

// fit は図全体 (線のある図と、その下に並べた枠) を view に収める拡大率。下限と 100% で切らない。
function fit(groups, limit, { left, top, bottom, graph, view }) {
  const placed = placeGroups(groups, left, top, limit);
  const width = Math.max(graph.width, placed.right + left);
  const height = Math.max(graph.height, placed.bottom + bottom);
  return Math.min(view.width / width, view.height / height);
}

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
