// 性質のテスト (*.invariants.test.js) の乱択の補助。依存を足さないよう、seed 付きの mulberry32 を使う。
// 失敗の文面に seed を出し、同じ seed で同じ入力を作り直せるようにする。

// rng は seed から決まる乱数の列を返す。
export function rng(seed) {
  let a = seed >>> 0;
  const next = () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  return {
    next,
    // int は lo 以上 hi 以下の整数。
    int: (lo, hi) => lo + Math.floor(next() * (hi - lo + 1)),
    pick: (xs) => xs[Math.floor(next() * xs.length)],
    bool: (p = 0.5) => next() < p,
    // shuffle は xs を並べ替えた写し。
    shuffle: (xs) => {
      const out = [...xs];
      for (let i = out.length - 1; i > 0; i--) {
        const j = Math.floor(next() * (i + 1));
        [out[i], out[j]] = [out[j], out[i]];
      }
      return out;
    },
  };
}

// randomFigure は layout に渡す図 (frameTree と同じ形の枠と、辺と、バイナリと同じ最長の深さの段) を返す。枠は rex の
// session (h2) と、その下の window の区切り (h3)。ノードは区切りか session の枠へ直に入る。cycles が真なら、段を
// 下へ進まない辺 (待ちの輪) も足す。ノード、枠、辺の入力の順は混ぜる (dagre の並びは入力の順で変わる)。
export function randomFigure(r, { nodes: maxNodes = 12, cycles = false } = {}) {
  const frames = [];
  const parents = [];
  const sessions = r.int(1, 2);
  for (let s = 0; s < sessions; s++) {
    const top = `\0rex:S${s}`;
    frames.push({ key: top, label: `S${s}`, level: "h2" });
    parents.push(top);
    const windows = r.int(0, 4);
    for (let w = 0; w < windows; w++) {
      const key = `${top}\0W${w}`;
      frames.push({ key, label: `W${w}`, level: "h3", parent: top });
      parents.push(key, key);
    }
  }
  const keys = Array.from({ length: r.int(2, maxNodes) }, (_, i) => `n${i}`);
  const parentOf = new Map(keys.map((k) => [k, r.pick(parents)]));
  const pairs = [];
  for (let i = 0; i < keys.length; i++) for (let j = i + 1; j < keys.length; j++) if (r.bool(Math.min(0.5, 2 / keys.length))) pairs.push([keys[i], keys[j]]);
  // 辺の無いノードは、同じ枠に辺のあるノードがあるときだけ図に入る (frameTree が引き入れる)。ここでは区別せず全部入れる。
  const depth = new Map(keys.map((k) => [k, 0]));
  for (let round = 0; round < keys.length; round++) for (const [a, b] of pairs) depth.set(b, Math.max(depth.get(b), depth.get(a) + 1));
  if (cycles) {
    for (let k = r.int(1, 3); k > 0; k--) {
      const [a, b] = [r.pick(keys), r.pick(keys)];
      if (a !== b && depth.get(b) <= depth.get(a) && !pairs.some(([x, y]) => x === a && y === b)) pairs.push([a, b]);
    }
  }
  const used = new Set(parentOf.values());
  const liveFrames = frames.filter((f) => used.has(f.key) || frames.some((c) => c.parent === f.key && used.has(c.key)));
  return {
    tree: { nodes: r.shuffle(keys).map((key) => ({ key })), frames: r.shuffle(liveFrames), parentOf },
    links: r.shuffle(pairs).map(([before, after]) => ({ before, after, kind: "edge" })),
    depth,
  };
}

// SEEDS は 1 つの性質で回す seed の数。
export const SEEDS = 300;

// forSeeds は seed を 1 から n まで回し、body が投げた失敗に seed を添えて投げ直す。
export function forSeeds(n, body) {
  for (let seed = 1; seed <= n; seed++) {
    try {
      body(rng(seed), seed);
    } catch (err) {
      // 失敗の表示は stack を使うので、message と stack の両方に seed を足す。
      err.message = `seed=${seed}: ${err.message}`;
      if (typeof err.stack === "string") err.stack = `seed=${seed}: ${err.stack}`;
      throw err;
    }
  }
}
