// 配置の評価の ratchet が測る図。どれも今のコードの scene で描く。
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { frameTree, partition, placeRefs } from "../src/column.js";
import { Graph } from "../src/graph.js";
import { scene } from "../src/layout.js";
import { crossedTree, farTree } from "./trees.js";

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

// cases は [id, scene] の並び。
export function cases() {
  const deps = JSON.parse(fs.readFileSync(path.join(here, "fixtures", "deps.json"), "utf8"));
  const fromTree = ({ tree, links, depth }) => scene(tree, links, depth);
  return [
    ["crossed", fromTree(crossedTree())],
    ["crossed-lone", fromTree(crossedTree({ lone: true }))],
    ["far", fromTree(farTree())],
    ["deps", depsScene(deps, false)],
    ["deps-completed", depsScene(deps, true)],
  ];
}
