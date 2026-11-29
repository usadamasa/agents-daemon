import { test } from "node:test";
import assert from "node:assert/strict";
import { MAX_ZOOM, MIN_ZOOM, WHEEL_GAP_MS, fitZoom, scaledFrame, wheelZoomer } from "../src/zoom.js";
import { SEEDS, forSeeds } from "./random.js";

// fitZoom の拡大率は MIN_ZOOM から 100% の間にあり、下限で止まらない大きさなら、その拡大率で包んだ枠が見える領域に
// 収まる (#535、#536)。
test("fitZoom: 拡大率は MIN_ZOOM から 100% の間にあり、下限で止まらなければ縮めた図の枠は見える領域に収まる (#535)", () => {
  forSeeds(SEEDS * 10, (r) => {
    // 図の大きさは dagre の配置で小数になる。見える領域は clientWidth / clientHeight なので整数。
    const content = { w: r.int(1, 2_000_000) / 100, h: r.int(1, 2_000_000) / 100 };
    const view = { w: r.int(1, 4000), h: r.int(1, 4000) };
    const z = fitZoom(content.w, content.h, view.w, view.h);
    const input = JSON.stringify({ content, view, z });
    assert.ok(z >= MIN_ZOOM && z <= Math.min(1, MAX_ZOOM), input);
    if (Math.min(view.w / content.w, view.h / content.h) >= MIN_ZOOM) {
      assert.ok(scaledFrame(content.w, z) <= view.w, `幅がはみ出す ${input}`);
      assert.ok(scaledFrame(content.h, z) <= view.h, `高さがはみ出す ${input}`);
    }
  });
});

// bursts はホイールの連なりの列。連なりの中の間は WHEEL_GAP_MS 以下、連なりの間はそれより長い。
function bursts(r) {
  const events = [];
  let t = r.int(0, 1000);
  for (let b = r.int(1, 6); b > 0; b--) {
    const first = events.length;
    for (let n = r.int(1, 12); n > 0; n--) {
      events.push({ deltaY: r.pick([-1, 1]) * r.int(0, 200), modifier: r.bool(), t, first });
      t += r.pick([1, 16, r.int(1, WHEEL_GAP_MS), WHEEL_GAP_MS]);
    }
    t += r.pick([WHEEL_GAP_MS + 1, r.int(WHEEL_GAP_MS + 1, 2000)]);
  }
  return events;
}

// 修飾キーを押して始めた連なりの、修飾キーの載ったホイールだけが拡大率を変える。修飾キー無しで始めた連なりは、
// 慣性の途中で修飾キーが載っても拡大率を変えない。拡大率はいつも MIN_ZOOM から MAX_ZOOM の間にある (#419、#423)。
test("wheelZoomer: 修飾キーを押して始めた連なりの修飾キー付きのホイールだけが拡大率を変え、拡大率は MIN_ZOOM から MAX_ZOOM の間にある (#419)", () => {
  forSeeds(SEEDS, (r) => {
    const events = bursts(r);
    const zoomer = wheelZoomer();
    let z = MIN_ZOOM + r.next() * (MAX_ZOOM - MIN_ZOOM);
    for (const [i, e] of events.entries()) {
      const next = zoomer({ deltaY: e.deltaY, modifier: e.modifier, t: e.t }, z);
      const zooms = events[e.first].modifier && e.modifier;
      const input = `event ${i} ${JSON.stringify(e)} (連なりの先頭 ${JSON.stringify(events[e.first])}) z=${z} next=${next}`;
      if (!zooms) {
        assert.equal(next, null, input);
        continue;
      }
      assert.ok(next !== null && next >= MIN_ZOOM && next <= MAX_ZOOM, input);
      // 上へ回すと拡大、下へ回すと縮小で、逆へは動かない。
      if (e.deltaY < 0) assert.ok(next >= z, input);
      if (e.deltaY > 0) assert.ok(next <= z, input);
      z = next;
    }
  });
});
