// 線のある図の配置。dagre で箱と枠と辺の経路を決める。段はバイナリが数えた depth をそのまま使う。
import * as dagre from "./vendor/dagre.esm.js";
import { fitEdges, spreadPorts } from "./ports.js";
import { cut, fanGroups } from "./stacks.js";

export const NODE_W = 240;
export const NODE_H = 72;
export const MARGIN_X = 64;
export const MARGIN_Y = 24;
const GAP_X = 48;
const GAP_Y = 44;
// FRAME_PAD は枠をまたぐ辺を枠の線から真っすぐ伸ばす長さ。実アプリで、段の間 (辺のラベル用に倍にした段の 1 つ分、
// GAP_Y / 2) の半分では曲がり点が枠の線に近く見えたので、それより 2px 長くする。
export const FRAME_PAD = GAP_Y / 4 + 2;
// STACK_PAD は積んだ列の縁とカードの間、カードどうしの間の余白。MAX_STACK は 1 列に積む数の上限で、描き直しのたびに
// 試す配置の数を抑える。STACK_GAIN は積むのに要る拡大率の伸び。
const STACK_PAD = 8;
const MAX_STACK = 5;
const STACK_GAIN = 1.1;

// rankByDepth はバイナリの段 (前提をたどった最長の深さ、根が 0。完了を隠す図では folded で数え直したもの) を
// そのまま段にする ranker。dagre の組み込みの
// ranker はどれも前提の無いノードを下流の直前へ寄せる (A→B→C と D→C で D が B の段に来る) ので使わない。
// layout は辺のラベルの場所を空けるために辺の minlen を 2 倍にし、枠の入れ子の分 (nodeRankFactor) を更に掛ける。
// depth にも同じ倍率を掛けて辺の minlen を満たす (@dagrejs/dagre 3.1.3 の内部の前提。満たさないと layout が落ちる)。
// 枠の上下の境界と入れ子の根 (dummy のノード) は depth を持たないので、nesting の辺の minlen を満たす段へ詰める。
function rankByDepth(depth) {
  return (g) => {
    const scale = 2 * (g.graph().nodeRankFactor ?? 1);
    const real = (v) => !g.node(v).dummy;
    for (const v of g.nodes()) g.node(v).rank = real(v) ? (depth.get(v) ?? 0) * scale : undefined;
    rankBorders(g, real);
  };
}

// rankBorders は dummy のノードの段を、辺 v→w の rank(w) >= rank(v) + minlen を満たす中で実ノードに最も近い段にする。
// 下の境界は実ノードから辺をたどって着くもので、入ってくる辺の端より下へ押す。それ以外 (上の境界と根) は
// 出ていく辺の端より上へ引く。境界どうしの鎖は入れ子の深さだけ続くので、ノードの数だけ回せば収まる。
function rankBorders(g, real) {
  const lower = new Set();
  const stack = g.nodes().filter(real);
  while (stack.length > 0) {
    for (const w of g.successors(stack.pop()) ?? []) {
      if (!real(w) && !lower.has(w)) {
        lower.add(w);
        stack.push(w);
      }
    }
  }
  const edges = g.edges().filter((e) => !real(e.v) || !real(e.w));
  for (let round = 0, changed = true; changed && round <= g.nodeCount(); round++) {
    changed = false;
    for (const e of edges) {
      const minlen = g.edge(e).minlen ?? 1;
      const v = g.node(e.v);
      const w = g.node(e.w);
      if (!real(e.v) && !lower.has(e.v) && w.rank !== undefined && (v.rank === undefined || v.rank > w.rank - minlen)) {
        v.rank = w.rank - minlen;
        changed = true;
      }
      if (lower.has(e.w) && v.rank !== undefined && (w.rank === undefined || w.rank < v.rank + minlen)) {
        w.rank = v.rank + minlen;
        changed = true;
      }
    }
  }
}

// transposeOrder は dagre の並べ替え (barycenter の sweep) の後に、同じ段で隣り合う 2 つを、入れ替えると上下の段との
// 辺の交差が減るあいだ入れ替える (Gansner らの transpose)。dagre は sweep の局所解に留まり、同じ枠の 2 つの箱へ
// 左右の別の枠から入る辺がたすき掛けのまま残ることがある。
// 入れ替えるのは親が同じで、どちらも枠の境界 (dummy が "border") でないものだけにする。枠の中身が左右の境界の間に
// 続いて並ぶ前提を崩さないため。交差が厳密に減るときだけ入れ替えるので、交差の無い図は動かない。
// dagre の customOrder の引数、order 後の node の rank / order / dummy、辺が隣の段どうしだけを結ぶことは
// @dagrejs/dagre 3.1.3 の内部の前提。
function transposeOrder(g, order, linked) {
  order(g);
  const layers = [];
  for (const v of g.nodes()) {
    const n = g.node(v);
    if (typeof n.rank !== "number" || (g.children(v) ?? []).length > 0) continue;
    (layers[n.rank] ??= []).push(v);
  }
  for (const row of layers) row?.sort((a, b) => g.node(a).order - g.node(b).order);
  const movable = (v) => g.node(v).dummy !== "border";
  for (let changed = true; changed; ) {
    changed = false;
    for (const row of layers) {
      for (let i = 0; row && i + 1 < row.length; i++) {
        const [v, w] = [row[i], row[i + 1]];
        if (g.parent(v) !== g.parent(w) || !movable(v) || !movable(w)) continue;
        if (pairCrossings(g, w, v) >= pairCrossings(g, v, w)) continue;
        [row[i], row[i + 1]] = [w, v];
        [g.node(v).order, g.node(w).order] = [g.node(w).order, g.node(v).order];
        changed = true;
      }
    }
  }
  swapBlocks(g, layers);
  isolateToEnd(g, layers, linked);
}

// isolateToEnd は同じ親の子のうち、中身がどの辺ともつながらないもの (枠ならその中身ごと) を、全部の段で兄弟の右端へ
// 送る。辺のある子のあいだに挟まれた、つながらない箱は、その塊の一部に読まれる (配置の評価の較正で、人はつながらない
// 箱を端や外に置く配置を選んだ)。辺を持たない子を動かすので、辺の交差は変わらない。つながらない子どうし、辺のある
// 子どうしの順は変えない。linked は描く辺 (dagre に渡さない待ちの輪の辺を含む) の端の key。
function isolateToEnd(g, layers, linked) {
  const parents = [undefined, ...g.nodes().filter((v) => (g.children(v) ?? []).length > 0)];
  for (const p of parents) {
    const owner = ownerMap(g, layers, p);
    const seq = siblingOrder(layers, owner);
    if (!seq) continue;
    const members = new Map();
    for (const [v, c] of owner) members.set(c, [...(members.get(c) ?? []), v]);
    const lone = (c) => members.get(c).every((v) => g.node(v).dummy === "border" || (!g.node(v).dummy && !linked.has(v)));
    for (let changed = true; changed; ) {
      changed = false;
      for (let i = 0; i + 1 < seq.length; i++) {
        if (!lone(seq[i]) || lone(seq[i + 1])) continue;
        swapPair(g, layers, owner, seq[i], seq[i + 1]);
        [seq[i], seq[i + 1]] = [seq[i + 1], seq[i]];
        changed = true;
      }
    }
  }
}

// swapBlocks は同じ親の隣り合う 2 つの子 (枠ならその中身と境界ごと) を全部の段で入れ替え、辺の交差の数を増やさずに
// 辺の横の長さ (段どうしの order の差の和) が減るあいだ続ける。dagre の並べ替えは交差の数だけを見るので、交差の数が
// 同じ並びのうち、辺でつながる枠を互いに遠い端へ置いたものに留まることがある。
// 子の左右の順がどの段でも同じ親だけを扱う。その順で隣り合う 2 つは、両方が載る段で続いて並ぶので、段ごとに 2 つの
// 区間を入れ替えれば枠の中身が左右の境界の間に続いて並ぶ前提を崩さない。
// p の子を入れ替えても、ほかの親の子の左右の順は変わらない。横の長さは p の分だけを比べ、組ごとに全部の親を数え直さない。
function swapBlocks(g, layers) {
  const parents = [undefined, ...g.nodes().filter((v) => (g.children(v) ?? []).length > 0)];
  const owners = new Map(parents.map((p) => [p, ownerMap(g, layers, p)]));
  const { crossings, spans } = orderScore(g, layers);
  let crossed = crossings();
  for (let changed = true; changed; ) {
    changed = false;
    for (const p of parents) {
      const owner = owners.get(p);
      if (!siblingOrder(layers, owner)) continue;
      const span = spans(owner);
      for (const [x, y] of adjacentPairs(layers, owner)) {
        const undo = swapPair(g, layers, owner, x, y);
        const next = crossings();
        if (next < crossed || (next === crossed && spans(owner) < span)) {
          crossed = next;
          changed = true;
          // 入れ替えで隣り合う組が変わるので、組を取り直す。
          break;
        }
        undo();
      }
    }
  }
}

// ownerMap は段のノードのうち p の子孫 (p の枠の境界を除く) を、それを含む p の子へ写す。
function ownerMap(g, layers, p) {
  const owner = new Map();
  for (const row of layers) {
    for (const v of row ?? []) {
      let c = v;
      while (c !== undefined && g.parent(c) !== p) c = g.parent(c);
      if (c !== undefined && g.node(c).dummy !== "border") owner.set(v, c);
    }
  }
  return owner;
}

// adjacentPairs は、どこかの段で x のすぐ右に y が続く子の組 [x, y] を返す。両方が載る段のどれかで間に別の子を挟む
// 組は除く。段を共有しない子 (段の間だけを通る辺の dummy) を挟んで 1 本の順に並べると、段で隣り合う組が順の上で
// 離れて入れ替えの候補から漏れるので、段から直に拾う。
function adjacentPairs(layers, owner) {
  const next = new Map();
  const apart = new Set();
  for (const row of layers) {
    const runs = [];
    for (const v of row ?? []) {
      const c = owner.get(v);
      if (c !== undefined && runs.at(-1) !== c) runs.push(c);
    }
    for (let i = 0; i < runs.length; i++) {
      if (i + 1 < runs.length) next.set(`${runs[i]}\0${runs[i + 1]}`, [runs[i], runs[i + 1]]);
      for (let j = i + 2; j < runs.length; j++) apart.add(`${runs[i]}\0${runs[j]}`);
    }
  }
  return [...next].filter(([key]) => !apart.has(key)).map(([, pair]) => pair);
}

// siblingOrder は子の左右の順を返す。段によって順が食い違うなら null。
function siblingOrder(layers, owner) {
  const left = new Set();
  const rest = [];
  for (const row of layers) {
    const runs = [];
    for (const v of row ?? []) {
      const c = owner.get(v);
      if (c !== undefined && runs.at(-1) !== c) runs.push(c);
    }
    for (let i = 0; i < runs.length; i++) {
      for (let j = i + 1; j < runs.length; j++) {
        if (runs[i] === runs[j] || left.has(`${runs[j]}\0${runs[i]}`)) return null;
        left.add(`${runs[i]}\0${runs[j]}`);
      }
    }
    for (const c of runs) if (!rest.includes(c)) rest.push(c);
  }
  // 段ごとの左右の関係を 1 本の順に並べる。どれも左に何かを要するなら関係が輪になっている。
  const seq = [];
  while (rest.length > 0) {
    const i = rest.findIndex((c) => !rest.some((d) => left.has(`${d}\0${c}`)));
    if (i < 0) return null;
    seq.push(...rest.splice(i, 1));
  }
  return seq;
}

// swapPair は段ごとに x の区間と、すぐ右に続く y の区間を入れ替え、元へ戻す関数を返す。
function swapPair(g, layers, owner, x, y) {
  const saved = [];
  for (const row of layers) {
    if (!row) continue;
    const xs = row.filter((v) => owner.get(v) === x);
    const ys = row.filter((v) => owner.get(v) === y);
    if (xs.length === 0 || ys.length === 0) continue;
    saved.push([row, row.slice()]);
    row.splice(row.indexOf(xs[0]), xs.length + ys.length, ...ys, ...xs);
    row.forEach((v, i) => (g.node(v).order = i));
  }
  return () => {
    for (const [row, old] of saved) {
      row.splice(0, row.length, ...old);
      row.forEach((v, i) => (g.node(v).order = i));
    }
  };
}

// orderScore は今の order を数える 2 つの関数を返す。crossings は隣の段どうしの辺の交差の数 (辺の weight の積)、
// spans は、owner の子 (同じ親の兄弟) のうち辺の両端を含む 2 つが、左右の順でいくつ離れているかの和。段の中の order の
// 差では測らない。段ごとに載るノードの数が違うので、order の差は枠の並びを映さず、辺でつながる枠を離す入れ替えを短く
// なったと数える。枠の境界どうしを縦に結ぶ辺は図の辺ではないので spans に入れない。
function orderScore(g, layers) {
  const rows = layers.map((row) => (row ?? []).flatMap((v) => (g.outEdges(v) ?? []).map((e) => ({ e, v: g.node(e.v), w: g.node(e.w), weight: g.edge(e).weight ?? 1 }))));
  const links = rows.flat().filter((l) => l.v.dummy !== "border" && l.w.dummy !== "border");
  const crossings = () => {
    let n = 0;
    for (const row of rows) {
      for (let i = 0; i < row.length; i++) {
        const a = row[i];
        for (let j = i + 1; j < row.length; j++) {
          const b = row[j];
          if ((a.v.order - b.v.order) * (a.w.order - b.w.order) < 0) n += a.weight * b.weight;
        }
      }
    }
    return n;
  };
  const spans = (owner) => {
    const seq = siblingOrder(layers, owner);
    if (!seq) return 0;
    const at = new Map(seq.map((c, i) => [c, i]));
    let n = 0;
    for (const { e } of links) {
      const [x, y] = [owner.get(e.v), owner.get(e.w)];
      if (x !== undefined && y !== undefined && x !== y) n += Math.abs(at.get(x) - at.get(y));
    }
    return n;
  };
  return { crossings, spans };
}

// pairCrossings は left を right のすぐ左に置いたときの、left の辺と right の辺どうしの交差の数 (辺の weight の積)。
function pairCrossings(g, left, right) {
  const count = (ends, end) => {
    let n = 0;
    for (const a of ends(left) ?? []) {
      for (const b of ends(right) ?? []) {
        if (g.node(end(a)).order > g.node(end(b)).order) n += (g.edge(a).weight ?? 1) * (g.edge(b).weight ?? 1);
      }
    }
    return n;
  };
  return count((v) => g.inEdges(v), (e) => e.v) + count((v) => g.outEdges(v), (e) => e.w);
}

// layout は線のある図のノード (tree.nodes。辺でつながるノードと、同じ枠に引き入れた辺の無いノード) を dagre で配置し、
// 枠 (tree.frames) を compound の親にする。辺の無いほかのノードは図の下のセッションの枠 (renderGroups) か
// 右の列 (renderColumn) に並べる。depth は key → 段 (Graph.view の depth)。返すのは key → { x, y } (中心) と、
// 枠の key → { x, y, width, height } (中心と大きさ)、全体の width、height、辺の経路を持つ dagre の graph。
// 待ちの輪の辺は段が下へ進まない (輪の両端をバイナリが同じ段か逆の段に数える)。rankByDepth の段で dagre に渡すと
// layout が落ちるので、段が下へ進む辺だけを dagre に渡し、残り (back) は箱の中心どうしを結ぶ点列で返す。
// 辺のある箱と同じ区切りにいる辺の無い箱は、区切りの外へ出せないので isolateToEnd では端へ寄らない。一度配置して、
// 同じ段で左右を辺のある箱に挟まれたものだけを区切りのいちばん下の段 (区切りの辺のある箱の最も深い段) へ沈め、
// 配置し直す。挟まれていない箱まで沈めると、区切りが横に広がって図全体の並びが組み替わる (配置の評価で、人は
// 沈めない配置を選んだ)。
// view (見える領域の { width, height } と、図の下に並ぶ枠の高さ below) を渡すと、つながらない区切りを折り返して
// (foldLone)、全体表示の拡大率がいちばん大きくなる並びを選ぶ。同じ拡大率なら折り返さず、次に行の少ないほうを採る。
// それでも 100% で収まらなければ、同じノードだけを待たせるノードを縦に積む (stacks.js)。積むと同じ高さが同じ深さを
// 表さなくなるので、拡大率が STACK_GAIN 倍以上になるときだけ選ぶ。積むと幅が縮むので、区切りの折り返しを選び直す。
export function layout(tree, links, depth, view) {
  const flat = sinkFlanked(tree, links, depth);
  if (!view) return flat.placed;
  const zoom = (p) => Math.min(1, view.width / p.width, view.height / (p.height + (view.below ?? 0)));
  const better = (a, b) => (zoom(b.placed) > zoom(a.placed) ? b : a);
  const units = loneUnits(tree, links);
  const most = Math.max(0, ...[...units.values()].map((us) => us.length));
  // foldBest は from から、つながらない区切りを折り返した並びのうちいちばん良いものを選ぶ。
  const foldBest = (from, stacks) => {
    let best = from;
    for (let per = most, rows = 0; per > 0 && zoom(best.placed) < 1; per--) {
      if (Math.ceil(most / per) === rows) continue;
      rows = Math.ceil(most / per);
      const level = foldLone(tree, flat.depth, units, per);
      best = better(best, { placed: { ...place(tree, links, level, stacks), folded: true }, depth: level });
    }
    return best;
  };
  const plain = foldBest(flat, []);
  if (zoom(plain.placed) === 1) return plain.placed;
  const groups = fanGroups(tree, links, depth);
  const tallest = Math.min(MAX_STACK, Math.max(0, ...groups.map((g) => g.length)));
  let stacked = plain;
  for (let high = 2; high <= tallest; high++) {
    const stacks = cut(groups, high);
    stacked = better(stacked, { placed: { ...place(tree, links, plain.depth, stacks), folded: true }, depth: plain.depth, cut: stacks });
  }
  if (stacked.cut) stacked = foldBest(stacked, stacked.cut);
  return zoom(stacked.placed) >= STACK_GAIN * zoom(plain.placed) ? stacked.placed : plain.placed;
}

// loneUnits は session の枠の key → その直の子のうち、中身がどの辺ともつながらないもの (区切りか、session へ直に入る
// 箱) ごとのノードの key の並び。
function loneUnits(tree, links) {
  const linked = new Set(links.flatMap((l) => [l.before, l.after]));
  const parent = new Map(tree.frames.map((f) => [f.key, f.parent]));
  const units = new Map();
  for (const { key } of tree.nodes) {
    const frame = tree.parentOf.get(key);
    if (frame === undefined) continue;
    const top = parent.get(frame) ?? frame;
    const unit = top === frame ? key : frame;
    if (!units.has(top)) units.set(top, new Map());
    units.get(top).set(unit, [...(units.get(top).get(unit) ?? []), key]);
  }
  return new Map([...units].map(([top, us]) => [top, [...us.values()].filter((keys) => !keys.some((k) => linked.has(k)))]));
}

// foldLone は、つながらない区切りを session の辺のある箱の最も深い段の下へ、1 行に per 個ずつ送った段を返す。辺を
// 持たない箱の段は前提の深さを表さないので、動かしても図の意味は変わらない。段を共有しない区切りは dagre が上下に積む。
function foldLone(tree, depth, units, per) {
  const parent = new Map(tree.frames.map((f) => [f.key, f.parent]));
  const out = new Map(depth);
  for (const [top, us] of units) {
    const lone = new Set(us.flat());
    let below = 0;
    for (const [k, f] of tree.parentOf) if ((parent.get(f) ?? f) === top && !lone.has(k)) below = Math.max(below, (depth.get(k) ?? 0) + 1);
    us.forEach((keys, i) => keys.forEach((k) => out.set(k, below + Math.floor(i / per))));
  }
  return out;
}

// sinkFlanked は挟まれた箱を沈めた配置と、その段を返す。
function sinkFlanked(tree, links, depth) {
  const first = place(tree, links, depth);
  const linked = new Set(links.flatMap((l) => [l.before, l.after]));
  const deepest = new Map();
  for (const [k, f] of tree.parentOf) if (linked.has(k)) deepest.set(f, Math.max(deepest.get(f) ?? 0, depth.get(k) ?? 0));
  const flanked = (k) => {
    const c = first.pos.get(k);
    const row = [...first.pos].filter(([o, p]) => linked.has(o) && Math.abs(p.y - c.y) < NODE_H / 2).map(([, p]) => p.x);
    return row.some((x) => x < c.x) && row.some((x) => x > c.x);
  };
  const sunk = [...tree.parentOf].filter(([k, f]) => !linked.has(k) && deepest.has(f) && deepest.get(f) !== (depth.get(k) ?? 0) && flanked(k));
  if (sunk.length === 0) return { placed: first, depth };
  const moved = new Map(depth);
  for (const [k, f] of sunk) moved.set(k, deepest.get(f));
  return { placed: place(tree, links, moved), depth: moved };
}

// place は stacks (stacks.js の cut) の列を 1 つの高いノードとして dagre に渡し、列の中のノードの位置は後から決める。
function place(tree, links, depth, stacks = []) {
  const connected = tree.nodes;
  const stackOf = new Map(stacks.flatMap((st) => st.keys.map((k) => [k, st])));
  // unitOf はノードを dagre に渡す key (積んだノードは列の key)。
  const unitOf = (key) => stackOf.get(key)?.key ?? key;
  const levels = new Map(depth);
  for (const st of stacks) levels.set(st.key, depth.get(st.keys[0]) ?? 0);
  const g = new dagre.graphlib.Graph({ compound: true });
  // 高さの違うノードが並ぶ段は上をそろえる。列の無い図はどのノードも同じ高さなので、そろえ方で変わらない。
  g.setGraph({ rankdir: "TB", rankalign: "top", ranker: rankByDepth(levels), nodesep: GAP_X, ranksep: GAP_Y, marginx: MARGIN_X, marginy: MARGIN_Y });
  g.setDefaultEdgeLabel(() => ({}));
  for (const n of connected) {
    const st = stackOf.get(n.key);
    g.setNode(unitOf(n.key), st ? { width: NODE_W + 2 * STACK_PAD, height: st.keys.length * (NODE_H + STACK_PAD) + STACK_PAD } : { width: NODE_W, height: NODE_H });
  }
  for (const f of tree.frames) g.setNode(f.key, {});
  for (const f of tree.frames) if (f.parent) g.setParent(f.key, f.parent);
  for (const [key, parent] of tree.parentOf) g.setParent(unitOf(key), parent);
  const rest = [];
  for (const l of links) {
    const before = unitOf(l.before);
    if (!g.hasNode(before) || !g.hasNode(l.after)) continue;
    if ((levels.get(l.after) ?? 0) > (levels.get(before) ?? 0)) g.setEdge(before, l.after);
    else rest.push(l);
  }
  const linked = new Set(links.filter((l) => g.hasNode(unitOf(l.before)) && g.hasNode(l.after)).flatMap((l) => [unitOf(l.before), l.after]));
  dagre.layout(g, { customOrder: (lg, order) => transposeOrder(lg, order, linked) });
  // renderGraph は connected が空なら layout を呼ばないので、ここでは空を見ない。
  fitEdges(g, MARGIN_X, MARGIN_Y);
  const pos = new Map(
    connected.map((n) => {
      const c = g.node(unitOf(n.key));
      const at = stackOf.get(n.key)?.keys.indexOf(n.key);
      return [n.key, at === undefined ? c : { x: c.x, y: c.y - c.height / 2 + STACK_PAD + NODE_H / 2 + at * (NODE_H + STACK_PAD) }];
    }),
  );
  const boxes = new Map(tree.frames.map((f) => [f.key, g.node(f.key)]));
  const columns = stacks.map((st) => {
    const { x, y, width, height } = g.node(st.key);
    return { ...st, x, y, width, height };
  });
  const back = rest.map((l) => {
    const a = pos.get(l.before);
    const b = pos.get(l.after);
    return { ...l, points: [{ x: a.x, y: a.y }, { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, { x: b.x, y: b.y }] };
  });
  return { g, pos, boxes, back, stacks: columns, width: g.graph().width, height: g.graph().height };
}

// uprightEnds は中の点が 1 つの辺の中の点を、段の間の 1/4 と 3/4 の高さの 2 点に分ける。1 つの点は両端が共有するので
// spreadPorts が端の真上・真下へ寄せられず、横に離れた箱へ寝たまま入る。中の点は dagre が段の間の中央に置く。箱の縁から
// 測ると、高い列と並ぶ低い箱から出る線が列の横で寝て、列の上を通る。折り返した図にだけ使う (人の評価で、折り返しの無い
// 図は分けない線が選ばれた)。
function uprightEnds(points, from, to) {
  if (points.length !== 3) return points;
  const [a, mid, b] = points;
  return [a, { x: from.x, y: mid.y - GAP_Y / 4 }, { x: to.x, y: mid.y + GAP_Y / 4 }, b];
}

// scene は線のある図の描く形状 (ノードの中心、枠の矩形、端を置き直した辺の点列、全体の大きさ) を返す。描画と配置の
// 評価 (quality.js) が同じ形状を見るよう、DOM に触れずに組む。edges は links のうち描く辺で、links の項目に points を足したもの。
// 積んだ列 (stacks) からの辺は 1 本にまとめ、列のいちばん下のノードの辺に、列のノードの key (stack) と元の辺 (links) を足す。
// view は layout に渡す見える領域。
export function scene(tree, links, depth, view) {
  const { g, pos, boxes, back, stacks, width, height, folded } = layout(tree, links, depth, view);
  // ends は辺の端を置く箱の中心。列から出る辺は、列の下辺から出るよう、いちばん下のノードを余白の分だけ下げて渡す。
  const ends = new Map(pos);
  for (const st of stacks) {
    const last = pos.get(st.keys.at(-1));
    ends.set(st.keys.at(-1), { x: last.x, y: last.y + STACK_PAD });
  }
  const pointsOf = (l, from) => {
    const { points } = g.edge(from, l.after);
    return folded ? uprightEnds(points, ends.get(l.before), ends.get(l.after)) : points;
  };
  const single = links.filter((l) => g.hasEdge(l.before, l.after)).map((l) => ({ ...l, points: pointsOf(l, l.before) }));
  const bundled = stacks.map((st) => ({ ...st.links.at(-1), stack: st.keys, links: st.links, points: pointsOf(st.links.at(-1), st.key) }));
  const edges = spreadPorts([...single, ...bundled, ...back], ends, NODE_W, NODE_H, { frames: [...boxes.values()], pad: FRAME_PAD });
  return { pos, boxes, edges, stacks, width, height };
}
