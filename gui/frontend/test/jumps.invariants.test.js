import { test } from "node:test";
import assert from "node:assert/strict";
import { findJumps, jumpPath } from "../src/jumps.js";
import { SEEDS, forSeeds } from "./random.js";

const EPS = 1e-6;
const dist = (a, b) => Math.hypot(a.x - b.x, a.y - b.y);

// onSegment は点 c が線分 a-b の上にあるか。
function onSegment(c, a, b) {
  return Math.abs(dist(a, c) + dist(c, b) - dist(a, b)) < EPS;
}

// randomLines は折れ線の並び。同じ点の続く (長さ 0 の) 線分と、縦・横の線分も混ぜる。
function randomLines(r) {
  return Array.from({ length: r.int(1, 6) }, () => {
    const pts = [{ x: r.int(0, 400), y: r.int(0, 400) }];
    for (let k = r.int(1, 4); k > 0; k--) {
      const last = pts.at(-1);
      const kind = r.pick(["free", "free", "same", "vertical", "horizontal"]);
      if (kind === "same") pts.push({ ...last });
      else if (kind === "vertical") pts.push({ x: last.x, y: r.int(0, 400) });
      else if (kind === "horizontal") pts.push({ x: r.int(0, 400), y: last.y });
      else pts.push({ x: r.int(0, 400), y: r.int(0, 400) });
    }
    return pts;
  });
}

// 飛び越しは後から描く線だけに付き、先に描いたどれかの線との交点にある。交点は、跨ぐ線と跨がれる線のどちらの端
// からも margin 以上、跨ぐ線分の両端 (折れ目) から radius 以上離れる。同じ線分の飛び越しは線の上の順で、
// 2 * radius 以上離れる。jumpPath の d に NaN は出ない。両方の線が跨ぐと交点で弧が 2 つ重なり、端や折れ目に近い
// 弧は矢じりや角にかかる。
test("findJumps: 飛び越しは後の線だけが、端と折れ目から離れた先の線との交点で跨ぎ、jumpPath に NaN を出さない", () => {
  forSeeds(SEEDS * 3, (r) => {
    const edges = randomLines(r);
    const radius = r.int(2, 8);
    const margin = r.int(0, 20);
    const input = JSON.stringify({ edges, radius, margin });
    const jumps = findJumps(edges, { radius, margin });
    assert.equal(jumps.length, edges.length, input);
    assert.deepEqual(jumps[0], [], `最初の線が跨ぐ ${input}`);
    for (const [i, js] of jumps.entries()) {
      const pts = edges[i];
      for (const [n, j] of js.entries()) {
        const at = `線 ${i} の ${JSON.stringify(j)} ${input}`;
        const [a, b] = [pts[j.seg], pts[j.seg + 1]];
        assert.ok(a !== undefined && b !== undefined, `seg が線分を指さない ${at}`);
        assert.ok(onSegment(j, a, b), `跨ぐ線分の上にない ${at}`);
        assert.ok(dist(j, a) >= radius - EPS && dist(j, b) >= radius - EPS, `折れ目に近い ${at}`);
        assert.ok(dist(j, pts[0]) >= margin - EPS && dist(j, pts.at(-1)) >= margin - EPS, `跨ぐ線の端に近い ${at}`);
        const crossed = edges.slice(0, i).some((other) => other.some((p, m) => m + 1 < other.length && onSegment(j, p, other[m + 1])) && dist(j, other[0]) >= margin - EPS && dist(j, other.at(-1)) >= margin - EPS);
        assert.ok(crossed, `先の線の、端から離れた交点にない ${at}`);
        const prev = js[n - 1];
        if (prev?.seg === j.seg) {
          assert.ok(dist(prev, a) <= dist(j, a) + EPS, `線の上の順でない ${at}`);
          assert.ok(dist(prev, j) >= 2 * radius - EPS, `弧が重なる ${at}`);
        }
      }
      if (pts.length >= 2) assert.ok(!jumpPath(pts, js, radius).includes("NaN"), `NaN ${jumpPath(pts, js, radius)} ${input}`);
    }
  });
});
