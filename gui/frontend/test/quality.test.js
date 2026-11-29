import { test } from "node:test";
import assert from "node:assert/strict";
import { METRICS, compare, compareShape, measure } from "../src/quality.js";

// 指標ごとに、その指標だけが動く小さな形状を手で組む。ノードは 240x72 (NODE_W、NODE_H)。
const node = (x, y) => ({ x, y });
const edge = (before, after, ...xy) => ({ before, after, points: xy.map(([x, y]) => ({ x, y })) });
const rect = (left, top, right, bottom) => ({ x: (left + right) / 2, y: (top + bottom) / 2, width: right - left, height: bottom - top });
const shape = ({ pos = {}, boxes = [], edges = [] }) => ({ pos: new Map(Object.entries(pos)), boxes: new Map(boxes.map((b, i) => [`f${i}`, b])), edges });

test("measure は辺どうしの交差を数え、port で触れるだけの辺の組は数えない", () => {
  const pos = { a: node(0, 0), b: node(400, 0), c: node(0, 300), d: node(400, 300) };
  const crossed = shape({ pos, edges: [edge("a", "d", [0, 36], [400, 264]), edge("b", "c", [400, 36], [0, 264])] });
  const parallel = shape({ pos, edges: [edge("a", "c", [0, 36], [0, 264]), edge("b", "d", [400, 36], [400, 264])] });
  const shared = shape({ pos, edges: [edge("a", "c", [0, 36], [0, 264]), edge("a", "d", [0, 36], [400, 264])] });
  assert.equal(measure(crossed).crossings, 1);
  assert.equal(measure(parallel).crossings, 0);
  assert.equal(measure(shared).crossings, 0);
});

test("measure はノードどうしと、入れ子でない枠どうしの重なりを数える", () => {
  const nodes = shape({ pos: { a: node(0, 0), b: node(100, 0), c: node(1000, 0) } });
  assert.equal(measure(nodes).overlap, 1);
  const nested = shape({ boxes: [rect(0, 0, 500, 500), rect(10, 10, 200, 200)] });
  assert.equal(measure(nested).overlap, 0);
  const siblings = shape({ boxes: [rect(0, 0, 200, 200), rect(150, 0, 400, 200)] });
  assert.equal(measure(siblings).overlap, 1);
});

test("measure は両端のどちらも含まない枠を通る辺を数え、端のある枠と脇を通るだけの枠は数えない", () => {
  const pos = { a: node(0, 0), b: node(0, 600) };
  const through = rect(-200, 200, 200, 400);
  const own = rect(-200, -100, 200, 100);
  const beside = rect(300, 200, 600, 400);
  const s = shape({ pos, boxes: [through, own, beside], edges: [edge("a", "b", [0, 36], [0, 564])] });
  assert.equal(measure(s).unrelatedFrames, 1);
});

test("measure は辺の区間の横の長さを足す", () => {
  const s = shape({ pos: { a: node(0, 0), b: node(150, 400) }, edges: [edge("a", "b", [0, 36], [100, 136], [50, 236], [150, 364])] });
  assert.equal(measure(s).travel, 250);
});

test("measure は辺が横の進む向きを逆にする回数を数え、間の縦の区間は飛ばす", () => {
  const pos = { a: node(0, 0), b: node(100, 400) };
  const back = shape({ pos, edges: [edge("a", "b", [0, 36], [180, 136], [180, 236], [100, 364])] });
  const forward = shape({ pos, edges: [edge("a", "b", [0, 36], [60, 136], [60, 236], [100, 364])] });
  assert.equal(measure(back).foldbacks, 1);
  assert.equal(measure(forward).foldbacks, 0);
});

test("measure は枠の上下の線のそばにある折れ点を、端の隣でも途中でも数える", () => {
  const pos = { a: node(0, 0), b: node(600, 800) };
  const frame = rect(-200, -100, 200, 100);
  const other = rect(220, 200, 900, 400);
  // 端の隣の折れ点が自分の枠の下辺 (y=100) に乗り、途中の折れ点が無関係な枠の下辺 (y=400) から 3px にある。
  const near = shape({ pos, boxes: [frame, other], edges: [edge("a", "b", [0, 36], [0, 100], [250, 397], [600, 764])] });
  const clear = shape({ pos, boxes: [frame, other], edges: [edge("a", "b", [0, 36], [0, 150], [250, 470], [600, 764])] });
  assert.equal(measure(near).borderBends, 2);
  assert.equal(measure(clear).borderBends, 0);
});

test("measure は水平に近い区間と折れ点を数える", () => {
  const s = shape({ pos: { a: node(0, 0), b: node(500, 400) }, edges: [edge("a", "b", [0, 36], [0, 100], [500, 120], [500, 364])] });
  const m = measure(s);
  assert.equal(m.flats, 1);
  assert.equal(m.bends, 2);
});

test("measure は面積と縦横比のずれを、ノードと枠と辺を囲む矩形で出し、縦横比は比べる順に入れない", () => {
  const s = shape({ pos: { a: node(120, 36) }, boxes: [rect(0, 0, 300, 100)], edges: [edge("a", "a", [120, 72], [400, 200])] });
  assert.equal(measure(s).area, 400 * 200);
  // 400x200 (2:1) は 16:10 から ln(2 / 1.6) = 0.223 ずれる。値は 100 倍して丸める。
  assert.equal(measure(s).aspect, 22);
  // 16:10 ちょうどは 0。縦長に同じだけずれても同じ値。
  assert.equal(measure(shape({ boxes: [rect(0, 0, 320, 200)] })).aspect, 0);
  assert.equal(measure(shape({ boxes: [rect(0, 0, 320, 250)] })).aspect, measure(shape({ boxes: [rect(0, 0, 320, 160)] })).aspect);
  assert.ok(!METRICS.includes("aspect"));
});

test("measure は辺が両端でない箱の上を通る数を数え、端の箱は数えない", () => {
  const pos = { a: node(0, 0), m: node(0, 300), b: node(0, 600), c: node(600, 300) };
  const over = shape({ pos, edges: [edge("a", "b", [0, 36], [0, 564])] });
  const around = shape({ pos, edges: [edge("a", "b", [0, 36], [0, 200], [300, 300], [0, 400], [0, 564])] });
  assert.equal(measure(over).nodeHits, 1);
  assert.equal(measure(around).nodeHits, 0);
});

test("measure は最後の区間が縦から 30 度より寝て箱へ入る辺を数える", () => {
  const pos = { a: node(0, 0), b: node(400, 300), c: node(0, 300) };
  const slant = shape({ pos, edges: [edge("a", "b", [0, 36], [400, 264])] });
  const upright = shape({ pos, edges: [edge("a", "b", [0, 36], [400, 200], [400, 264]), edge("a", "c", [0, 36], [20, 264])] });
  assert.equal(measure(slant).slantEntries, 1);
  assert.equal(measure(upright).slantEntries, 0);
});

test("compare は横の移動量と面積の差が 5% 以内なら同じとみなし、次の指標で決める", () => {
  const base = Object.fromEntries(METRICS.map((k) => [k, 0]));
  assert.deepEqual(compare({ ...base, travel: 1030, bends: 1 }, { ...base, travel: 1000, bends: 2 }), { better: "a", metric: "bends" });
  assert.deepEqual(compare({ ...base, travel: 1100 }, { ...base, travel: 1000 }), { better: "b", metric: "travel" });
  assert.deepEqual(compare({ ...base, area: 1000 }, { ...base, area: 1049 }), { better: null, metric: null });
  assert.deepEqual(compare({ ...base, travel: 0 }, { ...base, travel: 3 }), { better: "a", metric: "travel" });
});

test("compare は面積を比べず、compareShape は 16:10 からのずれが 5 以上違えば小さいほうを良いとする", () => {
  const base = Object.fromEntries(METRICS.map((k) => [k, 0]));
  assert.ok(!METRICS.includes("area"));
  assert.deepEqual(compare({ ...base, area: 1000 }, { ...base, area: 2000 }), { better: null, metric: null });
  assert.deepEqual(compareShape({ aspect: 21 }, { aspect: 128 }), { better: "a" });
  assert.deepEqual(compareShape({ aspect: 98 }, { aspect: 94 }), { better: null });
});

test("measure は、行き先の箱の上の縁の両端から幅の 20% 以内に着く辺を数え、出る側の端は数えない", () => {
  const pos = { a: node(0, 0), b: node(0, 300) };
  const at = (x) => shape({ pos, edges: [edge("a", "b", [0, 36], [0, 150], [x, 264])] });
  assert.equal(measure(at(-120 + 12)).cornerEntries, 1);
  assert.equal(measure(at(120 - 40)).cornerEntries, 1);
  assert.equal(measure(at(0)).cornerEntries, 0);
  assert.equal(measure(shape({ pos, edges: [edge("a", "b", [-110, 36], [0, 264])] })).cornerEntries, 0);
});

test("measure は、つながらない箱の同じ段の左右の両方に、辺のある箱か辺がある数を数える (区切りの無い図)", () => {
  const chain = (x) => ({ [`c${x}a`]: node(x, 0), [`c${x}b`]: node(x, 160) });
  const links = (x) => edge(`c${x}a`, `c${x}b`, [x, 36], [x, 124]);
  const between = shape({ pos: { ...chain(0), ...chain(600), f: node(300, 160) }, edges: [links(0), links(600)] });
  const end = shape({ pos: { ...chain(0), ...chain(300), f: node(600, 160) }, edges: [links(0), links(300)] });
  // 扇: s から左下と右下へ出る辺のあいだに f がある。f の段に箱は無いが、左右に辺がある。
  const fan = shape({
    pos: { s: node(600, 0), l: node(0, 400), r: node(1200, 400), f: node(600, 200) },
    edges: [edge("s", "l", [560, 36], [0, 364]), edge("s", "r", [640, 36], [1200, 364])],
  });
  assert.equal(measure(between).isolatedInside, 1);
  assert.equal(measure(end).isolatedInside, 0);
  assert.equal(measure(fan).isolatedInside, 1);
});

test("measure は、つながらない箱と同じ区切りの箱と辺を、挟むものに数えない", () => {
  // 区切り P に p、区切り H に辺のある a、b とつながらない f、区切り Q に q がある。
  const pos = { p: node(-600, 0), p2: node(-600, 300), a: node(0, 300), b: node(400, 300), f: node(200, 0), q: node(1200, 0), q2: node(1200, 300) };
  const edges = [edge("p", "p2", [-600, 36], [-600, 264]), edge("a", "b", [0, 336], [400, 264]), edge("q", "q2", [1200, 36], [1200, 264])];
  const boxes = [rect(-750, -60, -450, 360), rect(-150, -60, 700, 360), rect(1050, -60, 1350, 360), rect(-800, -100, 1400, 400)];
  // f の段の左右に、ほかの区切りの p と q がある。
  assert.equal(measure(shape({ pos, edges, boxes })).isolatedInside, 1);
  // f を a、b の段の右端へ動かすと、左は自分の区切りの a、b だけになり、右に別の区切りの q2 があっても数えない。
  assert.equal(measure(shape({ pos: { ...pos, f: node(600, 300) }, edges, boxes })).isolatedInside, 0);
  // Q が無ければ、f が自分の区切りの a と b の横の広がりの内側にあっても、f の段の右には何も無いので数えない
  // (farTree の h の形。人は h を動かさない配置を選んだ)。
  const { q, q2, ...noQ } = pos;
  assert.equal(measure(shape({ pos: noQ, edges: edges.slice(0, 2), boxes: [boxes[0], boxes[1], boxes[3]] })).isolatedInside, 0);
});

test("measure は、中身が全部つながらない区切りの箱を、ほかの区切りの箱に左右を挟まれたときに数える", () => {
  // 親の区切りの中に、辺のある区切り A、B と、つながらない箱 g1、g2 だけの区切り G がある。
  const at = (gx) =>
    shape({
      pos: { a: node(0, 0), a2: node(0, 200), b: node(800, 0), b2: node(800, 200), g1: node(gx, 0), g2: node(gx, 200) },
      edges: [edge("a", "a2", [0, 36], [0, 164]), edge("b", "b2", [800, 36], [800, 164])],
      boxes: [rect(-150, -60, 150, 260), rect(650, -60, 950, 260), rect(gx - 150, -60, gx + 150, 260), rect(-200, -100, 1600, 300)],
    });
  assert.equal(measure(at(400)).isolatedInside, 1);
  assert.equal(measure(at(1300)).isolatedInside, 0);
});

test("compare は角に着く辺とつながらない箱の挟まれを、寝て入る辺の次、横の移動量の前に比べる", () => {
  const i = (k) => METRICS.indexOf(k);
  assert.ok(i("slantEntries") < i("cornerEntries") && i("cornerEntries") < i("travel"));
  assert.ok(i("slantEntries") < i("isolatedInside") && i("isolatedInside") < i("travel"));
});

test("compare は寝て入る辺の数を、横の移動量より先に比べる", () => {
  const base = Object.fromEntries(METRICS.map((k) => [k, 0]));
  assert.deepEqual(compare({ ...base, slantEntries: 0, travel: 1200 }, { ...base, slantEntries: 1, travel: 1000 }), { better: "a", metric: "slantEntries" });
  assert.ok(METRICS.indexOf("unrelatedFrames") < METRICS.indexOf("slantEntries"));
});

test("compare は指標を METRICS の順に比べ、最初に差の出た指標で勝ちを決める", () => {
  const base = Object.fromEntries(METRICS.map((k) => [k, 0]));
  const fewerCrossings = { ...base, crossings: 1, travel: 900 };
  const shorter = { ...base, crossings: 2, travel: 100 };
  assert.deepEqual(compare(fewerCrossings, shorter), { better: "a", metric: "crossings" });
  assert.deepEqual(compare(shorter, fewerCrossings), { better: "b", metric: "crossings" });
  assert.deepEqual(compare(base, { ...base }), { better: null, metric: null });
  assert.ok(METRICS.indexOf("overlap") < METRICS.indexOf("crossings"));
  assert.ok(METRICS.indexOf("unrelatedFrames") < METRICS.indexOf("travel"));
});
