import { test } from "node:test";
import assert from "node:assert/strict";
import { Graph } from "../src/graph.js";
import { canDismiss, candidates } from "../src/ops.js";
import { SEEDS, forSeeds } from "./random.js";

const node = (key, extra = {}) => ({ key, kind: "task", state: "pending", title: key, live: true, depth: 0, downstream: 0, parked: 0, memos: [], blocked_by: [], deadlock: false, halted: false, stuck: false, endpoint: true, ...extra });

const STATES = ["pending", "in_progress", "working", "completed", "exited", "dropped"];

// closure は from から辺を 1 本以上たどって着くノード (from 自身は除く) を、総当たりの反復で数える。
function closure(keys, links, from) {
  const seen = new Set();
  for (let changed = true; changed; ) {
    changed = false;
    for (const l of links) {
      if ((l.before === from || seen.has(l.before)) && !seen.has(l.after) && keys.includes(l.after)) {
        seen.add(l.after);
        changed = true;
      }
    }
  }
  seen.delete(from);
  return seen;
}

// randomGraph はセッション (sid:) とそのタスク、参照を混ぜ、輪を含む任意の辺を張った依存図。
function randomGraph(r) {
  const nodes = [];
  for (const s of ["s1", "s2", "s3"].slice(0, r.int(1, 3))) {
    nodes.push(node(`sid:${s}`, { kind: "session", session_id: s, state: r.pick(STATES), endpoint: r.bool(0.8) }));
    for (let i = 1; i <= r.int(0, 3); i++) nodes.push(node(`task:${s}/${i}`, { session_id: s, state: r.pick(STATES), endpoint: r.bool(0.8) }));
  }
  for (let i = 1; i <= r.int(0, 2); i++) nodes.push(node(`pr:o/r#${i}`, { kind: "ref", session_id: undefined, state: r.pick(STATES), endpoint: r.bool(0.8) }));
  const keys = nodes.map((n) => n.key);
  const links = [];
  for (let k = r.int(0, keys.length * 2); k > 0; k--) {
    const [before, after] = [r.pick(keys), r.pick(keys)];
    if (before !== after) links.push({ before, after, kind: "edge" });
  }
  return { nodes: r.shuffle(nodes), links };
}

// 輪を含む任意の依存図で、reach と upstream は止まり、辺をたどって着くノードと一致する。「先に済ませるタスク」の候補は、
// 足すと輪になるもの (自分、既にある上流、下流) と、セッションのノード (sid:) と同じセッションのものの組を含まない。
// sid:S は S のタスクへ解かれるので、その組の辺は S のタスクどうしの待ちの輪になる (#533)。
test("candidates: 輪を含む任意の依存図で、足すと待ちの輪になるノードを候補に出さない (#533)", () => {
  forSeeds(SEEDS, (r) => {
    const data = randomGraph(r);
    const g = new Graph(data);
    const keys = data.nodes.map((n) => n.key);
    const reversed = data.links.map((l) => ({ before: l.after, after: l.before }));
    for (const selected of data.nodes) {
      const input = `selected=${selected.key} ${JSON.stringify(data)}`;
      const down = closure(keys, data.links, selected.key);
      assert.deepEqual(g.reach(selected.key), down, input);
      assert.deepEqual(g.upstream(selected.key), closure(keys, reversed, selected.key), input);
      for (const c of candidates(g, selected)) {
        const why = `${c.key} ${input}`;
        assert.ok(c.endpoint && c.key !== selected.key, why);
        assert.ok(!down.has(c.key), `下流 ${why}`);
        assert.ok(!data.links.some((l) => l.before === c.key && l.after === selected.key), `既にある上流 ${why}`);
        const sid = c.key.startsWith("sid:") || selected.key.startsWith("sid:");
        assert.ok(!(sid && c.session_id === selected.session_id), `同じセッションの sid: の組 ${why}`);
        assert.ok(c.state !== "completed" && c.state !== "exited", why);
      }
    }
  });
});

// canDismiss が真になるのは、daemon が書いた依存図の生きていないノードのうち、終了したセッションの置き場 (タスク、
// 作業、端点だけで残ったセッションの置き場で、session_id を持つもの) と、済んだ issue / PR の置き場だけ。
// 種類を否定 (todo でない) で許すと、名指ししていない置き場まで外せてしまう (#484、#521)。
test("canDismiss: 真になるのは終了したセッションの置き場と、済んだ issue / PR の置き場だけ (#521)", () => {
  forSeeds(SEEDS * 10, (r) => {
    const n = {
      key: r.pick(["task:s1/1", "sid:s1", "pr:o/r#1", "issue:o/r#2", "todo:s1/1", "memo:1"]),
      kind: r.pick(["task", "session", "ref", "todo", "memo", "other"]),
      state: r.pick(STATES),
      live: r.bool(),
      session_id: r.pick([undefined, "", "s1"]),
      ref_kind: r.pick([undefined, undefined, "pr", "issue"]),
    };
    const data = r.bool(0.8) ? { updated_at: "2026-11-06T00:00:00Z" } : {};
    if (!canDismiss(n, data)) return;
    const input = JSON.stringify({ n, data });
    assert.ok(data.updated_at !== undefined && !n.live, input);
    if (n.ref_kind !== undefined) {
      assert.equal(n.state, "completed", input);
      return;
    }
    assert.ok(n.session_id !== undefined, input);
    assert.ok(n.kind === "task" || n.kind === "session" || (n.kind === "ref" && n.state === "exited"), input);
  });
});
