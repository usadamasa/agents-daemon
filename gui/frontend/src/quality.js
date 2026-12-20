// 線のある図の描く形状 (scene) から配置の良し悪しの指標を数え、2 つの配置を比べる。指標の選び方と優先順の根拠は
// 文献調査のレポート「グラフ描画の美的基準と評価方法の文献調査」の「評価ツールへの示唆」。
// 枠とノードの所属は形状から決める (ノードの中心を含む枠がそのノードの枠)。fixture に凍結した形状にも同じ測り方を使える。
import { findJumps } from "./jumps.js";
import { FRAME_PAD, NODE_H, NODE_W } from "./layout.js";

// METRICS は compare が比べる順。前ほど読み手への害が大きい。無関係な枠の横切りを横の移動量より上に置くのは、
// 意味を持つ枠を通る辺が「枠の境界を越える流れ」に読まれるため (Fuhrmann 2012 の順とは逆。人の評価で決め直す)。
// 辺が無関係な箱の上を通る形 (nodeHits) は箱どうしの重なりと同じく読み手が箱の中身を読めなくなるので、交差より上に置く。
// 寝て入る辺の数 (slantEntries) は横の移動量より上に置く。人の目隠しの判定 (fixtures/quality/judgments.json) で、
// 横が長くなり折れが増えても縦で入る配置が選ばれた。面積 (area) は measure が返すが比べない。図の形だけを変えた組で、
// 人は読みやすさに差を見なかった。箱の角に着く辺 (cornerEntries) と、つながらない箱が挟まれる数 (isolatedInside) も
// 横の移動量より上に置く。人は横が長くなっても、縁の中央寄りに着く配置と、つながらない箱を端や外に置く配置を選んだ。
export const METRICS = [
  "overlap",
  "nodeHits",
  "crossings",
  "unrelatedFrames",
  "slantEntries",
  "cornerEntries",
  "isolatedInside",
  "travel",
  "foldbacks",
  "borderBends",
  "flats",
  "bends",
];

// CONTINUOUS は差が RELATIVE 以内なら同じとみなす連続値の指標。px の差で決着させると、下の指標が効かなくなる。
// 5% は仮の値で、人の評価の「同じ」の判定から決め直す。
const CONTINUOUS = new Set(["travel"]);
const RELATIVE = 0.05;
// SHAPE_TOL は compareShape が同じとみなす aspect の差。
const SHAPE_TOL = 5;

const SCREEN = 16 / 10;
const TOL = 0.5;
// FLAT は水平に近いとみなす区間の傾き (15 度)。SLANT は縦から寝ているとみなす最後の区間の傾き (30 度)。
const FLAT = Math.tan((15 * Math.PI) / 180);
const SLANT = Math.tan((30 * Math.PI) / 180);
// CORNER は角に着くとみなす、上の縁の両端からの距離 (箱の幅に対する割合)。
const CORNER = 0.2;

const nodeRect = (p) => ({ left: p.x - NODE_W / 2, right: p.x + NODE_W / 2, top: p.y - NODE_H / 2, bottom: p.y + NODE_H / 2 });
const boxRect = (b) => ({ left: b.x - b.width / 2, right: b.x + b.width / 2, top: b.y - b.height / 2, bottom: b.y + b.height / 2 });
const overlaps = (p, q) => Math.min(p.right, q.right) - Math.max(p.left, q.left) > TOL && Math.min(p.bottom, q.bottom) - Math.max(p.top, q.top) > TOL;
const contains = (p, q) => q.left >= p.left - TOL && q.right <= p.right + TOL && q.top >= p.top - TOL && q.bottom <= p.bottom + TOL;
const inside = (r, p) => p.x > r.left && p.x < r.right && p.y > r.top && p.y < r.bottom;
const segments = (pts) => pts.slice(1).map((b, i) => [pts[i], b]);

// clipLength は線分 a-b のうち矩形 r の中にある部分の長さ (Liang-Barsky)。
function clipLength(a, b, r) {
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  let t0 = 0;
  let t1 = 1;
  for (const [p, q] of [
    [-dx, a.x - r.left],
    [dx, r.right - a.x],
    [-dy, a.y - r.top],
    [dy, r.bottom - a.y],
  ]) {
    if (p === 0) {
      if (q < 0) return 0;
      continue;
    }
    const t = q / p;
    if (p < 0) t0 = Math.max(t0, t);
    else t1 = Math.min(t1, t);
  }
  return t1 > t0 ? (t1 - t0) * Math.hypot(dx, dy) : 0;
}

// bendPoints は点列の中の点のうち、前後の区間の向きが変わる点。
function bendPoints(pts) {
  return pts.slice(1, -1).filter((p, i) => {
    const [a, b] = [pts[i], pts[i + 2]];
    const cross = (p.x - a.x) * (b.y - p.y) - (p.y - a.y) * (b.x - p.x);
    return Math.abs(cross) > 1e-6 * Math.hypot(p.x - a.x, p.y - a.y) * Math.hypot(b.x - p.x, b.y - p.y);
  });
}

// foldbackCount は点列の横の進む向きが逆になる回数。横に動かない区間は飛ばす。
function foldbackCount(pts) {
  let n = 0;
  let last = 0;
  for (const [a, b] of segments(pts)) {
    const dx = b.x - a.x;
    if (Math.abs(dx) <= TOL) continue;
    const sign = Math.sign(dx);
    if (last !== 0 && sign !== last) n++;
    last = sign;
  }
  return n;
}

// countIsolatedInside は、どの辺ともつながらないまとまりのうち、同じ段の左右の両方を、自分の区切りの外の辺のある箱か
// 辺に挟まれたものの数。挟まれたまとまりは、その塊の一部に読まれる。自分の区切りの中の箱と辺は挟むものに数えない
// (配置の評価で、人は自分の区切りの辺のある箱の隣に寄せた配置と、片側にしか他所の箱が無い配置を選んだ)。
// まとまりは、自分の区切りに辺のある箱がいれば箱そのもの、区切りの中身が全部つながらなければその区切り (上へ、中身が
// 全部つながらない限り広げる) で、中の箱のどれかが挟まれていれば 1 と数える。区切りの入れ子は形状から決める。
function countIsolatedInside(scene) {
  // 積んだ列からの線 1 本は、列のどのノードの辺でもある。
  const linked = new Set(scene.edges.flatMap((e) => [...(e.stack ?? [e.before]), e.after]));
  const frames = [...scene.boxes.values()].map(boxRect).sort((p, q) => (p.right - p.left) * (p.bottom - p.top) - (q.right - q.left) * (q.bottom - q.top));
  const holds = (f, p) => p.x > f.left && p.x < f.right && p.y > f.top && p.y < f.bottom;
  const hasLinked = (f) => [...scene.pos].some(([k, c]) => linked.has(k) && holds(f, c));
  // parent は f を囲む最も小さい区切り。frames は面積の小さい順。
  const parent = (f) => frames.find((g) => g !== f && contains(g, f)) ?? null;
  // flanked は、c の段で左右それぞれ最も近い辺のある箱か辺が、どちらも自分の区切り own の外にあるか。
  const flanked = (c, own) => {
    const r = nodeRect(c);
    const outside = (p) => own === null || !holds(own, p);
    const items = [
      ...[...scene.pos]
        .filter(([k, o]) => linked.has(k) && o.y - NODE_H / 2 <= c.y && c.y <= o.y + NODE_H / 2)
        .map(([, o]) => ({ x: o.x, out: outside(o) })),
      ...scene.edges.flatMap((e) => {
        const out = outside(scene.pos.get(e.before) ?? e.points[0]) || outside(scene.pos.get(e.after) ?? e.points.at(-1));
        return segments(e.points)
          .filter(([a, b]) => Math.min(a.y, b.y) <= c.y && c.y <= Math.max(a.y, b.y) && a.y !== b.y)
          .map(([a, b]) => ({ x: a.x + ((b.x - a.x) * (c.y - a.y)) / (b.y - a.y), out }));
      }),
    ];
    const left = items.filter((i) => i.x <= r.left).sort((p, q) => q.x - p.x)[0];
    const right = items.filter((i) => i.x >= r.right).sort((p, q) => p.x - q.x)[0];
    return left?.out === true && right?.out === true;
  };
  const units = new Map();
  for (const [k, c] of scene.pos) {
    if (linked.has(k)) continue;
    const own = frames.find((f) => holds(f, c)) ?? null;
    let unit = own === null || hasLinked(own) ? k : own;
    if (unit !== k) for (let up = parent(unit); up !== null && !hasLinked(up); up = parent(unit)) unit = up;
    units.set(unit, (units.get(unit) ?? false) || flanked(c, own));
  }
  return [...units.values()].filter(Boolean).length;
}

// measure は scene ({ pos: key → ノードの中心, boxes: 枠の key → { x, y, width, height }, edges: [{ before, after, points }] })
// の指標を返す。どの値も小さいほど良い。
export function measure(scene) {
  const nodes = [...scene.pos.values()].map(nodeRect);
  const frames = [...scene.boxes.values()].map(boxRect);
  const edges = scene.edges;
  const pairs = (xs, ok) => xs.reduce((n, p, i) => n + xs.slice(i + 1).filter((q) => ok(p, q)).length, 0);

  const overlap = pairs(nodes, overlaps) + pairs(frames, (p, q) => overlaps(p, q) && !contains(p, q) && !contains(q, p));
  const crossings = findJumps(
    edges.map((e) => e.points),
    { radius: 0, margin: 1 },
  ).reduce((n, js) => n + js.length, 0);

  let nodeHits = 0;
  let slantEntries = 0;
  let cornerEntries = 0;
  let unrelatedFrames = 0;
  let travel = 0;
  let foldbacks = 0;
  let borderBends = 0;
  let flats = 0;
  let bends = 0;
  for (const e of edges) {
    const ends = [scene.pos.get(e.before), scene.pos.get(e.after)].filter(Boolean);
    for (const [key, c] of scene.pos) {
      if (key === e.before || key === e.after) continue;
      if (segments(e.points).some(([a, b]) => clipLength(a, b, nodeRect(c)) > TOL)) nodeHits++;
    }
    const [p, q] = e.points.slice(-2);
    if (Math.abs(q.x - p.x) > SLANT * Math.abs(q.y - p.y)) slantEntries++;
    const target = scene.pos.get(e.after);
    if (target && NODE_W / 2 - Math.abs(q.x - target.x) < CORNER * NODE_W) cornerEntries++;
    for (const f of frames) {
      if (ends.some((c) => inside(f, c))) continue;
      if (segments(e.points).some(([a, b]) => clipLength(a, b, f) > TOL)) unrelatedFrames++;
    }
    for (const [a, b] of segments(e.points)) {
      const dx = Math.abs(b.x - a.x);
      const dy = Math.abs(b.y - a.y);
      travel += dx;
      if (Math.hypot(dx, dy) > 1 && dy < FLAT * dx) flats++;
    }
    foldbacks += foldbackCount(e.points);
    const bent = bendPoints(e.points);
    bends += bent.length;
    borderBends += bent.filter((p) => frames.some((f) => p.x >= f.left && p.x <= f.right && (Math.abs(p.y - f.top) < FRAME_PAD || Math.abs(p.y - f.bottom) < FRAME_PAD))).length;
  }

  const xs = [...nodes.flatMap((r) => [r.left, r.right]), ...frames.flatMap((r) => [r.left, r.right]), ...edges.flatMap((e) => e.points.map((p) => p.x))];
  const ys = [...nodes.flatMap((r) => [r.top, r.bottom]), ...frames.flatMap((r) => [r.top, r.bottom]), ...edges.flatMap((e) => e.points.map((p) => p.y))];
  const isolatedInside = countIsolatedInside(scene);

  const w = xs.length === 0 ? 0 : Math.max(...xs) - Math.min(...xs);
  const h = ys.length === 0 ? 0 : Math.max(...ys) - Math.min(...ys);
  const area = Math.round(w * h);
  // aspect は図全体の縦横比と SCREEN (ラップトップの画面の 16:10) の比の対数の差を 100 倍して丸めたもの。横長と縦長の
  // ずれが同じ値になる。読みやすさとは別の物差しで、compare の順に入れない。人の評価で、読みやすさに差が無くても
  // 図が画面の形に対して横長なことが気になると答えられたので、別に測って別に聞く。
  const aspect = w > 0 && h > 0 ? Math.round(Math.abs(Math.log(w / h / SCREEN)) * 100) : 0;

  return {
    overlap,
    nodeHits,
    crossings,
    unrelatedFrames,
    slantEntries,
    cornerEntries,
    isolatedInside,
    travel: Math.round(travel),
    foldbacks,
    borderBends,
    flats,
    bends,
    area,
    aspect,
  };
}

// compare は measure の値 a と b を METRICS の順に比べ、最初に差の出た指標で良いほう ("a" か "b") を返す。
// 全部が同じなら better も metric も null。
export function compare(a, b) {
  for (const metric of METRICS) {
    if (CONTINUOUS.has(metric) && Math.abs(a[metric] - b[metric]) <= RELATIVE * Math.max(a[metric], b[metric])) continue;
    if (a[metric] < b[metric]) return { better: "a", metric };
    if (a[metric] > b[metric]) return { better: "b", metric };
  }
  return { better: null, metric: null };
}

// compareShape は図の形 (画面に出したときの収まり) を、読みやすさとは別に比べる。aspect の差が SHAPE_TOL 未満なら
// better は null、そうでなければ aspect の小さいほう ("a" か "b")。
export function compareShape(a, b) {
  if (Math.abs(a.aspect - b.aspect) < SHAPE_TOL) return { better: null };
  return { better: a.aspect < b.aspect ? "a" : "b" };
}
