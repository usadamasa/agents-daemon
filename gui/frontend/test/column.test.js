import { test } from "node:test";
import assert from "node:assert/strict";
import { GROUP_W, TONES, fitGroups, fitLimit, frameTree, groupByRex, groupHeight, groupSize, heads, partition, placeGroups, placeRefs, rexTones, spread } from "../src/column.js";

const keys = (nodes) => nodes.map((n) => n.key);

test("partition は辺の端のノードを図に、辺の無い動いているノードを free に、辺の無い終わったノードを ended に分ける", () => {
  const nodes = [
    { key: "A", state: "working" },
    { key: "B", state: "exited" },
    { key: "X", state: "pending" },
    { key: "Y", state: "exited" },
    { key: "Z", state: "completed" },
  ];
  const links = [{ before: "A", after: "B" }];
  const { connected, free, ended } = partition(nodes, links, ["Z", "B", "X", "Y", "A"]);
  assert.deepEqual(keys(connected), ["A", "B"]);
  assert.deepEqual(keys(free), ["X"]);
  assert.deepEqual(keys(ended), ["Z", "Y"]);
});

test("partition は column_order の順に free を並べ、無いノードは受け取った順で後ろに足す (column_order を出さない古いバイナリ)", () => {
  const nodes = [{ key: "X" }, { key: "Y" }, { key: "Z" }];
  assert.deepEqual(keys(partition(nodes, [], undefined).free), ["X", "Y", "Z"]);
  assert.deepEqual(keys(partition(nodes, [], ["Z"]).free), ["Z", "X", "Y"]);
});

const rex = (session, window, label = window) => ({ session_id: session, session_label: `${session}-label`, window_id: window, window_label: label });
// shape は枠を見出し、小見出しごとのカードの key で返す。
const shape = (groups) => groups.map((g) => ({ label: g.label, parts: g.parts.map((p) => [p.label, keys(p.nodes)]) }));

test("groupByRex は rex の session ごとに最初に現れた順で枠にし、中を window ごとに最初に現れた順で区切る", () => {
  const nodes = [
    { key: "b1", kind: "task", session_id: "sb", session: "beta", rex: rex("S2", "w3") },
    { key: "a1", kind: "task", session_id: "sa", session: "alpha", rex: rex("S1", "w1") },
    { key: "c1", kind: "task", session_id: "sc", session: "gamma", rex: rex("S1", "w2") },
    { key: "a2", kind: "task", session_id: "sa", session: "alpha", rex: rex("S1", "w1") },
  ];
  assert.deepEqual(shape(groupByRex(nodes)), [
    { label: "S2-label", parts: [["w3", ["b1"]]] },
    { label: "S1-label", parts: [["w1", ["a1", "a2"]], ["w2", ["c1"]]] },
  ]);
  assert.deepEqual(keys(groupByRex(nodes)[1].nodes), ["a1", "a2", "c1"]);
});

test("groupByRex は置き場の分からない生きているノードを 1 つの枠にまとめ、中を Claude のセッションで区切る (同じ名前でも session_id で分ける)", () => {
  const groups = groupByRex(
    [
      { key: "a", kind: "task", session_id: "s1", session: "same" },
      { key: "r", kind: "task", session_id: "s3", session: "other", rex: rex("S1", "w1") },
      { key: "b", kind: "task", session_id: "s2", session: "same" },
      { key: "c", kind: "task", session_id: "s1", session: "same" },
    ],
    true,
  );
  assert.deepEqual(shape(groups), [
    { label: "Rex placement unknown", parts: [["same", ["a", "c"]], ["same", ["b"]]] },
    { label: "S1-label", parts: [["w1", ["r"]]] },
  ]);
});

// daemon の live は rex の block からしか立たないので、置き場の無い生きているノードは rex の外ではなく、daemon が置き場を
// 書けていない。置き場を書く前の daemon (rex_placement が無い) なら、daemon の更新を促す見出しにする (#662)。
test("groupByRex は置き場を書かない daemon のとき、置き場の無いノードの枠を daemon の更新を促す見出しにする", () => {
  const node = { key: "a", kind: "task", session_id: "s1", session: "same" };
  assert.deepEqual(groupByRex([node], false).map((g) => g.label), ["Rex placement unknown: update the daemon"]);
  assert.deepEqual(groupByRex([node], undefined).map((g) => g.label), ["Rex placement unknown: update the daemon"]);
});

test("groupByRex は window に置かれていない block のノードを小見出しの無い区切りにする", () => {
  const groups = groupByRex([{ key: "d", kind: "task", session_id: "s1", session: "x", rex: { session_id: "S1", session_label: "work" } }]);
  assert.deepEqual(shape(groups), [{ label: "work", parts: [["", ["d"]]] }]);
  assert.equal(heads(groups[0]), 0);
});

test("groupByRex はセッションを持たない参照を「参照」の枠にまとめ、小見出しを付けない", () => {
  const groups = groupByRex([
    { key: "pr:1", kind: "ref" },
    { key: "issue:2", kind: "ref" },
  ]);
  assert.deepEqual(shape(groups), [{ label: "Refs", parts: [["", ["pr:1", "issue:2"]]] }]);
});

// 参照の置き場 (#727)。PR を作ったセッション (辺の before) の window に置き、作ったセッションが終わっていれば待っている側
// (after) の window に置く。
const pr = (key, state = "waiting") => ({ key, kind: "ref", ref_kind: "pr", state });
const anchorKeys = (refs) => Object.fromEntries([...refs.anchor].map(([k, n]) => [k, n.key]));

test("placeRefs は参照を、生きているセッションの上流のノード (PR を作ったセッション) に結びつける", () => {
  const nodes = [
    pr("pr:o/r#1"),
    { key: "mk", kind: "task", state: "completed", live: true, rex: rex("S1", "w1") },
    { key: "wait", kind: "task", state: "pending", live: true, rex: rex("S1", "w2") },
  ];
  const links = [
    { before: "mk", after: "pr:o/r#1", kind: "edge" },
    { before: "pr:o/r#1", after: "wait", kind: "edge" },
  ];
  assert.deepEqual(anchorKeys(placeRefs(nodes, links)), { "pr:o/r#1": "mk" });
});

test("placeRefs は作ったセッションが終わっていれば、待っている側 (下流) のノードに結びつける", () => {
  const nodes = [
    pr("pr:o/r#1"),
    { key: "mk", kind: "task", state: "exited", live: false, rex: rex("S1", "w1") },
    { key: "wait", kind: "task", state: "pending", live: true, rex: rex("S1", "w2") },
  ];
  const links = [
    { before: "mk", after: "pr:o/r#1", kind: "edge" },
    { before: "pr:o/r#1", after: "wait", kind: "edge" },
  ];
  assert.deepEqual(anchorKeys(placeRefs(nodes, links)), { "pr:o/r#1": "wait" });
});

test("placeRefs は下流が無ければ終わったセッションの上流に、rex の置き場の無いノードしか無ければ結びつけない", () => {
  const nodes = [
    pr("pr:o/r#1"),
    pr("pr:o/r#2"),
    { key: "mk", kind: "task", state: "exited", live: false, rex: rex("S1", "w1") },
    { key: "sid:gone", kind: "ref", state: "exited", live: false },
  ];
  const links = [
    { before: "mk", after: "pr:o/r#1", kind: "edge" },
    { before: "sid:gone", after: "pr:o/r#2", kind: "edge" },
  ];
  assert.deepEqual(anchorKeys(placeRefs(nodes, links)), { "pr:o/r#1": "mk" });
});

test("placeRefs は同じ順位の候補が複数あれば辺の順で最初のものに結びつける", () => {
  const nodes = [
    pr("issue:o/r#3"),
    { key: "w2", kind: "task", state: "pending", live: true, rex: rex("S1", "w2") },
    { key: "w1", kind: "task", state: "pending", live: true, rex: rex("S1", "w1") },
  ];
  const links = [
    { before: "issue:o/r#3", after: "w2", kind: "edge" },
    { before: "issue:o/r#3", after: "w1", kind: "edge" },
  ];
  assert.deepEqual(anchorKeys(placeRefs(nodes, links)), { "issue:o/r#3": "w2" });
});

// 作ったセッションの末端が複数あると、deps は末端を sid: のノード (kind ref) に集めて辺をそこから出す。生きていれば rex を持つ。
test("frameTree は作ったセッションの末端を集めた sid: のノードと、そこから出た参照を、セッションの window の枠に入れる", () => {
  const t1 = { key: "task:s/1", kind: "task", state: "pending", live: true, session_id: "s", rex: rex("S1", "w1", "alpha-tab") };
  const t2 = { key: "task:s/2", kind: "task", state: "pending", live: true, session_id: "s", rex: rex("S1", "w1", "alpha-tab") };
  const hub = { key: "sid:s", kind: "ref", state: "pending", live: true, session_id: "s", rex: rex("S1", "w1", "alpha-tab") };
  const ref = pr("pr:o/r#1");
  const links = [
    { before: t1.key, after: hub.key, kind: "task" },
    { before: t2.key, after: hub.key, kind: "task" },
    { before: hub.key, after: ref.key, kind: "edge" },
  ];
  const nodes = [t1, t2, hub, ref];
  const t = frameTree(nodes, [], true, placeRefs(nodes, links));
  assert.equal(t.parentOf.get(hub.key), t.parentOf.get(t1.key));
  assert.equal(t.parentOf.get(ref.key), t.parentOf.get(t1.key));
});

// 人が足した参照どうしの辺 (#725 → #724) だけでつながる参照は、相手の参照が結びついた枠を借りる。
test("placeRefs は参照どうしの辺だけでつながる参照を、相手の参照と同じノードに結びつける", () => {
  const nodes = [
    pr("pr:o/r#724"),
    pr("pr:o/r#725"),
    { key: "mk", kind: "task", state: "working", live: true, rex: rex("S1", "w1") },
  ];
  const links = [
    { before: "mk", after: "pr:o/r#724", kind: "edge" },
    { before: "pr:o/r#725", after: "pr:o/r#724", kind: "edge" },
  ];
  assert.deepEqual(anchorKeys(placeRefs(nodes, links)), { "pr:o/r#724": "mk", "pr:o/r#725": "mk" });
});

test("placeRefs はどの辺にもつながらない参照を unlinked に入れ、辺のある参照と参照でないノードは入れない", () => {
  const nodes = [pr("pr:o/r#1"), pr("pr:o/r#2"), { key: "t", kind: "task", state: "pending", live: true }];
  const refs = placeRefs(nodes, [{ before: "t", after: "pr:o/r#2", kind: "edge" }]);
  assert.deepEqual([...refs.unlinked], ["pr:o/r#1"]);
});

test("frameTree は結びつけた参照を、相手のノードと同じ rex の window の枠に入れる", () => {
  const mk = { key: "mk", kind: "task", state: "working", live: true, rex: rex("S1", "w1", "alpha-tab") };
  const ref = pr("pr:o/r#1");
  const refs = placeRefs([mk, ref], [{ before: "mk", after: ref.key, kind: "edge" }]);
  const t = frameTree([mk, ref], [], true, refs);
  assert.equal(t.parentOf.get(ref.key), t.parentOf.get("mk"));
  assert.equal(t.frames.find((f) => f.key === t.parentOf.get(ref.key)).label, "alpha-tab");
});

test("frameTree は結びつけた先の枠が線のある図に無くても、参照のために枠を作る (相手が完了で隠れているとき)", () => {
  const ref = pr("pr:o/r#1");
  const done = { key: "done", kind: "task", state: "completed", live: true, rex: rex("S1", "w1", "alpha-tab") };
  const wait = { key: "wait", kind: "task", state: "pending", live: true };
  const refs = placeRefs([ref, done, wait], [{ before: "done", after: ref.key, kind: "edge" }, { before: ref.key, after: "wait", kind: "edge" }]);
  const t = frameTree([ref, wait], [], true, refs);
  const { frames, parents } = tree(t);
  assert.deepEqual(frames[parents[ref.key]], ["alpha-tab", frames[parents[ref.key]][1]]);
});

test("groupByRex は辺の無い区画に出た参照も、結びつけた先の rex の枠に入れ、どの辺にもつながらない参照は Unlinked refs の枠に分ける", () => {
  const mk = { key: "mk", kind: "task", state: "completed", live: true, rex: rex("S1", "w1", "alpha-tab") };
  const linked = pr("pr:o/r#1");
  const alone = pr("pr:o/r#2");
  const refs = placeRefs([mk, linked, alone], [{ before: "mk", after: linked.key, kind: "edge" }]);
  assert.deepEqual(shape(groupByRex([linked, alone], true, refs)), [
    { label: "S1-label", parts: [["alpha-tab", ["pr:o/r#1"]]] },
    { label: "Unlinked refs", parts: [["", ["pr:o/r#2"]]] },
  ]);
});

// tree は frameTree の枠を key → [見出し, 親の key] で、ノードを key → 親の枠の key で返す。
const tree = ({ frames, parentOf }) => ({
  frames: Object.fromEntries(frames.map((f) => [f.key, [f.label, f.parent ?? null]])),
  parents: Object.fromEntries(parentOf),
});

test("frameTree は辺のある生きているノードを rex の window の枠に、window の枠を session の枠に入れる", () => {
  const linked = [
    { key: "a", kind: "task", state: "working", session_id: "sa", session: "alpha", rex: rex("S1", "w1", "alpha-tab") },
    { key: "b", kind: "task", state: "pending", session_id: "sb", session: "beta", rex: rex("S1", "w2", "beta-tab") },
  ];
  const t = frameTree(linked, []);
  const w1 = t.parentOf.get("a");
  const w2 = t.parentOf.get("b");
  assert.notEqual(w1, w2);
  const { frames } = tree(t);
  assert.deepEqual(frames[w1], ["alpha-tab", t.frames.find((f) => f.label === "S1-label").key]);
  assert.deepEqual(frames[w2], ["beta-tab", frames[w1][1]]);
  assert.deepEqual(frames[frames[w1][1]], ["S1-label", null]);
  // 枠の鍵はノードの key と重ならない。
  for (const f of t.frames) assert.ok(!linked.some((n) => n.key === f.key), f.key);
  assert.deepEqual(keys(t.nodes), ["a", "b"]);
});

test("frameTree は参照と、rex の置き場の無い終わったノードを枠に入れない", () => {
  const linked = [
    { key: "pr:o/r#1", kind: "ref", state: "waiting" },
    { key: "x", kind: "session", state: "exited", session_id: "sx", session: "x" },
    { key: "y", kind: "task", state: "completed", session_id: "sy", session: "y" },
  ];
  const t = frameTree(linked, []);
  assert.deepEqual(t.frames, []);
  assert.equal(t.parentOf.size, 0);
  assert.deepEqual(keys(t.nodes), ["pr:o/r#1", "x", "y"]);
});

test("frameTree は rex の置き場のある終わったノードを、生きているノードと同じ window の枠に入れる", () => {
  const linked = [
    { key: "done", kind: "task", state: "completed", session_id: "sa", session: "alpha", rex: rex("S1", "w1") },
    { key: "live", kind: "task", state: "pending", session_id: "sa", session: "alpha", rex: rex("S1", "w1") },
    { key: "gone", kind: "task", state: "exited", session_id: "sb", session: "beta", rex: rex("S1", "w2") },
  ];
  const t = frameTree(linked, []);
  assert.equal(t.parentOf.get("done"), t.parentOf.get("live"));
  const { frames, parents } = tree(t);
  assert.deepEqual(frames[parents.gone], ["w2", frames[parents.live][1]]);
});

test("frameTree は辺のあるノードを持つ枠へ、同じ枠の辺の無いノードも入れ、ほかの枠の辺の無いノードは free に残す", () => {
  const linked = [{ key: "a", kind: "task", state: "working", session_id: "sa", session: "alpha", rex: rex("S1", "w1") }];
  const free = [
    { key: "f1", kind: "task", state: "pending", session_id: "sz", session: "zeta", rex: rex("S2", "w9") },
    { key: "f2", kind: "session", state: "working", session_id: "sc", session: "gamma", rex: rex("S1", "w2") },
    { key: "f3", kind: "task", state: "pending", session_id: "so", session: "out" },
  ];
  const t = frameTree(linked, free);
  assert.deepEqual(keys(t.nodes), ["a", "f2"]);
  assert.deepEqual(keys(t.free), ["f1", "f3"]);
  const { frames, parents } = tree(t);
  assert.deepEqual(frames[parents.f2], ["w2", frames[parents.a][1]]);
});

// バイナリの column_order (deps の groupByRex) は枠の位置に辺のあるノードも数える。辺のあるノードを持つ枠は線のある
// 図へ引き入れられるので、上の段の辺のあるノードが同じ session の下の段のカードの枠を先へ出すことはない (#663)。
test("辺のあるノードを持つ枠は下の枠に残らず、下の枠の並びは枠に出るカードだけで決まる", () => {
  const nodes = [
    { key: "up", kind: "task", state: "permission", session_id: "su", session: "upstream", rex: rex("S9", "w9") },
    { key: "top", kind: "task", state: "permission", session_id: "sa", session: "alpha", rex: rex("S1", "w1") },
    { key: "low", kind: "task", state: "pending", session_id: "sb", session: "beta", rex: rex("S1", "w1") },
    { key: "mid", kind: "task", state: "working", session_id: "sc", session: "gamma", rex: rex("S2", "w2") },
  ];
  const links = [{ before: "up", after: "top" }];
  // S1 は上の段の top の位置にまとまり、S2 の mid より先に来る。
  const { connected, free } = partition(nodes, links, ["up", "top", "low", "mid"]);
  const t = frameTree(connected, free);
  assert.deepEqual(keys(t.nodes), ["up", "top", "low"]);
  assert.deepEqual(groupByRex(t.free).map((g) => g.key), ["rex:S2"]);
});

test("frameTree は小見出しの無い区切り (window に置かれていない block) のノードを session の枠へ直に入れる", () => {
  const t = frameTree([{ key: "d", kind: "task", state: "working", session_id: "s1", session: "x", rex: { session_id: "S1", session_label: "work" } }], []);
  assert.deepEqual(tree(t), { frames: { [t.parentOf.get("d")]: ["work", null] }, parents: { d: t.parentOf.get("d") } });
});

test("frameTree は置き場の分からない辺のある生きているノードを「置き場が分からない」枠に、Claude のセッションの区切りで入れる", () => {
  const o = { key: "o", kind: "session", state: "working", session_id: "so", session: "outside" };
  const t = frameTree([o], [], true);
  const { frames, parents } = tree(t);
  assert.deepEqual(frames[parents.o], ["outside", frames[parents.o][1]]);
  assert.deepEqual(frames[frames[parents.o][1]], ["Rex placement unknown", null]);
  const stale = tree(frameTree([o], [], false));
  assert.deepEqual(stale.frames[stale.frames[stale.parents.o][1]], ["Rex placement unknown: update the daemon", null]);
});

test("rexTones は rex の session の色をその id だけで決め、図に出るほかの session の有無で変えない", () => {
  const n = (session) => ({ key: session, kind: "task", rex: rex(session, "w") });
  const ids = Array.from({ length: 12 }, (_, i) => `session:01a1f9${i.toString(16).padStart(2, "0")}-80db-702a-adb9-e82c81bcf47d`);
  const all = rexTones([...ids.map(n), { key: "o", kind: "task" }]);
  assert.deepEqual([...all.keys()].sort(), [...ids].sort());
  for (const id of ids) {
    // 1 つだけのときも、ほかと並んだときも、並びを逆にしても同じ色。
    assert.equal(rexTones([n(id)]).get(id), all.get(id), id);
    assert.equal(rexTones([...ids].reverse().map(n)).get(id), all.get(id), id);
    assert.ok(Number.isInteger(all.get(id)) && all.get(id) >= 0 && all.get(id) < TONES, id);
  }
  // id が違えば色は散らばる (全部が同じ色にならない)。
  assert.ok(new Set(all.values()).size > 1);
});

test("groupHeight は枠の中のカードと小見出しの数で決まる", () => {
  assert.equal(groupHeight(1), 124);
  assert.equal(groupHeight(3), 288);
  assert.equal(groupHeight(3, 2), 288 + 2 * 20);
});

test("placeGroups は小見出しの分だけ枠を高くして次の行を下げる", () => {
  const withHeads = { nodes: [{ key: "a" }, { key: "b" }], parts: [{ label: "w1", nodes: [{ key: "a" }] }, { label: "w2", nodes: [{ key: "b" }] }] };
  const { places } = placeGroups([withHeads, { nodes: [{ key: "c" }] }], 64, 24, 100);
  assert.equal(places[1].y, 24 + groupHeight(2, 2) + 16);
});

test("placeGroups は枠を左から並べ、limit を超える枠を次の行へ送り、行の高さは一番高い枠に合わせる", () => {
  const group = (n) => ({ nodes: Array.from({ length: n }, (_, i) => ({ key: String(i) })) });
  const { places, right, bottom } = placeGroups([group(1), group(3), group(1)], 64, 24, 780);
  assert.deepEqual(places.map((p) => p.x), [64, 64 + GROUP_W + 16, 64]);
  assert.deepEqual(places.map((p) => p.y), [24, 24, 24 + groupHeight(3) + 16]);
  assert.equal(right, 64 + GROUP_W + 16 + GROUP_W);
  assert.equal(bottom, 24 + groupHeight(3) + 16 + groupHeight(1));
});

// columns は limit で並べたときの 1 行目の枠の数。
const single = (n) => Array.from({ length: n }, (_, i) => ({ nodes: [{ key: String(i) }] }));
function columns(groups, limit) {
  return placeGroups(groups, 64, 24, limit).places.filter((p) => p.y === 24).length;
}

test("fitLimit は縦に長い見える領域で、全体表示の拡大率がいちばん大きくなる列の数で折り返す", () => {
  const groups = single(4);
  const limit = fitLimit(groups, { left: 64, top: 24, bottom: 24, graph: { width: 0, height: 0 }, view: { width: 600, height: 432 } });
  // 1 列は縦に、3 列以上は横にはみ出して小さくなる。2 列 (676 × 312) が 600 / 676 でいちばん大きい。
  assert.equal(columns(groups, limit), 2);
});

test("fitLimit は 100% のまま収まるなら、横に並べられるだけ並べて行を減らす", () => {
  const groups = single(4);
  const limit = fitLimit(groups, { left: 64, top: 24, bottom: 24, graph: { width: 0, height: 0 }, view: { width: 2000, height: 800 } });
  assert.equal(columns(groups, limit), 4);
});

test("fitLimit は線のある図の方が広ければ、その幅に収まるだけ横に並べる", () => {
  const groups = single(4);
  const limit = fitLimit(groups, { left: 64, top: 300, bottom: 24, graph: { width: 1500, height: 300 }, view: { width: 600, height: 432 } });
  assert.equal(placeGroups(groups, 64, 300, limit).places.filter((p) => p.y === 300).length, 4);
});

test("fitLimit は下限の拡大率でも収まらない図でも、縦横の釣り合う列の数を選び、横 1 行に並べない", () => {
  const groups = single(6);
  const limit = fitLimit(groups, { left: 64, top: 24, bottom: 24, graph: { width: 0, height: 0 }, view: { width: 150, height: 100 } });
  // どの列の数も下限の 30% で止まる。下限で切った値を比べると全部が並び、横 1 行 (6 列) を選んでしまう。
  assert.ok(columns(groups, limit) < 6, `列の数 ${columns(groups, limit)}`);
});

// tall は小見出しごとのカードの数から作る枠。
const tall = (...sizes) => {
  const parts = sizes.map((n, p) => ({ label: `w${p}`, nodes: Array.from({ length: n }, (_, i) => ({ key: `${p}-${i}` })) }));
  return { parts, nodes: parts.flatMap((p) => p.nodes) };
};

test("spread は区切りごとのカードを rows 段までに収める列の数を付け、枠の幅と高さを列の数で決める", () => {
  assert.deepEqual([7, 4, 3, 1].map((rows) => spread(tall(7), rows).cols), [1, 2, 3, 7]);
  assert.deepEqual(groupSize(tall(7)), { width: GROUP_W, height: groupHeight(7, 1) });
  assert.deepEqual(groupSize(spread(tall(7), 3)), { width: 3 * 240 + 2 * 10 + 26, height: groupHeight(3, 1) });
  // 区切りは列を共有せず、次の行から始まる。
  assert.deepEqual(groupSize(spread(tall(5, 1), 3)), { width: 2 * 240 + 10 + 26, height: groupHeight(3 + 1, 2) });
});

test("fitGroups は広い図の下の縦に長い枠を、複数の列にして全体表示の拡大率を上げる", () => {
  const opts = { left: 64, top: 820, bottom: 24, graph: { width: 3580, height: 820 }, view: { width: 1193, height: 440 } };
  const { groups, limit } = fitGroups([tall(7)], opts);
  const { right, bottom } = placeGroups(groups, 64, 820, limit);
  const zoom = Math.min(1193 / Math.max(3580, right + 64), 440 / (bottom + 24));
  assert.ok(groups[0].cols > 1);
  // 枠の高さで決まらず、線のある図の幅で決まるところまで上がる。
  assert.ok(Math.abs(zoom - 1193 / 3580) < 1e-12, `拡大率 ${zoom}`);
});

test("fitGroups は 1 列のままで拡大率が変わらない枠を、複数の列にしない", () => {
  const opts = { left: 64, top: 24, bottom: 24, graph: { width: 0, height: 0 }, view: { width: 2000, height: 900 } };
  assert.deepEqual(fitGroups([tall(3), tall(1)], opts).groups.map((g) => g.cols), [1, 1]);
});

test("placeGroups は limit より広い枠でも 1 つは行に置く", () => {
  const { places } = placeGroups([{ nodes: [{ key: "a" }] }, { nodes: [{ key: "b" }] }], 64, 24, 100);
  assert.deepEqual(places.map((p) => p.x), [64, 64]);
  assert.equal(places[1].y, 24 + groupHeight(1) + 16);
});
