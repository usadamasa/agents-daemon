// 同じノードだけを待たせているノードを縦の列に積む組を決める。列から行き先へは線を 1 本だけ描くので、1 本の線が列の
// どのノードにも当てはまるよう、行き先、枠、段、線の見た目の全部が同じノードだけを組にする。
import { ENDED } from "./column.js";

// fanGroups は積めるノードの組を、ノードの key と辺の並び ([{ key, link }]) で返す。積めるのは、入ってくる辺が無く、
// 段が下へ進む辺を 1 本だけ出すノード。link の lane は呼び手が付ける線の見た目の区別 (最長の鎖)。組の中は終わったものを
// 先に並べ、終わっていないものを列の下 (行き先の近く) に置く。
export function fanGroups(tree, links, depth) {
  const nodes = new Map(tree.nodes.map((n) => [n.key, n]));
  const used = links.filter((l) => nodes.has(l.before) && nodes.has(l.after));
  const fed = new Set(used.map((l) => l.after));
  const outs = new Map();
  for (const l of used) outs.set(l.before, [...(outs.get(l.before) ?? []), l]);
  const groups = new Map();
  for (const key of nodes.keys()) {
    const [link, ...others] = outs.get(key) ?? [];
    const level = depth.get(key) ?? 0;
    if (link === undefined || others.length > 0 || fed.has(key) || (depth.get(link.after) ?? 0) <= level) continue;
    const id = JSON.stringify([link.after, tree.parentOf.get(key) ?? "", level, link.kind ?? "", link.lane ?? ""]);
    groups.set(id, [...(groups.get(id) ?? []), { key, link }]);
  }
  const ended = (m) => (ENDED.has(nodes.get(m.key).state) ? 0 : 1);
  return [...groups.values()].filter((g) => g.length > 1).map((g) => g.sort((a, b) => ended(a) - ended(b)));
}

// cut は組を 1 列 high 個までの列に、高さをならして切る。1 個だけの列は積まずにノードのまま残す。key は dagre に渡す列のノードの key で、枠と
// ノードの key と重ならないよう "\0stack:" で始める。
export function cut(groups, high) {
  const stacks = [];
  for (const g of groups) {
    const columns = Math.ceil(g.length / high);
    for (let i = 0; i < columns; i++) {
      const part = g.slice(Math.ceil((i * g.length) / columns), Math.ceil(((i + 1) * g.length) / columns));
      if (part.length > 1) stacks.push({ key: `\0stack:${part[0].key}`, keys: part.map((m) => m.key), links: part.map((m) => m.link) });
    }
  }
  return stacks;
}
