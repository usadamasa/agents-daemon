import { test } from "node:test";
import assert from "node:assert/strict";
import { MAX_ZOOM, MIN_ZOOM, WHEEL_GAP_MS, centerOffset, clampZoom, fitZoom, scaledFrame, scrollAfterZoom, stepZoom, topOffset, wheelZoomer } from "../src/zoom.js";
import { SEEDS, forSeeds } from "./random.js";

// clampZoom はどの数 (NaN と無限を含む) でも MIN_ZOOM から MAX_ZOOM の間を返し、範囲の内の値はそのまま返す。
// stepZoom で 1 段拡大して 1 段縮小すると、上限で止まらない限り元の拡大率へ戻る。
test("clampZoom と stepZoom: 拡大率は範囲に収まり、範囲の内の値は変えず、1 段の往復で元へ戻る", () => {
  forSeeds(SEEDS * 10, (r) => {
    const z = r.pick([NaN, Infinity, -Infinity, 0, -1, r.next() * 5 - 1, MIN_ZOOM + r.next() * (MAX_ZOOM - MIN_ZOOM), MIN_ZOOM, MAX_ZOOM]);
    const c = clampZoom(z);
    assert.ok(c >= MIN_ZOOM && c <= MAX_ZOOM, `clampZoom(${z})=${c}`);
    if (z >= MIN_ZOOM && z <= MAX_ZOOM) assert.equal(c, z);
    const dir = r.pick([1, -1]);
    const step = stepZoom(c, dir);
    assert.ok(step >= MIN_ZOOM && step <= MAX_ZOOM, `stepZoom(${c}, ${dir})=${step}`);
    if (dir > 0 ? step < MAX_ZOOM : step > MIN_ZOOM) {
      assert.ok(Math.abs(stepZoom(step, -dir) - c) < 1e-12, `${c} → ${step} → ${stepZoom(step, -dir)}`);
    }
  });
});

// scrollAfterZoom のスクロール量は 0 以上で、スクロールできる幅 (余白と枠の長さから見える長さを引いたもの) を超えない。
// スクロールの端で止まらない限り、pointer が指していた図の点は、拡大率を変えた後も同じ画面位置に残る。
test("scrollAfterZoom: スクロール量は 0 からスクロールできる幅の間にあり、端で止まらなければ指した点が同じ画面位置に残る", () => {
  forSeeds(SEEDS * 10, (r) => {
    const offset = r.pick([centerOffset, topOffset]);
    const content = r.int(1, 5000);
    const view = r.int(50, 3000);
    const from = clampZoom(r.next() * 2);
    const to = clampZoom(r.next() * 2);
    const span = (z) => offset(content * z, view) + content * z;
    const maxScroll = (z) => Math.max(0, span(z) - view);
    const scroll = r.next() * maxScroll(from);
    const pointer = r.next() * view;
    const got = scrollAfterZoom(scroll, pointer, from, to, content, view, offset);
    const input = JSON.stringify({ offset: offset.name, content, view, from, to, scroll, pointer, got });
    assert.ok(got >= 0 && got <= maxScroll(to) + 1e-9, input);
    // 図の上の点 (図の長さに対する割合) が画面のどこに出るか。
    const fraction = (scroll + pointer - offset(content * from, view)) / (content * from);
    const screen = offset(content * to, view) + fraction * content * to - got;
    const pinned = got < 1e-9 || got > maxScroll(to) - 1e-9;
    if (!pinned) assert.ok(Math.abs(screen - pointer) < 1e-6, `指した点が ${screen} へ動く ${input}`);
  });
});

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
