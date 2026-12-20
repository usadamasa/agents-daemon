// 配置のテストと配置の評価の ratchet が共有する入力 (layout と scene の tree、links、depth)。

// session の枠 1 つに window の区切りを 6 つ並べた図。区切りとノードと辺の並び、段は、2 本の辺が左右から同じ区切りへ
// 入って交差した実データの形を写した (dagre の並びは入力の順で変わるので、順も写す)。区切り H の中で、右の区切り W
// から来る辺を受ける lane1 と、左の区切り P から来る辺を受ける lane3 が同じ段に並ぶ。lone は lane2 を辺の無い
// 最上段の箱にした形 (O から lane2 への辺が無い)。
export function crossedTree({ lone = false } = {}) {
  const top = "\0s";
  const windows = ["P", "W", "S", "O", "H", "G"];
  const frames = [{ key: top, label: "session", level: "h2" }, ...windows.map((w) => ({ key: `${top}\0${w}`, label: w, level: "h3", parent: top }))];
  const members = [
    ["p0", 0, "P"],
    ["w0", 0, "W"],
    ["p1", 1, "P"],
    ["s0", 0, "S"],
    ["wPR", 1, "W"],
    ["s1", 1, "S"],
    ["o0", 0, "O"],
    ["sPR", 2, "S"],
    ["pPR", 2, "P"],
    ["lane1", 2, "H"],
    ["lane3", 2, "H"],
    ["lane2", lone ? 0 : 1, "H"],
    ["g0", 0, "G"],
  ];
  const links = [
    ["wPR", "lane1"],
    ["s1", "sPR"],
    ["o0", "lane2"],
    ["w0", "wPR"],
    ["p1", "pPR"],
    ["p1", "lane3"],
    ["s0", "s1"],
    ["p0", "p1"],
  ]
    .filter(([, after]) => !(lone && after === "lane2"))
    .map(([before, after]) => ({ before, after, kind: "edge" }));
  return {
    tree: { nodes: members.map(([key]) => ({ key })), frames, parentOf: new Map(members.map(([key, , w]) => [key, `${top}\0${w}`])) },
    links,
    depth: new Map(members.map(([key, d]) => [key, d])),
  };
}

// session の枠 1 つに、辺のある区切り 2 つ (chain は 1 対 1、fan は 7 個から 1 個へ) と、中身がどの辺とも
// つながらない区切りを lone 個並べた図。段は実データの写し。どの箱も最上段か次の段にあり、折り返さないと横に長くなる。
export function wideTree({ lone = 5 } = {}) {
  const top = "\0s";
  const loners = Array.from({ length: lone }, (_, i) => `L${i}`);
  const windows = ["chain", "fan", ...loners];
  const frames = [{ key: top, label: "session", level: "h2" }, ...windows.map((w) => ({ key: `${top}\0${w}`, label: w, level: "h3", parent: top }))];
  const sources = Array.from({ length: 7 }, (_, i) => `f${i}`);
  const members = [
    ["c0", 0, "chain"],
    ...sources.map((k) => [k, 0, "fan"]),
    ["c1", 1, "chain"],
    ["sink", 1, "fan"],
    ...loners.map((w) => [`n${w}`, 0, w]),
  ];
  const links = [["c0", "c1"], ...sources.map((k) => [k, "sink"])].map(([before, after]) => ({ before, after, kind: "edge" }));
  return {
    tree: { nodes: members.map(([key]) => ({ key })), frames, parentOf: new Map(members.map(([key, , w]) => [key, `${top}\0${w}`])) },
    links,
    depth: new Map(members.map(([key, d]) => [key, d])),
    loners: loners.map((w) => `${top}\0${w}`),
    linkedWindows: [`${top}\0chain`, `${top}\0fan`],
  };
}

// 1 つのノードへ 9 個のノードから辺が集まる区切り fan と、鎖の区切り 3 つを持つ図。段と、辺の種類の混ざり方と、完了した
// ノードの並びは実データの写し。つながらない区切りは無く、横に長い理由は fan の 9 個だけ。
export function fanTree() {
  const [s, t] = ["\0s", "\0t"];
  const sources = Array.from({ length: 9 }, (_, i) => `f${i}`);
  const members = [
    ["a0", 0, `${s}\0A`],
    ["a1", 1, `${s}\0A`],
    ["b0", 1, `${s}\0B`],
    ["b1", 2, `${s}\0B`],
    ...sources.map((k) => [k, 0, `${s}\0fan`]),
    ["sink", 1, `${s}\0fan`],
    ["x0", 0, `${t}\0X`],
    ["x1", 1, `${t}\0X`],
  ];
  const state = (k) => (/^f[1-7]$/.test(k) ? "completed" : "waiting");
  const links = [["a0", "a1", "edge"], ["a0", "b0", "edge"], ["b0", "b1", "edge"], ["x0", "x1", "edge"], ...sources.map((k) => [k, "sink", k === "f0" ? "edge" : "task"])].map(([before, after, kind]) => ({ before, after, kind }));
  const frame = (key, parent) => ({ key, label: key.split("\0").at(-1), level: parent ? "h3" : "h2", ...(parent ? { parent } : {}) });
  return {
    tree: {
      nodes: members.map(([key]) => ({ key, state: state(key) })),
      frames: [frame(s), frame(`${s}\0A`, s), frame(`${s}\0B`, s), frame(`${s}\0fan`, s), frame(t), frame(`${t}\0X`, t)],
      parentOf: new Map(members.map(([key, , w]) => [key, w])),
    },
    links,
    depth: new Map(members.map(([key, d]) => [key, d])),
    sources,
  };
}

// session の枠 1 つに window の区切りを 4 つ並べた図。区切りとノードと辺の並び、段は実データの写し。gh の a から
// 隣の段の uc の u へ辺が出る。dagre の並べ替えは交差の数だけを見るので、交差の数が同じなら uc を gh から最も遠い
// 端へ置き、a→u の線が間の 2 つの区切りの上を横切る。
export function farTree() {
  const top = "\0s";
  const windows = ["gh", "uc", "dry", "har"];
  const frames = [{ key: top, label: "session", level: "h2" }, ...windows.map((w) => ({ key: `${top}\0${w}`, label: w, level: "h3", parent: top }))];
  const members = [
    ["a", 0, "gh"],
    ["u", 1, "uc"],
    ["t5", 2, "dry"],
    ["s2", 3, "dry"],
    ["p688", 4, "dry"],
    ["p54", 1, "gh"],
    ["p55", 2, "uc"],
    ["t6", 4, "har"],
    ["t7", 2, "har"],
    ["h", 0, "har"],
  ];
  const links = [
    ["s2", "p688"],
    ["s2", "t6"],
    ["a", "p54"],
    ["a", "u"],
    ["a", "t6"],
    ["u", "p55"],
    ["u", "t5"],
    ["u", "t7"],
    ["t5", "s2"],
    ["u", "s2"],
  ].map(([before, after]) => ({ before, after, kind: "edge" }));
  return {
    tree: { nodes: members.map(([key]) => ({ key })), frames, parentOf: new Map(members.map(([key, , w]) => [key, `${top}\0${w}`])) },
    links,
    depth: new Map(members.map(([key, d]) => [key, d])),
    frameOf: (key) => `${top}\0${members.find(([k]) => k === key)[2]}`,
    windows: windows.map((w) => `${top}\0${w}`),
  };
}
