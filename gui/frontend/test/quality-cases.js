// 配置の評価の ratchet が測る図。どれも今のコードの scene で描く。
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { frameTree, partition, placeRefs } from "../src/column.js";
import { Graph } from "../src/graph.js";
import { scene } from "../src/layout.js";
import { crossedTree, fanTree, farTree, wideTree } from "./trees.js";

const here = path.dirname(fileURLToPath(import.meta.url));
export const BASELINE = path.join(here, "fixtures", "quality", "baseline.json");

// depsScene は deps の JSON を renderGraph と同じ手順 (view、partition、placeRefs、frameTree) で線のある図にして描く。
export function depsScene(data, showCompleted) {
  const graph = new Graph(data.graph);
  const { nodes, links, depth } = graph.view(showCompleted);
  const { connected, free } = partition(nodes, links, data.graph.column_order);
  const tree = frameTree(connected, free, data.rex_placement, placeRefs(graph.nodes, graph.links));
  return scene(tree, links, depth);
}

// freeze は scene を JSON に書ける形 (pos は key → {x, y}、boxes と stacks は矩形の並び、edges は before、after、stack、points) にする。
// thaw はその逆で、measure に渡せる形に戻す。fixture に凍結した形状と、人の評価のページの入力に使う。
export function freeze(s) {
  return {
    pos: Object.fromEntries([...s.pos].map(([k, p]) => [k, { x: p.x, y: p.y }])),
    boxes: [...s.boxes.values()].map((b) => ({ x: b.x, y: b.y, width: b.width, height: b.height })),
    edges: s.edges.map((e) => ({ before: e.before, after: e.after, ...(e.stack ? { stack: e.stack } : {}), points: e.points.map((p) => ({ x: p.x, y: p.y })) })),
    stacks: s.stacks.map((b) => ({ x: b.x, y: b.y, width: b.width, height: b.height })),
  };
}

export function thaw(o) {
  return { pos: new Map(Object.entries(o.pos)), boxes: new Map(o.boxes.map((b, i) => [`f${i}`, b])), edges: o.edges };
}

// cases は [id, scene] の並び。
export function cases() {
  const deps = JSON.parse(fs.readFileSync(path.join(here, "fixtures", "deps.json"), "utf8"));
  const wide = wideTree();
  const fan = fanTree();
  const fromTree = ({ tree, links, depth }) => scene(tree, links, depth);
  return [
    ["crossed", fromTree(crossedTree())],
    ["crossed-lone", fromTree(crossedTree({ lone: true }))],
    ["far", fromTree(farTree())],
    ["wide", scene(wide.tree, wide.links, wide.depth, { width: 1288, height: 420 })],
    ["fan", scene(fan.tree, fan.links, fan.depth, { width: 1288, height: 403 })],
    ["deps", depsScene(deps, false)],
    ["deps-completed", depsScene(deps, true)],
  ];
}
