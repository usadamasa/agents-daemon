// app.js を happy-dom の DOM で走らせ、fixtures/deps.json の図を描いた結果を DOM で確かめる。描いた画面は
// SNAPSHOT_DIR (既定は repo の tmp/gui-snapshots) へスナップショットの HTML (DOM と style.css を 1 枚にしたもの、
// script は外す) として書き出す。画素では判定せず、見た目の差はスナップショットをブラウザで開いて見る。
//
// ブラウザを起動しないのは、Claude Code の sandbox の中では Chromium・WebKit・Firefox のどれも Mach IPC の拒否で
// 落ちるため。daemon の代わりは window.wails の差し替えで行い、Call.ByName が fixture を返す。
// 配置は dagre が JS で数えて style の left / top に書くので、レイアウトの無い DOM でも位置を確かめられる。
// レイアウトに頼る値 (#graph の clientWidth / clientHeight) だけはここで固定する。
import { after, before, mock, test } from "node:test";
import assert from "node:assert/strict";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { STATE_TONE } from "../src/card.js";
import { DEFAULT_SHARE, MIN_PANE } from "../src/split.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const SRC = path.join(here, "..", "src");
const FIXTURE = path.join(here, "fixtures", "deps.json");
const SHOTS = path.resolve(process.env.SNAPSHOT_DIR || path.join(here, "..", "..", "..", "tmp", "gui-snapshots"));
// 窓 1280 × 800 から header・右の列・凡例・メモの一覧・footer を除いた #graph の大きさ。
const HOST = { width: 1000, height: 520 };
// 図の上端に空ける拡大縮小の操作の置き場の高さ。
const CONTROLS_BAND = 48;
// メモの古さ (stale_memo_days) を数える現在時刻。
const NOW = new Date("2026-11-07T12:00:00+09:00");

let css;
// answers は window.wails の Call.ByName が返す値。fixtureDeps は fixture の deps の文字列。
const answers = {};
let fixtureDeps;
// main.Daemon.Open に渡された target。openFailure が空でなければ呼び出しをその理由で失敗させる。
const opened = [];
let openFailure = "";

// setHost は #graph の見える領域の大きさを決める。「全体を表示」の拡大率がこれで決まる。
function setHost({ width, height }) {
  const host = document.getElementById("graph");
  Object.defineProperty(host, "clientWidth", { configurable: true, value: width });
  Object.defineProperty(host, "clientHeight", { configurable: true, value: height });
}

// resize は #graph の見える領域を size にし、窓の大きさが変わったことを知らせる。
function resize(size) {
  setHost(size);
  window.dispatchEvent(new Event("resize"));
}

before(async () => {
  const [html, deps] = await Promise.all([readFile(path.join(SRC, "index.html"), "utf8"), readFile(FIXTURE, "utf8"), mkdir(SHOTS, { recursive: true })]);
  fixtureDeps = deps;
  css = await readFile(path.join(SRC, "style.css"), "utf8");
  mock.timers.enable({ apis: ["Date"], now: NOW });
  GlobalRegistrator.register({ url: "http://agent-tasks.test/", width: 1280, height: 800 });
  document.body.innerHTML = html.match(/<body>([\s\S]*)<\/body>/)[1];
  setHost(HOST);
  Object.assign(answers, { "main.Daemon.Deps": deps, "main.Daemon.Restore": "", "main.Daemon.PickFolder": "" });
  window.wails = {
    Call: {
      ByName: async (name, ...args) => {
        if (name === "main.Daemon.Open") {
          opened.push(args[0]);
          if (openFailure !== "") throw new Error(openFailure);
          return "";
        }
        if (!(name in answers)) throw new Error(`fixture に無い呼び出し: ${name}`);
        return answers[name];
      },
    },
    Events: { On: () => {} },
  };
  // app.js は import の中で最初の描画まで済ませる (top-level await)。
  await import("../src/app.js");
});

after(async () => {
  // app.js の読み直しの timer は window ごと止める。
  await GlobalRegistrator.unregister();
  mock.timers.reset();
});

// snapshot は今の DOM を、script を外して style.css を埋め込んだ 1 枚の HTML として name.html に書く。
async function snapshot(name) {
  const doc = document.documentElement.cloneNode(true);
  doc.setAttribute("lang", "ja");
  for (const s of doc.querySelectorAll("script")) s.remove();
  const head = doc.querySelector("head") ?? doc.insertBefore(document.createElement("head"), doc.firstChild);
  for (const l of head.querySelectorAll('link[rel="stylesheet"]')) l.remove();
  head.insertAdjacentHTML("afterbegin", '<meta charset="utf-8"><title>agent-tasks</title>');
  const style = document.createElement("style");
  style.textContent = css;
  head.append(style);
  await writeFile(path.join(SHOTS, `${name}.html`), `<!doctype html>\n${doc.outerHTML}\n`);
}

// cards は host (依存図の #graph か右の列の #column、既定は両方) に描いた箱を key → { classes, left, top } で返す。
// 右の列の箱は CSS の flex で並ぶので left / top を持たない (NaN)。
function cards(host = "#graph, #column") {
  const list = [...document.querySelectorAll(`:is(${host}) .node`)].map((e) => ({
    key: e.dataset.key,
    classes: [...e.classList],
    left: parseFloat(e.style.left),
    top: parseFloat(e.style.top),
  }));
  return new Map(list.map((c) => [c.key, c]));
}

const keysWith = (byKey, cls) => [...byKey.values()].filter((c) => c.classes.includes(cls)).map((c) => c.key).sort();
const q = (selector) => document.querySelector(selector);
const count = (selector) => document.querySelectorAll(selector).length;
// 矢印の付いた辺の path。ホバーの当たり (path.hit) は矢印を持たないので数えない。
const EDGE = "svg.edges path[marker-end]";

test("完了を隠した既定の図: 完了していないノードと、完了していないノードへ続く完了を除いた箱を描く", () => {
  const byKey = cards();
  assert.deepEqual([...byKey.keys()].sort(), [
    "pr:usadamasa/agents-daemon#254",
    "sid:gamma",
    "sid:zeta",
    "task:alpha/2",
    "task:alpha/4",
    "task:alpha/5",
    "task:beta/1",
    "task:beta/2",
    "task:beta/3",
  ]);
  assert.deepEqual(keysWith(byKey, "halt"), ["pr:usadamasa/agents-daemon#254", "task:beta/1"]);
  assert.deepEqual(keysWith(byKey, "gone"), ["sid:gamma"]);
});

test("完了を隠した既定の図: 状態の丸に状態ごとの色の class を付ける", () => {
  const dot = (key) => q(`.node[data-key="${key}"] .st`).getAttribute("class");
  assert.equal(dot("task:alpha/2"), "st working");
  assert.equal(dot("task:beta/1"), "st warn");
  assert.equal(dot("sid:gamma"), "st exited");
  assert.equal(dot("task:beta/2"), "st");
});

test("完了を隠した既定の図: マージせずに閉じた PR は完了で畳まず、「取りやめ」と手当ての要る強調で描く", () => {
  const card = q('.node[data-key="pr:usadamasa/agents-daemon#254"]');
  assert.ok(["attn", "drop", "halt"].every((c) => card.classList.contains(c)), card.className);
  // 題は daemon が引いた PR の題で、番号と repo は副題に残す (#472)。
  assert.equal(card.querySelector("b").textContent, "依存図の色を状態ごとに分ける");
  assert.equal(card.querySelector("small").textContent, "Dropped · PR #254 · usadamasa/agents-daemon");
  // PR は丸の代わりに Octicons の形で描き、閉じた PR は closed の形にする。
  assert.equal(card.querySelector(".st").getAttribute("class"), "st drop icon pr-closed");
});

test("完了を隠した既定の図: 見える辺と隠した完了を通り抜けた辺を描く", () => {
  assert.equal(count(EDGE), 5);
  assert.equal(count(`${EDGE}.folded`), 1);
  assert.equal(count(`${EDGE}.edge`), 2);
  const hints = [...document.querySelectorAll("svg.edges g.hint title")].map((t) => t.textContent);
  assert.deepEqual(hints.sort(), ["API の形が決まるのを待つ", "PR #254 のマージを待つ", "via テストを直す"]);
});

// groups は図の領域のセッションの枠を、見出しとカードの key で返す。
function groups() {
  return [...document.querySelectorAll("#graph .group")].map((g) => ({
    label: g.querySelector("h2").textContent,
    keys: [...g.querySelectorAll(".node")].map((e) => e.dataset.key),
  }));
}

// subheads は見出しが label の枠の小見出し (rex の window、rex の外は Claude のセッション) を描いた順に返す。
function subheads(label) {
  const g = [...document.querySelectorAll("#graph .group")].find((e) => e.querySelector("h2").textContent === label);
  return [...g.querySelectorAll("h3")].map((h) => h.textContent);
}

test("完了を隠した既定の図: 辺でつながるノードを段の浅い順に上から描き、辺の無い動いているノードをセッションの枠に、終わったノードを右の列に並べる", () => {
  const graph = cards("#graph");
  assert.deepEqual([...graph.keys()].sort(), [
    "pr:usadamasa/agents-daemon#254",
    "sid:zeta",
    "task:alpha/2",
    "task:alpha/4",
    "task:alpha/5",
    "task:beta/1",
    "task:beta/2",
    "task:beta/3",
  ]);
  const top = (key) => graph.get(key).top;
  assert.ok(top("task:alpha/2") < top("task:beta/1"));
  assert.equal(top("task:beta/1"), top("task:alpha/4"));
  assert.ok(top("task:beta/1") < top("task:beta/2"));
  assert.ok(top("task:beta/2") < top("task:beta/3"));
  assert.equal(q("#column").hidden, false);
  assert.deepEqual([...cards("#column").keys()], ["sid:gamma"]);
  assert.equal(q("#column h2 .ph").textContent, "Ended");
  assert.equal(q("#column h2 .counter").textContent, "1");
  // rex の置き場の無い生きているノードは「置き場が分からない」枠に入り、Claude のセッションの小見出しで区切る (#633、#662)。
  assert.deepEqual(groups(), [{ label: "Rex placement unknown", keys: ["sid:zeta"] }]);
  assert.deepEqual(subheads("Rex placement unknown"), ["zeta"]);
  // 枠は線のあるかたまりの下に置く。
  const lowest = Math.max(...[...graph.values()].filter((c) => !Number.isNaN(c.top)).map((c) => c.top));
  assert.ok(parseFloat(q("#graph .group").style.top) >= lowest + 72);
});

// 見た目は happy-dom では測れないので規則で確かめる。
test("枠は縮小しても 1px より細くならない線で描き、session の枠と window の小枠を塗りで分ける", () => {
  const rule = (selector) => css.match(new RegExp(`^${selector.replace(/[.()]/g, "\\$&")} \\{([^}]*)\\}`, "m"))?.[1] ?? "";
  for (const selector of [".frame", ".group"]) {
    assert.match(rule(selector), /border: max\(1px, calc\(1px \/ var\(--zoom, 1\)\)\) solid var\(--frame\)/, selector);
  }
  const outer = rule(".frame.h2").match(/background: (var\(--[a-z-]+\))/)?.[1];
  const inner = rule(".frame.h3").match(/background: (var\(--[a-z-]+\))/)?.[1];
  assert.ok(outer && inner && outer !== inner, `${outer} / ${inner}`);
  assert.match(rule(".frame.h3"), /border-style: dashed/);
});

test("rex の session の枠は session ごとの色で描き、中の window の小枠と下の枠も同じ色にする", async () => {
  const toneOf = (e) => [...e.classList].find((c) => c.startsWith("tone-"));
  const work = toneOf(q('#graph .frame.h2[aria-label="work"]'));
  assert.match(work ?? "", /^tone-\d$/);
  for (const f of document.querySelectorAll("#graph .frame.h3")) assert.equal(toneOf(f), work, f.getAttribute("aria-label"));
  // 置き場の分からない枠は色を持たない。
  assert.equal(toneOf(q('#graph .group[aria-label="Rex placement unknown"]')), undefined);
  // 色ごとに線と塗りと見出しの色を決める。状態の色 (緑、橙、赤、青) は使わない。
  for (let i = 0; i < 4; i++) {
    const rule = css.match(new RegExp(`^:is\\(\\.frame, \\.group\\)\\.tone-${i} \\{([^}]*)\\}`, "m"))?.[1] ?? "";
    assert.match(rule, /--frame: var\(--[a-z]+\)/, `tone-${i}`);
    assert.doesNotMatch(rule, /--(green|orange|red|blue)\b/, `tone-${i}`);
  }
  await loadDeps(JSON.stringify(withoutLinks()));
  try {
    assert.equal(toneOf(q('#graph .group[aria-label="work"]')), work);
  } finally {
    await loadDeps(fixtureDeps);
  }
});

// 枠の高さは見出しを 1 行として数える (column.js の groupHeight)。折り返すと枠からカードがはみ出す。
test("セッションの枠の見出しは 1 行に収め、切れた分は tooltip で読める", () => {
  const head = q("#graph .group h2");
  assert.equal(head.title, head.textContent);
  for (const selector of ["h2", "h3"]) {
    const rule = css.match(new RegExp(`^\\.group ${selector} \\{([^}]*)\\}`, "m"))[1];
    assert.match(rule, /white-space: nowrap/);
    assert.match(rule, /text-overflow: ellipsis/);
    assert.match(rule, /overflow: hidden/);
  }
  const sub = q("#graph .group h3");
  assert.equal(sub.title, sub.textContent);
});

// frames は線のある図の枠を、見出し (session は h2、window は h3) と矩形で返す。
function frames() {
  return [...document.querySelectorAll("#graph .frame")].map((f) => ({
    label: f.querySelector(":scope > :is(h2, h3)").textContent,
    level: f.querySelector(":scope > :is(h2, h3)").tagName.toLowerCase(),
    left: parseFloat(f.style.left),
    top: parseFloat(f.style.top),
    width: parseFloat(f.style.width),
    height: parseFloat(f.style.height),
  }));
}

// inside はカードの箱 (幅 240、高さ 72) が枠の矩形に収まるか。
function inside(card, frame) {
  return card.left >= frame.left && card.top >= frame.top && card.left + 240 <= frame.left + frame.width && card.top + 72 <= frame.top + frame.height;
}

test("完了を隠した既定の図: 線のあるカードも rex の session の枠と window の小枠の中に描く", () => {
  const graph = cards("#graph");
  const f = frames();
  assert.deepEqual(f.map((x) => `${x.level}:${x.label}`).sort(), ["h2:work", "h3:alpha-tab", "h3:beta-tab"]);
  const byLabel = (label) => f.find((x) => x.label === label);
  for (const key of ["task:alpha/2", "task:alpha/4", "task:alpha/5"]) {
    assert.ok(inside(graph.get(key), byLabel("alpha-tab")), key);
    assert.ok(!inside(graph.get(key), byLabel("beta-tab")), key);
  }
  for (const key of ["task:beta/1", "task:beta/2", "task:beta/3"]) assert.ok(inside(graph.get(key), byLabel("beta-tab")), key);
  for (const key of ["task:alpha/2", "task:beta/3"]) assert.ok(inside(graph.get(key), byLabel("work")), key);
  // 参照は、待っている側 (作ったセッションの辺が無いので after) の window の小枠に入れる (#727)。
  assert.ok(inside(graph.get("pr:usadamasa/agents-daemon#254"), byLabel("alpha-tab")));
  assert.ok(!inside(graph.get("pr:usadamasa/agents-daemon#254"), byLabel("beta-tab")));
  // 辺のある参照には孤立の印を付けない。
  assert.equal(count("#graph .node.isolated"), 0);
  // 線のある図の枠に入ったカードは、下のセッションの枠には重ねて出さない。
  assert.deepEqual(groups().flatMap((g) => g.keys).filter((k) => k.startsWith("task:")), []);
});

test("完了を隠した既定の図: 枠の中の線のあるカードは rex の置き場を副題で繰り返さず、枠に入れた参照も番号と repo の副題を残す", () => {
  const sub = q('.node[data-key="task:alpha/2"] small').textContent;
  assert.ok(sub.startsWith("Working"), sub);
  assert.equal(sub.includes("›"), false, sub);
  assert.equal(q('.node[data-key="pr:usadamasa/agents-daemon#254"] small').textContent, "Dropped · PR #254 · usadamasa/agents-daemon");
});

test("辺のあるノードを持つ rex の枠は、同じ枠の辺の無いノードも線のある図の枠に入れ、下の枠に分けて出さない", async () => {
  const data = JSON.parse(fixtureDeps);
  const beta = (key) => key.startsWith("task:beta/");
  data.graph.links = data.graph.links.filter((l) => !beta(l.before) && !beta(l.after));
  data.graph.folded.links = data.graph.folded.links.filter((l) => !beta(l.before) && !beta(l.after));
  await loadDeps(JSON.stringify(data));
  try {
    const graph = cards("#graph");
    const tab = frames().find((x) => x.label === "beta-tab");
    for (const key of ["task:beta/1", "task:beta/2", "task:beta/3"]) assert.ok(inside(graph.get(key), tab), key);
    assert.deepEqual(groups().map((g) => g.label), ["Rex placement unknown"]);
    await snapshot("graph-frames-pulled");
  } finally {
    await loadDeps(fixtureDeps);
  }
});

test("置き場を書かない daemon (rex_placement が無い) の図: 置き場の無いノードの枠は daemon の更新を促す見出しにする", async () => {
  const data = JSON.parse(fixtureDeps);
  delete data.rex_placement;
  await loadDeps(JSON.stringify(data));
  try {
    assert.deepEqual(groups().map((g) => g.label), ["Rex placement unknown: update the daemon"]);
  } finally {
    await loadDeps(fixtureDeps);
  }
});

test("完了も表示した図: 線の端に残る完了のノードも、rex の置き場があれば同じ window の小枠に描く", async () => {
  q("#completed-check").click();
  try {
    const graph = cards("#graph");
    const tab = frames().find((x) => x.label === "alpha-tab");
    for (const key of ["task:alpha/1", "task:alpha/2", "task:alpha/3"]) assert.ok(inside(graph.get(key), tab), key);
    // rex の置き場の無い終わったセッションは枠の外のまま。
    for (const f of frames()) if (graph.has("sid:gamma")) assert.ok(!inside(graph.get("sid:gamma"), f), f.label);
    await snapshot("graph-frames-completed");
  } finally {
    q("#completed-check").click();
  }
});

// withRefs は fixture に PR を作ったセッションからの辺 (daemon が導く sid → pr の形) を持つ参照を 3 つ足す。
// #300 は生きているセッション (beta) が作った PR。#301 は生きているセッション (alpha) の完了したタスクが作った PR で、
// 完了を隠した図では作ったノードが見えない。#302 は終わったセッション (gamma) が作り、beta が待っている PR。
function withRefs() {
  const data = JSON.parse(fixtureDeps);
  const ref = (n, depth) => ({
    key: `pr:usadamasa/agents-daemon#${n}`, kind: "ref", state: "waiting", title: `PR ${n}`,
    ref_kind: "pr", ref_label: `PR #${n} · usadamasa/agents-daemon`, endpoint: true, cwd: "/repo/agents-daemon", live: false,
    depth, downstream: 0, parked: 0, memos: [], blocked_by: [], deadlock: false, halted: false, stuck: false,
  });
  const link = (before, after) => ({ before, after, kind: "edge", edge: { id: `${before}>${after}`, before: { ref: before }, after: { ref: after } } });
  data.graph.nodes.push(ref(300, 4), ref(301, 1), ref(302, 1));
  data.graph.links.push(
    link("task:beta/2", "pr:usadamasa/agents-daemon#300"),
    link("task:alpha/1", "pr:usadamasa/agents-daemon#301"),
    link("pr:usadamasa/agents-daemon#301", "task:beta/3"),
    link("sid:gamma", "pr:usadamasa/agents-daemon#302"),
    link("pr:usadamasa/agents-daemon#302", "task:beta/3"),
  );
  data.graph.folded.nodes.push(
    { key: "pr:usadamasa/agents-daemon#300", depth: 3 },
    { key: "pr:usadamasa/agents-daemon#301", depth: 0 },
    { key: "pr:usadamasa/agents-daemon#302", depth: 1 },
  );
  return data;
}

test("PR の参照は作ったセッションの window の小枠に描き、作ったセッションが終わっていれば待っている側の小枠に描く", async () => {
  await loadDeps(JSON.stringify(withRefs()));
  let toggled = false;
  try {
    for (const showCompleted of [false, true]) {
      if (showCompleted) {
        q("#completed-check").click();
        toggled = true;
      }
      const graph = cards("#graph");
      const tab = (label) => frames().find((x) => x.label === label);
      const at = (n) => graph.get(`pr:usadamasa/agents-daemon#${n}`);
      assert.ok(inside(at(300), tab("beta-tab")), `#300 showCompleted=${showCompleted}`);
      // 作ったタスクが完了で隠れても、作ったセッションの window に置く。
      assert.ok(inside(at(301), tab("alpha-tab")), `#301 showCompleted=${showCompleted}`);
      assert.ok(!inside(at(301), tab("beta-tab")), `#301 showCompleted=${showCompleted}`);
      assert.ok(inside(at(302), tab("beta-tab")), `#302 showCompleted=${showCompleted}`);
      assert.equal(count("#graph .node.isolated"), 0);
    }
    await snapshot("graph-refs-placed");
  } finally {
    if (toggled) q("#completed-check").click();
    await loadDeps(fixtureDeps);
  }
});

test("完了を隠した既定の図: 枠の中のカードはセッション名を繰り返さず、題がセッション名なら今の作業を題にする", () => {
  const card = q('#graph .group .node[data-key="sid:zeta"]');
  assert.equal(card.querySelector("b").textContent, "issue を読んでいる");
  assert.equal(card.querySelector("small").textContent, "Working");
});

test("完了を隠した既定の図: タスクのカードは description の 1 行を tooltip に出し、カードの高さの要る副題には足さない", () => {
  const card = (key) => q(`.node[data-key="${key}"]`);
  assert.equal(card("task:beta/1").title, "依存図の箱と線を描く");
  assert.equal(card("task:beta/1").querySelector("small").textContent.includes("依存図の箱と線を描く"), false);
  assert.equal(card("sid:zeta").title, "issue を読んでいる");
  assert.equal(card("pr:usadamasa/agents-daemon#254").title, "");
});

// loadDeps はアプリに deps を読み直させる。窓が前に出たときの読み直し (visibilitychange) を使う。
async function loadDeps(text) {
  answers["main.Daemon.Deps"] = text;
  document.dispatchEvent(new Event("visibilitychange"));
  await new Promise((resolve) => setTimeout(resolve, 0));
}

// withoutLinks は fixture から線を全部除いた deps。
function withoutLinks() {
  const data = JSON.parse(fixtureDeps);
  data.graph.links = [];
  data.graph.folded.links = [];
  return data;
}

// withCycle は fixture へ、互いを待つ 2 つのタスク (待ちの輪) を足した deps。輪の 2 つはバイナリが同じ段に数える。
function withCycle() {
  const data = JSON.parse(fixtureDeps);
  const base = data.graph.nodes.find((n) => n.key === "task:beta/2");
  const loop = (id, other) => ({ ...base, key: `task:loop/${id}`, task_id: id, title: `輪のタスク ${id}`, session_id: "sid-loop", session: "loop", session_name: "loop", depth: 1, downstream: 1, blocked_by: [], deadlock: true, stuck: true, description: `task:loop/${other} を待つ` });
  data.graph.nodes.push(loop("1", "2"), loop("2", "1"));
  data.graph.links.push({ before: "task:loop/1", after: "task:loop/2", kind: "task" }, { before: "task:loop/2", after: "task:loop/1", kind: "task" });
  data.graph.folded.nodes.push({ key: "task:loop/1", depth: 1 }, { key: "task:loop/2", depth: 1 });
  return data;
}

// withPullRequests は fixture へ open の PR を足した deps。stages が null の PR は段の欄ができる前の写しで、
// pr_stages を持たない。
function withPullRequests() {
  const data = JSON.parse(fixtureDeps);
  const stages = {
    1: ["ci_failing", "draft", "review_required"],
    2: ["conflicting", "ci_passing"],
    3: ["draft", "ci_running"],
    4: ["ci_running"],
    5: ["mergeable", "ci_passing", "approved"],
    6: null,
    7: ["review_required", "ci_passing"],
  };
  for (const [number, s] of Object.entries(stages)) {
    const key = `pr:o/r#${number}`;
    data.graph.nodes.push({
      key, kind: "ref", state: "waiting", title: `PR の題 ${number}`, ref_kind: "pr", ref_label: `PR #${number} · o/r`,
      ...(s ? { pr_stages: s } : {}),
      endpoint: true, cwd: "/repo/agents-daemon", live: false,
      depth: 0, downstream: 1, parked: 0, memos: [], blocked_by: [], deadlock: false, halted: false, stuck: false,
    });
    const end = (ref) => ({ ref, cwd: "/repo/agents-daemon", repo: "/repo/agents-daemon" });
    data.graph.links.push({ before: key, after: "task:alpha/5", kind: "edge", edge: { id: `edge-pr-${number}`, before: end(key), after: end("task:alpha/5") } });
    data.graph.folded.nodes.push({ key, depth: 0 });
  }
  return data;
}

test("open の PR の箱: 先頭の段を副題に出し、段ごとにタスクと同じ塗りと枠で描く", async () => {
  await loadDeps(JSON.stringify(withPullRequests()));
  try {
    const card = (n) => q(`.node[data-key="pr:o/r#${n}"]`);
    const sub = (n) => card(n).querySelector("small").textContent;
    const dot = (n) => card(n).querySelector(".st").getAttribute("class");
    assert.equal(sub(1), "CI failing · PR #1 · o/r");
    assert.equal(dot(1), "st err icon pr-open");
    assert.ok(["attn", "err"].every((c) => card(1).classList.contains(c)), card(1).className);
    assert.equal(sub(2), "Conflicts · PR #2 · o/r");
    assert.equal(dot(2), "st err icon pr-open");
    assert.ok(["attn", "err"].every((c) => card(2).classList.contains(c)), card(2).className);
    assert.equal(sub(3), "Draft · PR #3 · o/r");
    assert.equal(dot(3), "st icon pr-draft");
    assert.ok(card(3).classList.contains("draft"), card(3).className);
    assert.equal(card(3).classList.contains("drop"), false);
    // Draft でも CI を待っている間は印を跳ねさせる。塗りは Draft のまま。
    assert.ok(card(3).classList.contains("bounce"), card(3).className);
    assert.equal(card(3).classList.contains("working"), false);
    // 先頭が直す段なら、CI の待ちより直すことを見せる。
    assert.equal(card(1).classList.contains("bounce"), false);
    assert.equal(sub(4), "CI running · PR #4 · o/r");
    assert.equal(dot(4), "st working icon pr-open");
    assert.ok(["working", "bounce"].every((c) => card(4).classList.contains(c)), card(4).className);
    assert.equal(card(4).classList.contains("attn"), false);
    assert.equal(sub(5), "Mergeable · PR #5 · o/r");
    assert.equal(dot(5), "st merge icon pr-open");
    assert.ok(["attn", "merge"].every((c) => card(5).classList.contains(c)), card(5).className);
    assert.equal(card(5).classList.contains("working"), false);
    assert.equal(card(5).classList.contains("bounce"), false);
    assert.equal(card(6).classList.contains("attn"), false);
    assert.equal(card(6).classList.contains("ok"), false);
    assert.equal(card(6).classList.contains("working"), false);
    // 色は見た目だけで、止まっているノードの印は付けない。
    for (const n of [1, 2, 3, 4, 5, 6]) assert.equal(card(n).classList.contains("halt"), false, n);
    await snapshot("graph-pr-stages");
  } finally {
    await loadDeps(fixtureDeps);
  }
});

// 動きは happy-dom では再現できないので規則の有無で確かめる。
test("CI 実行中の丸だけが跳ね、動きを減らす設定では止まる", () => {
  assert.match(css, /^\.node\.bounce \.st \{[^}]*animation: stage-bounce /m);
  assert.match(css, /@keyframes stage-bounce \{[^}]*translateY/);
  assert.match(css, /prefers-reduced-motion: reduce\) \{[^@]*\.node\.bounce \.st \{ animation: none; \}/);
  assert.match(css, /^\.node\.attn\.merge \{ --tone: var\(--blue\); background: var\(--blue-soft\); \}/m);
  assert.match(css, /^:is\(\.dot, \.st\)\.merge \{ background: var\(--blue\); \}/m);
  // 取りやめは灰の破線で、マージ可の青と被らない。
  assert.match(css, /^\.node\.attn\.drop \{ --tone: var\(--closed\); background: var\(--panel\); outline-style: dashed; \}/m);
  assert.doesNotMatch(css, /--slate/);
  // Draft は灰の塗りと draft の形の印で描く (斜線の塗りは使わない)。
  assert.match(css, /^\.node\.draft \{[^}]*background: var\(--gray-soft\)/m);
  assert.doesNotMatch(css, /repeating-linear-gradient/);
  // PR と issue の印は丸の色をそのまま使い、形だけを mask で抜く。
  assert.match(css, /^\.st\.icon \{[^}]*-webkit-mask/m);
  for (const icon of ["pr-open", "pr-draft", "pr-closed", "issue"]) {
    assert.match(css, new RegExp(`^\\.st\\.icon\\.${icon} \\{ -webkit-mask-image: url\\(`, "m"), icon);
  }
});

test("段の欄が無い古い写しの PR: open (待ち) のままで、マージ可のような断定を出さない", async () => {
  await loadDeps(JSON.stringify(withPullRequests()));
  try {
    const card = q('.node[data-key="pr:o/r#6"]');
    assert.equal(card.querySelector("small").textContent, "Open · PR #6 · o/r");
    card.click();
    assert.deepEqual([...q("#pop").querySelectorAll(".chips .chip")].map((c) => c.textContent), ["Open · PR #6 · o/r"]);
    escape();
  } finally {
    await loadDeps(fixtureDeps);
  }
});

test("open の PR の単体ビュー: 先頭の段の後ろに残りの段を優先の順で並べる", async () => {
  await loadDeps(JSON.stringify(withPullRequests()));
  try {
    q('.node[data-key="pr:o/r#1"]').click();
    const chips = [...q("#pop").querySelectorAll(".chips .chip")];
    assert.deepEqual(chips.map((c) => c.textContent), ["CI failing · PR #1 · o/r", "Draft", "Review required"]);
    assert.deepEqual(chips.map((c) => c.className), ["chip err", "chip", "chip warn"]);
    await snapshot("graph-popup-pr-stages");
    escape();
  } finally {
    await loadDeps(fixtureDeps);
  }
});

test("待ちの輪のある図: 輪のノードと両向きの辺を描き、次の読み直しも続ける", async () => {
  await loadDeps(JSON.stringify(withCycle()));
  try {
    const graph = cards("#graph");
    assert.ok(graph.has("task:loop/1") && graph.has("task:loop/2"), [...graph.keys()].join(","));
    assert.equal(count(EDGE), 7);
    await loadDeps(JSON.stringify(withoutLinks()));
    assert.equal(count(EDGE), 0);
  } finally {
    await loadDeps(fixtureDeps);
  }
});

test("線が 1 本も無い図: 動いているカードをセッションの枠に並べ、全体表示では図全体を見える領域に収める", async () => {
  const narrow = { width: 600, height: 480 };
  setHost(narrow);
  await loadDeps(JSON.stringify(withoutLinks()));
  try {
    assert.equal(count(EDGE), 0);
    assert.equal(count("#graph .empty"), 0);
    // 枠は rex の session ごと。中は window ごとに、column_order で最初に来るカードの順に区切る (#633)。
    // どの辺にもつながらない参照は、孤立していることが分かる枠と印で出す (#727)。
    assert.deepEqual(groups().map((g) => g.label).sort(), ["Rex placement unknown", "Unlinked refs", "work"]);
    assert.deepEqual(groups().find((g) => g.label === "Unlinked refs").keys, ["pr:usadamasa/agents-daemon#254"]);
    assert.deepEqual(subheads("work"), ["beta-tab", "alpha-tab"]);
    assert.deepEqual(groups().find((g) => g.label === "work").keys, ["task:beta/1", "task:beta/2", "task:beta/3", "task:alpha/2", "task:alpha/4", "task:alpha/5"]);
    assert.deepEqual(subheads("Unlinked refs"), []);
    const alone = q('.node[data-key="pr:usadamasa/agents-daemon#254"]');
    assert.ok(alone.classList.contains("isolated"), alone.className);
    assert.match(alone.title, /no edges/);
    // 取りやめや作業中の強調は縁と outline を使うので、孤立の印は縁に頼らず、どの状態でも見える印で出す。
    assert.match(alone.querySelector(".bd")?.textContent ?? "", /⊘/);
    assert.equal(count("#graph .node.isolated"), 1);
    assert.deepEqual([...cards("#column").keys()], ["sid:gamma"]);
    assert.equal(q("#legend").hidden, false);
    const v = view();
    assert.ok(parseInt(v.label, 10) < 100, `拡大率が ${v.label}`);
    assertFitted(v, narrow);
    assert.match(q("#graph .canvas").style.transform, /^scale\(0\.\d+\)$/);
    // 窓の幅で 1 列に折り返したまま縮めると、中央の細い列になる。縮めた分だけ横に並べ直して幅を使う。
    assert.ok(v.width > narrow.width / 2, `枠の幅 ${v.width}`);
    await snapshot("graph-no-links");
  } finally {
    setHost(HOST);
    await loadDeps(fixtureDeps);
  }
});

test("線が 1 本も無い図: 窓の大きさに合わせて枠を折り返し直す", async () => {
  await loadDeps(JSON.stringify(withoutLinks()));
  const rows = () => new Set([...document.querySelectorAll("#graph .group")].map((g) => g.style.top)).size;
  try {
    assert.ok(rows() < 3, `広い窓の行数 ${rows()}`);
    // 縦に長い細い窓では、1 列に積むのが 100% のまま収まる並べ方になる。
    resize({ width: 400, height: 1600 });
    assert.equal(rows(), 3);
  } finally {
    resize(HOST);
    await loadDeps(fixtureDeps);
  }
});

// withLoners は fixture の線のある session へ、辺の無いタスクを 1 つずつ持つ window を n 個足した deps。
function withLoners(n) {
  const data = JSON.parse(fixtureDeps);
  const base = data.graph.nodes.find((m) => m.key === "task:beta/2");
  for (let i = 1; i <= n; i++) {
    const key = `task:lone${i}/1`;
    const rex = { ...base.rex, window_id: `window:lone${i}`, window_label: `lone${i}-tab` };
    data.graph.nodes.push({ ...base, key, task_id: "1", title: `辺の無いタスク ${i}`, session_id: `sid-lone${i}`, session: `lone${i}`, session_name: `lone${i}`, rex, state: "working", depth: 0, downstream: 0, blocked_by: [], stuck: false });
    data.graph.folded.nodes.push({ key, depth: 0 });
  }
  return data;
}

test("辺の無い window の多い図: 窓に合わせて線のある箱の下へ折り返し、広い窓では横に並べる", async () => {
  await loadDeps(JSON.stringify(withLoners(6)));
  const tops = () => {
    const byKey = cards("#graph");
    const lone = [...byKey].filter(([k]) => k.startsWith("task:lone")).map(([, c]) => c.top);
    const rest = [...byKey].filter(([k]) => /^task:(alpha|beta)/.test(k)).map(([, c]) => c.top);
    return { lone, rest };
  };
  try {
    const { lone, rest } = tops();
    assert.equal(lone.length, 6);
    assert.ok(Math.min(...lone) > Math.max(...rest), JSON.stringify(tops()));
    await snapshot("graph-loners");
    resize({ width: 6000, height: 2000 });
    assert.equal(Math.max(...tops().lone), Math.min(...tops().rest));
  } finally {
    resize(HOST);
    await loadDeps(fixtureDeps);
  }
});

// withFanIn は fixture の beta-tab へ、最下流の task:beta/3 だけを待たせるタスクを n 個足した deps。2 個目と
// 3 個目の辺には補足を付ける。
function withFanIn(n) {
  const data = JSON.parse(fixtureDeps);
  const base = data.graph.nodes.find((m) => m.key === "task:beta/2");
  for (let i = 1; i <= n; i++) {
    const key = `task:beta/fan${i}`;
    data.graph.nodes.push({ ...base, key, task_id: `fan${i}`, title: `集まるタスク ${i}`, depth: 0, downstream: 1, blocked_by: [], stuck: false });
    data.graph.folded.nodes.push({ key, depth: 0 });
    data.graph.links.push({ before: key, after: "task:beta/3", kind: "task", ...(i === 2 || i === 3 ? { edge: { note: `補足 ${i}` } } : {}) });
  }
  return data;
}

test("1 つのカードへ集まるカードの多い図: 列に積んで枠で囲み、線を束ね、広い窓では積まない", async () => {
  const before = count(EDGE);
  await loadDeps(JSON.stringify(withFanIn(9)));
  try {
    const boxes = [...document.querySelectorAll("#graph .stack")];
    assert.ok(boxes.length > 0);
    assert.ok(count(EDGE) < before + 9, `線の数 ${count(EDGE)}`);
    const rect = (e) => ["left", "top", "width", "height"].map((k) => parseFloat(e.style[k]));
    const inStack = (key) => {
      const c = cards("#graph").get(key);
      return boxes.some((b) => {
        const [l, t, w, h] = rect(b);
        return c.left >= l && c.left + 240 <= l + w && c.top >= t && c.top + 72 <= t + h;
      });
    };
    for (let i = 1; i <= 9; i++) assert.equal(inStack(`task:beta/fan${i}`), true, `fan${i}`);
    const hints = [...document.querySelectorAll("svg.edges g.hint title")].map((t) => t.textContent);
    assert.ok(hints.includes("補足 2\n補足 3"), JSON.stringify(hints));
    await snapshot("graph-fan-in");
    resize({ width: 6000, height: 2000 });
    assert.equal(count("#graph .stack"), 0);
    assert.equal(count(EDGE), before + 9);
  } finally {
    resize(HOST);
    await loadDeps(fixtureDeps);
  }
});

test("線の無いカードの多い session: 枠の中を窓に合わせて複数の列にし、区切りは行の先頭から始め、縦長の窓では 1 列に戻す", async () => {
  const data = JSON.parse(fixtureDeps);
  const base = data.graph.nodes.find((m) => m.key === "task:beta/2");
  for (let i = 1; i <= 9; i++) {
    const w = i <= 7 ? "a" : "b";
    const key = `task:idle-${w}/${i}`;
    const rex = { session_id: "session:idle", session_label: "idle", window_id: `window:${w}`, window_label: `${w}-tab` };
    data.graph.nodes.push({ ...base, key, task_id: String(i), session_id: `sid-${w}`, session: w, session_name: w, rex, depth: 0, downstream: 0, blocked_by: [], stuck: false });
    data.graph.folded.nodes.push({ key, depth: 0 });
  }
  await loadDeps(JSON.stringify(data));
  const idle = () => q('#graph .group[aria-label="idle"]');
  const columns = () => Number(idle().style.gridTemplateColumns.match(/repeat\((\d+)/)[1]);
  try {
    assert.ok(columns() > 1, idle().style.cssText);
    assert.equal(parseFloat(idle().style.width), columns() * 240 + (columns() - 1) * 10 + 26);
    assert.deepEqual([...idle().querySelectorAll(".node")].filter((n) => n.style.gridColumnStart === "1").map((n) => n.dataset.key), ["task:idle-a/1", "task:idle-b/8"]);
    await snapshot("graph-group-columns");
    resize({ width: 400, height: 3000 });
    assert.equal(columns(), 1);
  } finally {
    resize(HOST);
    await loadDeps(fixtureDeps);
  }
});

test("動いているカードが無い図: 図の領域にその旨を出し、終わったカードは右の列に残す", async () => {
  const data = JSON.parse(fixtureDeps);
  const onlyEnded = (n) => n.key === "sid:gamma";
  data.graph.nodes = data.graph.nodes.filter(onlyEnded);
  data.graph.links = [];
  data.graph.folded.nodes = data.graph.folded.nodes.filter(onlyEnded);
  data.graph.folded.links = [];
  await loadDeps(JSON.stringify(data));
  try {
    assert.equal(q("#graph .empty").textContent, "No active work");
    assert.deepEqual([...cards("#column").keys()], ["sid:gamma"]);
  } finally {
    await loadDeps(fixtureDeps);
  }
});

test("完了を隠した既定の図: 止まったノードに下流の数を、メモを置いたノードにメモの数を添える", () => {
  assert.equal(q('.node[data-key="task:beta/1"] .bd').textContent, "↓2 ◇1");
  assert.equal(q('.node[data-key="task:alpha/2"] .bd').textContent, "◇1");
});

test("完了を隠した既定の図: メモの一覧と凡例と footer を出す", async () => {
  assert.equal(count("#park-list .mrow:not(.handed)"), 2);
  // メモの一覧は見出しを持たず、件数は repo の絞り込みの選択肢に出る。
  assert.equal(count("#park-title"), 0);
  assert.deepEqual([...q("#repo-filter").options].map((o) => o.textContent), ["All repos", "agents-daemon (2)", "other (0)"]);
  assert.equal(q("#legend").hidden, false);
  assert.equal(q("#completed-label").textContent, "Show completed");
  assert.equal(q("#completed-count").textContent, "2");
  assert.equal(q("#discard-stale").hidden, true);
  assert.match(q("#foot-text").textContent, /daemon running .*Stuck 2 · Working 2 · Waiting 0 · Completed 2 \(hidden\)/);
  // 右の列は header と footer の間の全高を取り、凡例とメモの一覧は依存図の列の幅だけを取る。
  // 要素どうしを assert.equal で比べると、食い違ったときに happy-dom の要素の inspect が終わらないので真偽で比べる。
  const stage = q(".stage");
  assert.ok(q("#column").parentElement === stage, "#column は .stage の直下");
  for (const id of ["#graph", "#legend", "#park"]) {
    const box = q(id).parentElement;
    assert.ok(box !== stage && box.parentElement === stage, `${id} は .stage の中の左の列`);
    assert.ok(box === q("#graph").parentElement, `${id} は #graph と同じ列`);
  }
  await snapshot("graph");
});

test("header の帯は無い: 完了のトグルは依存図の領域の凡例の行に、Update は footer に置く", () => {
  assert.equal(count("header"), 0);
  assert.ok(q("#completed-toggle").parentElement === q("#legend"), "トグルは凡例の行");
  assert.ok(q("#upgrade").parentElement === q("#foot"), "Update は footer");
  // 凡例は丸がタスク、枝の形が PR と示す。
  assert.equal(count("#legend .st.icon.pr-open"), 1);
});

test("拡大縮小の操作: header ではなく図の領域の外枠に置き、図のスクロールと描き直しの外に出す", () => {
  const zoom = q('.zoom[aria-label="Zoom"]');
  // 要素を assert に渡すと、失敗の文面を作るときに DOM 全体を整形して止まる。
  assert.ok(zoom.closest("header.bar") === null, "header の外");
  // #graph はスクロールする領域で、描き直しのたびに中身を作り直すので、その中には置かない。
  assert.ok(zoom.closest("#graph") === null, "#graph の外");
  assert.ok(zoom.parentElement === q("#graph").parentElement, "#graph と同じ親");
  assert.ok(zoom.parentElement.classList.contains("main"));
});

test("拡大縮小の操作: 図の右上に絶対配置で重ね、図の領域と同じ色の背景を持ち、単体ビューより下に置く", () => {
  assert.match(css, /\.stage > \.main \{[^}]*position: relative/);
  const rule = css.match(/^\.zoom \{([^}]*)\}/m)[1];
  assert.match(rule, /position: absolute/);
  assert.match(rule, /top: \d+px/);
  assert.match(rule, /right: \d+px/);
  // 置き場を別の面に見せない。#graph は背景を持たず、body の --bg が見えている。--bg と同じ色の半透明なら、
  // 何も無い所では --bg と見分けが付かず、カードの上でだけ透けてぼける。
  assert.match(rule, /background: var\(--bg-veil\)/);
  assert.doesNotMatch(rule, /box-shadow|border:/);
  assert.match(rule, /-webkit-backdrop-filter: blur\(\d+px\)/);
  const [, r, g, b, alpha] = css.match(/--bg-veil: rgba\((\d+), (\d+), (\d+), ([\d.]+)\)/);
  const hex = [r, g, b].map((v) => Number(v).toString(16).padStart(2, "0")).join("");
  assert.match(css, new RegExp(`--bg: #${hex};`));
  assert.ok(Number(alpha) > 0 && Number(alpha) < 1, `alpha ${alpha}`);
  // ボタンも透かさないと、ぼけが隙間にしか見えない。.tb:hover に負けるよう詳細度を上げない。
  assert.match(css, /:where\(\.zoom\) \.tb \{[^}]*background: var\(--panel-veil\)/);
  const z = Number(rule.match(/z-index: (\d+)/)[1]);
  assert.ok(z > 0 && z < 10, `z-index ${z}`);
});

test("拡大縮小の操作: 「全体を表示」は − / + と同じボタンの形で、オンの間も hover と押下で反応する", () => {
  assert.ok(["tb", "sm"].every((c) => q("#zoom-fit").classList.contains(c)), q("#zoom-fit").className);
  assert.equal(q("#zoom-fit").tagName, "BUTTON");
  // .tb:hover と .tb.on は同じ詳細度なので、オンの間の hover は別に書かないと効かない。
  assert.match(css, /\.tb\.on:hover \{[^}]*background:/);
  assert.match(css, /\.tb\.on:active[^{]*\{[^}]*background:/);
  assert.match(css, /\.tb:active[^{]*\{[^}]*background:/);
});

test("拡大縮小の操作: 「全体を表示」は文字を出さないアイコンのボタンで、名前は aria-label と title で伝える", () => {
  const fit = q("#zoom-fit");
  assert.equal(fit.textContent.trim(), "");
  assert.equal(count("#zoom-fit svg"), 1);
  assert.equal(fit.getAttribute("aria-label"), "Fit all");
  assert.match(fit.getAttribute("title"), /^Fit all/);
  assert.match(css, /\.zoom #zoom-fit \{[^}]*width: 28px/);
});

test("拡大縮小の操作: 図を描き直しても残り、押すと拡大率が変わる", () => {
  q("#completed-check").click();
  q("#completed-check").click();
  const before = q("#zoom-reset").textContent;
  q("#zoom-in").click();
  try {
    assert.notEqual(q("#zoom-reset").textContent, before);
  } finally {
    q("#zoom-fit").click();
  }
});

// heads は単体ビューの関係の見出しを「語 · 件数」で返す。件数は見出しの横の印 (.counter) に出る。
const heads = (pop) => [...pop.querySelectorAll(".grp > .gh")].map((h) => `${h.querySelector(".ph").textContent} · ${h.querySelector(".counter").textContent}`);

test("ノードを選ぶと単体ビューを開き、待っている先と待たれている先を並べる", async () => {
  q('.node[data-key="task:beta/1"]').click();
  const pop = q("#pop");
  assert.equal(pop.hidden, false);
  assert.equal(pop.querySelector(".title").textContent, "画面を描く");
  // 直近と、その先へたどれるノードは別のグループに分け、見出しの数はそのグループの行の数にする。
  assert.deepEqual(heads(pop).slice(0, 4), ["Blocks · 1", "Blocks (indirect) · 1", "Blocked by · 1", "Blocked by (indirect) · 1"]);
  const titles = (grp) => [...grp.querySelectorAll(".lk > button:first-of-type")].map((b) => b.textContent);
  assert.deepEqual([...pop.querySelectorAll(".grp")].slice(0, 4).map(titles), [["スクリーンショットを撮る"], ["PR を作る"], ["API を実装する"], ["スキーマを決める"]]);
  // 閉じるのは文字の × ではなくアイコンのボタン。
  assert.equal(pop.querySelector(".x").getAttribute("aria-label"), "Close");
  assert.equal(pop.querySelectorAll(".x svg").length, 1);
  // 題が切れても見分けられるよう、関係の行の題は全文を tooltip に持つ。
  const rows = [...pop.querySelectorAll(".grp .lk > button:first-of-type")];
  assert.ok(rows.length > 0);
  for (const b of rows) assert.equal(b.title, b.textContent);
  await snapshot("graph-popup");
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  assert.equal(pop.hidden, true);
});

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));
const escape = () => document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));

test("タスクの説明: URL、#123、相対パスをリンクにし、押すと target を開いて単体ビューは閉じない", async () => {
  q('.node[data-key="task:beta/2"]').click();
  const pop = q("#pop");
  const as = [...pop.querySelectorAll("p a.ref")];
  assert.deepEqual(as.map((a) => a.textContent), ["https://example.com/a", "#12", "gui/main.go:5"]);
  assert.equal(pop.querySelector("p").textContent, "https://example.com/a と #12 と gui/main.go:5 を見る");
  opened.length = 0;
  for (const a of as) a.click();
  await flush();
  assert.deepEqual(opened, ["https://example.com/a", "https://github.com/usadamasa/agents-daemon/issues/12", "/repo/agents-daemon/gui/main.go"]);
  assert.equal(pop.hidden, false);
  await snapshot("graph-popup-links");
  escape();
});

test("リンクを開けなかったら理由を footer に出す", async () => {
  q('.node[data-key="task:beta/2"]').click();
  openFailure = "開けない: /repo/agents-daemon/gui/main.go";
  try {
    q("#pop p a.ref").click();
    await flush();
    assert.ok(q("#foot-text").textContent.includes(openFailure), q("#foot-text").textContent);
  } finally {
    openFailure = "";
    escape();
  }
});

test("メモの detail: repo を基準にリンクにする", async () => {
  q('.mrow[data-memo="memo-2"]').click();
  const as = [...q("#pop").querySelectorAll("p a.ref")];
  opened.length = 0;
  for (const a of as) a.click();
  await flush();
  assert.deepEqual(opened, [
    "/repo/agents-daemon/gui/main.go",
    "https://github.com/usadamasa/agents-daemon/issues/7",
    "https://github.com/usadamasa/workspace/issues/8",
    "https://github.com/usadamasa/workspace/issues/8",
  ]);
  escape();
});

test("メモの既定: 本文と同じく repo を基準にリンクにする (#498)", async () => {
  q('.mrow[data-memo="memo-2"]').click();
  try {
    const dd = [...q("#pop").querySelectorAll(".kv dt")].find((d) => d.textContent === "Default").nextElementSibling;
    assert.equal(dd.textContent, "#7 が閉じるまで gui/main.go:5 は触らない");
    const as = [...dd.querySelectorAll("a.ref")];
    assert.deepEqual(as.map((a) => a.textContent), ["#7", "gui/main.go:5"]);
    opened.length = 0;
    for (const a of as) a.click();
    await flush();
    assert.deepEqual(opened, ["https://github.com/usadamasa/agents-daemon/issues/7", "/repo/agents-daemon/gui/main.go"]);
  } finally {
    escape();
  }
});

test("メモのファイル: 形を問わず 1 件ずつリンクにし、相対パスは repo を基準にする (#498)", async () => {
  q('.mrow[data-memo="memo-2"]').click();
  try {
    const dd = [...q("#pop").querySelectorAll(".kv dt")].find((d) => d.textContent === "Files").nextElementSibling;
    assert.equal(dd.textContent, "Makefile, /abs/notes.md, ../other/y.md");
    const as = [...dd.querySelectorAll("a.ref")];
    assert.deepEqual(as.map((a) => a.textContent), ["Makefile", "/abs/notes.md", "../other/y.md"]);
    opened.length = 0;
    for (const a of as) a.click();
    await flush();
    assert.deepEqual(opened, ["/repo/agents-daemon/Makefile", "/abs/notes.md", "/repo/agents-daemon/../other/y.md"]);
  } finally {
    escape();
  }
});

test("タスクの説明: #123 は同じ文の参照と番号が合えばその repo と種類、合わなければタスクの repo で補う (#562)", async () => {
  q('.node[data-key="task:alpha/4"]').click();
  const as = [...q("#pop").querySelectorAll("p a.ref")];
  assert.deepEqual(as.map((a) => a.textContent), ["pr:usadamasa/workspace#3", "#3", "#9"]);
  opened.length = 0;
  for (const a of as) a.click();
  await flush();
  assert.deepEqual(opened, [
    "https://github.com/usadamasa/workspace/pull/3",
    "https://github.com/usadamasa/workspace/pull/3",
    "https://github.com/usadamasa/agents-daemon/issues/9",
  ]);
  escape();
});

test("辺の note: #123 は番号の合う端点の参照の repo と種類で補う (#709)", async () => {
  q('.node[data-key="pr:usadamasa/agents-daemon#254"]').click();
  const a = q("#pop .lk .note a.ref");
  assert.equal(a.textContent, "#254");
  opened.length = 0;
  a.click();
  await flush();
  assert.deepEqual(opened, ["https://github.com/usadamasa/agents-daemon/pull/254"]);
  escape();
});

test("タスクの題の #番号: カードの tooltip と単体ビューの References に repo 名#番号 と引いた題を出し、行を押すと開く (#474)", async () => {
  assert.equal(q('.node[data-key="task:alpha/5"]').title, "agents-daemon#254 依存図の色を状態ごとに分ける\nworkspace#12 横断の作業の置き場を決める");
  q('.node[data-key="task:alpha/5"]').click();
  const pop = q("#pop");
  assert.ok(heads(pop).includes("References · 2"), heads(pop).join(", "));
  const rows = [...pop.querySelectorAll(".mention")];
  assert.deepEqual(
    rows.map((r) => [r.querySelector("button").textContent, r.querySelector(".mt").textContent]),
    [
      ["agents-daemon#254", "依存図の色を状態ごとに分ける"],
      ["workspace#12", "横断の作業の置き場を決める"],
    ],
  );
  opened.length = 0;
  for (const r of rows) r.querySelector("button").click();
  await flush();
  assert.deepEqual(opened, ["https://github.com/usadamasa/agents-daemon/pull/254", "https://github.com/usadamasa/workspace/issues/12"]);
  assert.equal(pop.hidden, false);
  await snapshot("graph-popup-mentions");
  escape();
});

test("辺の note の #番号: 関係の行の note の tooltip に引いた題を出す (#474)", async () => {
  q('.node[data-key="pr:usadamasa/agents-daemon#254"]').click();
  assert.equal(q("#pop .lk .note").title, "agents-daemon#254 依存図の色を状態ごとに分ける");
  escape();
});

test("PR のノードの単体ビュー: 見出しは PR の題で、番号と repo は状態の chip に残す", async () => {
  q('.node[data-key="pr:usadamasa/agents-daemon#254"]').click();
  const pop = q("#pop");
  assert.equal(pop.querySelector(".title").textContent, "依存図の色を状態ごとに分ける");
  assert.equal(pop.querySelector(".chips .chip").textContent, "Dropped · PR #254 · usadamasa/agents-daemon");
  // 間接のグループは行が無ければ出さない。直近のグループは 0 件でも出す。
  assert.deepEqual(heads(pop), ["Blocks · 1", "Blocked by · 0"]);
  await snapshot("graph-popup-ref");
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
});

test("PR のノードの単体ビュー: Open で PR を開き、単体ビューは閉じない (#559)", async () => {
  q('.node[data-key="pr:usadamasa/agents-daemon#254"]').click();
  const pop = q("#pop");
  const open = [...pop.querySelectorAll(".act")].find((b) => b.textContent === "Open");
  assert.ok(open, "Open の動詞が無い");
  opened.length = 0;
  open.click();
  await flush();
  assert.deepEqual(opened, ["https://github.com/usadamasa/agents-daemon/pull/254"]);
  assert.equal(pop.hidden, false);
  escape();
});

test("参照でないノードの単体ビューには Open の動詞を出さない", () => {
  q('.node[data-key="task:beta/2"]').click();
  assert.deepEqual([...q("#pop").querySelectorAll(".act")].filter((b) => b.textContent === "Open"), []);
  escape();
});

test("状態の丸の色は .dot と .st で 1 つの規則を共有し、色の鍵の無い丸は灰で出る", () => {
  for (const tone of new Set(Object.values(STATE_TONE))) {
    assert.match(css, new RegExp(`^:is\\(\\.dot, \\.st\\)\\.${tone} \\{ background: `, "m"), tone);
  }
  assert.doesNotMatch(css, /^\.(dot|st)\.[\w-]+ \{ background: /m);
  assert.match(css, /^:is\(\.dot, \.st\) \{[^}]*background: var\(--gray-dot\);/m);
  assert.doesNotMatch(css, /^\.(dot|st) \{[^}]*background: /m);
});

// スクロールの跳ね返りとホイールの受け渡しは WKWebView の描画でしか起きず、happy-dom では再現できないので規則の有無で確かめる。
test("窓とスクロールする領域はどれも、端を越えたスワイプで跳ね返らない", () => {
  assert.match(css, /^:is\(html, body, \.graph, \.column, \.park \.ls, \.pop\) \{ overscroll-behavior: none; \}/m);
  assert.doesNotMatch(css, /overscroll-behavior: (auto|contain)/);
});

// WKWebView は overflow: hidden の箱 (拡大縮小の枠、カード) もスクロールの節に数え、そこに overscroll-behavior: none が
// あるとホイールを #graph へ渡さない。
test("スクロールしない箱には overscroll-behavior を置かず、ホイールを依存図の領域へ渡す", () => {
  assert.doesNotMatch(css, /^\* \{[^}]*overscroll-behavior/m);
  assert.equal(css.match(/overscroll-behavior/g).length, 1);
});

// happy-dom はレイアウトを計算しないので、style.css の寸法から右の列の中の幅を求める。
test("右の列の中の幅はカードの幅以上で、横にはみ出してスクロールしない", () => {
  const px = (rule, prop) => Number(css.match(new RegExp(`^${rule} \\{[^}]*\\b${prop}: (\\d+)px`, "m"))[1]);
  const column = css.match(/^\.column \{[^}]*\}/m)[0];
  assert.match(column, /box-sizing: border-box/);
  assert.match(column, /border-left: 1px /);
  const inner = px("\\.column", "width") - 2 * px("\\.column", "padding") - 1;
  assert.ok(inner >= px("\\.node", "width"), `右の列の中の幅 ${inner}`);
});

test("単体ビューの状態のラベルは丸を持たず、状態の色の鍵を class に持つ", () => {
  const label = (key) => {
    q(`.node[data-key="${key}"]`).click();
    const chip = q("#pop .chips .chip");
    const got = { cls: chip.getAttribute("class"), dots: chip.querySelectorAll(".dot").length };
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    return got;
  };
  assert.deepEqual(label("task:alpha/2"), { cls: "chip ok", dots: 0 });
  assert.deepEqual(label("sid:gamma"), { cls: "chip", dots: 0 });
  assert.deepEqual(label("task:beta/2"), { cls: "chip", dots: 0 });
  // ラベルは枠だけで塗らない。
  assert.match(css, /^\.chip \{[^}]*background: transparent/m);
});

test("緑は working の鍵で描く: daemon が動いている footer の丸と open のメモのラベル", () => {
  assert.equal(q("#foot .dot").getAttribute("class"), "dot working");
  q(".mrow").click();
  assert.equal(q("#pop .chips .chip").getAttribute("class"), "chip ok");
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
});

test("作業のノード: 日本語の変換を確定する Enter では題を確定せず、変換が終わった後の Enter で確定する (#706)", async () => {
  q('.node[data-key="sid:zeta"]').click();
  q("#pop .title").click();
  const field = q("#pop .title");
  field.textContent = "題を直す";
  field.dispatchEvent(new Event("input", { bubbles: true }));
  const ran = [];
  answers["main.Daemon.Run"] = "";
  const byName = window.wails.Call.ByName;
  window.wails.Call.ByName = async (name, ...args) => {
    if (name === "main.Daemon.Run") ran.push(JSON.parse(args[1]).subject);
    return byName(name, ...args);
  };
  const key = (type, init = {}) => field.dispatchEvent(new KeyboardEvent(type, { key: "Enter", bubbles: true, ...init }));
  const settle = async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
    await new Promise((resolve) => setTimeout(resolve, 0));
  };
  try {
    // 変換中の Enter (Chrome などは isComposing を立てる)。
    key("keydown", { isComposing: true });
    field.dispatchEvent(new Event("compositionend", { bubbles: true }));
    key("keyup");
    // WebKit は isComposing の無い Enter の keydown を keyCode 229 で送ることがある (compositionend より先に来ても止める)。
    key("keydown", { keyCode: 229 });
    field.dispatchEvent(new Event("compositionend", { bubbles: true }));
    key("keyup");
    // compositionend の直後の Enter は、keyCode が 13 でも変換の確定として扱う。
    field.dispatchEvent(new Event("compositionend", { bubbles: true }));
    key("keydown", { keyCode: 13 });
    key("keyup");
    await settle();
    assert.deepEqual(ran, [], "変換を確定する Enter で題を確定した");
    assert.equal(q("#pop .title"), field);
    assert.equal(field.getAttribute("contenteditable"), "plaintext-only");

    // 変換が終わった後の Enter で確定する。
    key("keydown", { keyCode: 13 });
    await settle();
    assert.deepEqual(ran, ["題を直す"]);
  } finally {
    window.wails.Call.ByName = byName;
    delete answers["main.Daemon.Run"];
    await loadDeps(fixtureDeps);
  }
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
});

test("作業のノード: 題の欄で打った字は、Esc 以外で閉じても指示の欄と次の題の欄に残らない (#714)", () => {
  const tell = () => [...q("#pop").querySelectorAll(".acts .act")].find((b) => b.textContent === "Tell").click();
  const instruction = () => q("#pop textarea")?.value;
  // typeTitle は zeta の単体ビューを開き、題の欄に字を打つ。
  const typeTitle = () => {
    q('.node[data-key="sid:zeta"]').click();
    q("#pop .title").click();
    const field = q("#pop .title");
    field.textContent = "打ちかけの題";
    field.dispatchEvent(new Event("input", { bubbles: true }));
  };
  // reopenedTitle は zeta の題の欄を開き直したときの中身。zeta を選んでいなければ選び直す。確かめた後は題の欄を Esc で、
  // 単体ビューを × で閉じる。
  const reopenedTitle = ({ select = true } = {}) => {
    if (select) q('.node[data-key="sid:zeta"]').click();
    q("#pop .title").click();
    const text = q("#pop .title").textContent;
    q("#pop .title").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    q("#pop .x").click();
    return text;
  };
  try {
    // 題を打ったまま Tell を開く。
    typeTitle();
    tell();
    assert.equal(instruction(), "");
    tell();
    assert.equal(reopenedTitle({ select: false }), "zeta");

    // 題を打ったまま単体ビューを × で閉じる。
    typeTitle();
    q("#pop .x").click();
    assert.equal(reopenedTitle(), "zeta");
    typeTitle();
    q("#pop .x").click();
    q('.node[data-key="sid:zeta"]').click();
    tell();
    assert.equal(instruction(), "");
    q("#pop .x").click();

    // 題を打ったまま別のノードを選ぶ。
    typeTitle();
    q('.node[data-key="task:beta/1"]').click();
    assert.equal(reopenedTitle(), "zeta");
    typeTitle();
    q('.node[data-key="task:beta/1"]').click();
    tell();
    assert.equal(instruction(), "");
  } finally {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  }
});

test("作業のノード: 題そのものを押すとその場で直せ、自動で付けた題は chip で分かり、終了したものは一覧から外せる", async () => {
  // 箱の副題には出どころを出さない (そこでは何もできない)。
  assert.doesNotMatch(q('.node[data-key="sid:zeta"] small').textContent, /題/);
  q('.node[data-key="sid:zeta"]').click();
  const pop = q("#pop");
  // 自動で付けた題の chip は出どころの説明で、状態の色 (ok / warn / err) を使わない。
  assert.equal(pop.querySelector(".chips .chip.guess").textContent, "Auto-titled");
  assert.equal(pop.querySelectorAll(".chips .chip.warn").length, 0);
  // 動詞のバーに「題を直す」は無く、題 (対象) そのものが入口。
  let verbs = [...pop.querySelectorAll(".acts .act")].map((b) => b.textContent);
  assert.ok(!verbs.includes("Rename") && !verbs.includes("Remove"), verbs.join(" / "));
  assert.ok(heads(pop).some((t) => t.startsWith("Blocks · ")), heads(pop).join(" / "));
  const title = pop.querySelector(".title");
  assert.equal(title.getAttribute("role"), "button");
  title.click();
  await snapshot("graph-popup-work");
  // 押した題そのものが欄になる。別の入力欄やボタンを重ねず、書体・折り返し・幅は題の表示のまま。
  const field = pop.querySelector(".title");
  assert.equal(field.getAttribute("contenteditable"), "plaintext-only");
  assert.equal(field.getAttribute("role"), "textbox");
  assert.equal(field.getAttribute("aria-label"), "Work title");
  assert.equal(field.textContent, "zeta");
  assert.equal(pop.querySelectorAll(".title input, .title button").length, 0);
  assert.equal(document.activeElement, field);
  // 直すのは Enter、戻すのは Escape。案内は題の上の行に小さく添え、chip の行を押し下げない。
  assert.match(pop.querySelector(".head .ph .hint")?.textContent ?? "", /Enter.*Esc/);
  assert.equal(field.nextElementSibling, pop.querySelector(".head .chips"));
  // 編集中も表示のときと同じ太さの下線だけで示し、枠や余白を足して高さを変えない。
  const rule = (selector) => css.match(new RegExp(`^${selector.replace(/[.()]/g, "\\$&")} \\{([^}]*)\\}`, "m"))?.[1] ?? "";
  assert.match(rule(".pop .title.editable"), /border-bottom: 1px dashed/);
  assert.match(rule(".pop .title.editing"), /border-bottom: 1px solid/);
  assert.doesNotMatch(rule(".pop .title.editing"), /padding|border:/);
  // 打っている途中の読み直しでは組み直さない (focus と打った字を保つ)。
  field.textContent = "zeta 2";
  field.dispatchEvent(new Event("input", { bubbles: true }));
  await loadDeps(fixtureDeps);
  assert.equal(pop.querySelector(".title"), field);
  assert.equal(field.textContent, "zeta 2");
  field.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
  assert.equal(pop.querySelector(".title").textContent, "zeta");
  assert.equal(pop.querySelector(".title").getAttribute("contenteditable"), null);

  // Enter で直したら、読み直した題の表示に戻る (欄に focus が残っていても組み直す)。
  pop.querySelector(".title").click();
  const editing = pop.querySelector(".title");
  editing.textContent = "zeta\nrenamed";
  editing.dispatchEvent(new Event("input", { bubbles: true }));
  const renamed = JSON.parse(fixtureDeps);
  renamed.graph.nodes.find((n) => n.key === "sid:zeta").title = "zeta renamed";
  const ran = [];
  answers["main.Daemon.Deps"] = JSON.stringify(renamed);
  answers["main.Daemon.Run"] = "";
  const byName = window.wails.Call.ByName;
  window.wails.Call.ByName = async (name, ...args) => {
    if (name === "main.Daemon.Run") ran.push(JSON.parse(args[1]));
    return byName(name, ...args);
  };
  try {
    editing.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    await new Promise((resolve) => setTimeout(resolve, 0));
    await new Promise((resolve) => setTimeout(resolve, 0));
    // 貼り付けで入った改行は空白に畳んで渡す。
    assert.deepEqual(ran.map((r) => r.subject), ["zeta renamed"]);
    const shown = pop.querySelector(".title");
    assert.equal(shown.getAttribute("contenteditable"), null);
    assert.equal(shown.getAttribute("role"), "button");
    assert.equal(shown.textContent, "zeta renamed");
    assert.equal(pop.querySelector(".head .ph .hint"), null);
  } finally {
    window.wails.Call.ByName = byName;
    delete answers["main.Daemon.Run"];
    await loadDeps(fixtureDeps);
  }
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));

  // 折り返す長い題も、欄になったとき 1 行に潰さない (同じ要素のまま折り返す)。
  const data = JSON.parse(fixtureDeps);
  data.graph.nodes.find((n) => n.key === "sid:zeta").title = "依存図の単体ビューで作業の題をその場で直す欄の見た目を題の表示に揃え、chip の行を動かさない";
  await loadDeps(JSON.stringify(data));
  try {
    q('.node[data-key="sid:zeta"]').click();
    pop.querySelector(".title").click();
    await snapshot("graph-popup-work-long");
    assert.equal(pop.querySelector(".title").getAttribute("contenteditable"), "plaintext-only");
    pop.querySelector(".title").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  } finally {
    await loadDeps(fixtureDeps);
  }

  q('.node[data-key="sid:gamma"]').click();
  verbs = [...pop.querySelectorAll(".acts .act")].map((b) => b.textContent);
  assert.ok(verbs.includes("Remove") && verbs.includes("Memo"), verbs.join(" / "));
  assert.equal(pop.querySelector(".title").getAttribute("role"), "button");
  // prompt から付けた題には chip を出さない。
  assert.equal(pop.querySelector(".chips .chip.guess"), null);
  // タスクのノードの題は直せない。
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  q('.node[data-key="task:beta/1"]').click();
  assert.equal(pop.querySelector(".title").getAttribute("role"), null);
  assert.equal(q("#dismiss-ended").textContent, "Dismiss ended (1)");
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
});

test("辺の端点だけの置き場のカード: 単体で外せてメモにはできず、種類の行は Session で、生きた下流が待つものは一括の数に入らない", async () => {
  const data = JSON.parse(fixtureDeps);
  const gamma = data.graph.nodes.find((n) => n.key === "sid:gamma");
  for (const key of ["sid:ghost-idle", "sid:ghost-waited"]) {
    data.graph.nodes.push({ ...gamma, key, kind: "ref", title: key, origin: undefined, session_id: key.slice(4) });
    data.graph.folded.nodes.push({ key, depth: 0 });
  }
  gamma.depth = 1;
  data.graph.folded.nodes.find((n) => n.key === "sid:gamma").depth = 1;
  data.graph.links.push({ before: "sid:ghost-waited", after: "task:beta/1", kind: "edge" }, { before: "sid:ghost-idle", after: "sid:gamma", kind: "edge" });
  await loadDeps(JSON.stringify(data));
  try {
    assert.equal(q("#dismiss-ended").textContent, "Dismiss ended (2)");
    q('.node[data-key="sid:ghost-waited"]').click();
    const verbs = [...q("#pop").querySelectorAll(".acts .act")].map((b) => b.textContent);
    assert.ok(verbs.includes("Remove") && !verbs.includes("Memo"), verbs.join(" / "));
    // 種類の行は PR / issue の Ref ではなく Session (#710)。
    assert.equal(q("#pop .head .ph").textContent, "Session");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    q('.node[data-key="pr:usadamasa/agents-daemon#254"]').click();
    assert.equal(q("#pop .head .ph").textContent, "Ref");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  } finally {
    await loadDeps(fixtureDeps);
  }
});

test("済んだ PR のカード: 単体で外せてメモにはできず、待つ側にいるだけなら一括の数に入る", async () => {
  q("#completed-check").click();
  const base = q("#dismiss-ended").textContent;
  const data = JSON.parse(fixtureDeps);
  const pr = data.graph.nodes.find((n) => n.key === "pr:usadamasa/agents-daemon#254");
  const merged = "pr:usadamasa/agents-daemon#9";
  data.graph.nodes.push({ ...pr, key: merged, state: "completed", title: "済んだ PR", ref_label: "PR #9 · usadamasa/agents-daemon", downstream: 0, halted: false, stuck: false });
  data.graph.links.push({ before: "task:alpha/5", after: merged, kind: "edge" });
  await loadDeps(JSON.stringify(data));
  try {
    const n = (text) => Number(/\((\d+)\)/.exec(text)?.[1] ?? 0);
    assert.equal(n(q("#dismiss-ended").textContent), n(base) + 1);
    q(`.node[data-key="${merged}"]`).click();
    const verbs = [...q("#pop").querySelectorAll(".acts .act")].map((b) => b.textContent);
    assert.ok(verbs.includes("Remove") && !verbs.includes("Memo"), verbs.join(" / "));
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  } finally {
    q("#completed-check").click();
    await loadDeps(fixtureDeps);
  }
});

test("完了も表示した図: 完了したノードも描き、通り抜けていた辺を元の辺で描く", async () => {
  q("#completed-check").click();
  try {
    const byKey = cards();
    assert.equal(byKey.size, 11);
    assert.deepEqual(keysWith(byKey, "gone"), ["sid:gamma", "task:alpha/1", "task:alpha/3"]);
    assert.equal(count(EDGE), 7);
    assert.equal(count(`${EDGE}.folded`), 0);
    assert.equal(cards("#graph").size, 10);
    assert.ok(byKey.get("task:alpha/1").top < byKey.get("task:alpha/2").top);
    assert.ok(byKey.get("task:alpha/3").top < byKey.get("task:alpha/4").top);
    await snapshot("graph-completed");
  } finally {
    q("#completed-check").click();
  }
  assert.equal(cards().size, 9);
});

// view は拡大縮小の今の見え方: 拡大率の表示、全体表示のオンオフ、枠の大きさと中心の余白、スクロール量。
function view() {
  const frame = q("#graph .zoom-frame");
  const host = q("#graph");
  return {
    label: q("#zoom-reset").textContent,
    fit: q("#zoom-fit").getAttribute("aria-pressed"),
    width: parseFloat(frame.style.width),
    height: parseFloat(frame.style.height),
    marginLeft: parseFloat(frame.style.marginLeft || "0"),
    marginTop: parseFloat(frame.style.marginTop || "0"),
    scrollLeft: host.scrollLeft,
    scrollTop: host.scrollTop,
  };
}

// assertFitted は枠が size から操作の置き場を除いた領域に収まり、左右は中心に、上は中心の余白と操作の置き場の
// 大きい方を空けていることを確かめる。
function assertFitted(v, size) {
  assert.equal(v.fit, "true");
  assert.ok(v.width <= size.width, `枠の幅 ${v.width}`);
  assert.ok(v.height <= size.height - CONTROLS_BAND, `枠の高さ ${v.height}`);
  assert.equal(v.marginLeft, (size.width - v.width) / 2);
  assert.equal(v.marginTop, Math.max(CONTROLS_BAND, (size.height - v.height) / 2));
}

test("既定の図: 全体を表示はオンで、図を見える領域に収めて中心に置く", () => {
  const v = view();
  assertFitted(v, HOST);
  assert.ok(q("#zoom-fit").classList.contains("on"));
  assert.ok(parseInt(v.label, 10) <= 100, `拡大率が ${v.label}`);
});

test("縮小した図: 窓を小さくすると全体表示が 100% より小さくし、図全体を見える領域の中心に収める", async () => {
  const small = { width: 480, height: 320 };
  resize(small);
  try {
    const v = view();
    assert.ok(parseInt(v.label, 10) < 100, `拡大率が ${v.label}`);
    assertFitted(v, small);
    assert.match(q("#graph .canvas").style.transform, /^scale\(0\.\d+\)$/);
    await snapshot("graph-fit");
  } finally {
    resize(HOST);
  }
  assertFitted(view(), HOST);
});

// withSplit は左の列の高さを MAIN、凡例を LEGEND に固定し、#park の高さを style.css と同じく --park-share から決める DOM で
// body を走らせる。#graph は残りの高さになる。
async function withSplit(body) {
  const MAIN = 800;
  const LEGEND = 40;
  const park = q("#park");
  const share = () => parseFloat(park.style.getPropertyValue("--park-share") || "25%") / 100;
  const fix = (e, name, get) => Object.defineProperty(e, name, { configurable: true, get });
  fix(q(".main"), "offsetHeight", () => MAIN);
  fix(q("#legend"), "offsetHeight", () => LEGEND);
  fix(park, "offsetHeight", () => share() * MAIN);
  fix(q("#graph"), "clientHeight", () => MAIN - LEGEND - share() * MAIN);
  window.dispatchEvent(new Event("resize"));
  const pointer = (type, clientY) => q("#park-resize").dispatchEvent(new PointerEvent(type, { clientY, button: 0, pointerId: 1, bubbles: true }));
  try {
    await body({ pointer, height: () => Math.round(share() * MAIN) });
  } finally {
    q("#park-resize")?.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    for (const e of [q(".main"), q("#legend"), park]) delete e.offsetHeight;
    resize(HOST);
  }
}

test("メモの一覧の境界: 引いた分だけ高さが変わり、依存図を残りの高さへ合わせ直し、離した後は動かない", async () => {
  await withSplit(async ({ pointer, height }) => {
    const graph = () => ({ width: HOST.width, height: q("#graph").clientHeight });
    assert.equal(height(), 200);
    pointer("pointermove", 300);
    assert.equal(height(), 200, "押す前の移動では変えない");

    pointer("pointerdown", 480);
    // 全体表示が下限の拡大率で止まらない高さまで引く。
    const before = view().label;
    pointer("pointermove", 260);
    assert.equal(height(), 420);
    assertFitted(view(), graph());
    assert.notEqual(view().label, before);
    pointer("pointermove", 460);
    assert.equal(height(), 220);
    pointer("pointerup", 460);
    assertFitted(view(), graph());
    pointer("pointermove", 100);
    assert.equal(height(), 220);

    // 数秒ごとの読み直しで戻らない。
    await loadDeps(fixtureDeps);
    assert.equal(height(), 220);
    assert.ok(q("#park-resize") !== null);
  });
});

// withSplit は --park-share から高さを作るので、style.css が同じ変数と同じ数を使うことは規則で確かめる。
test("メモの一覧の境界: style.css の高さは --park-share から決まり、既定と下限は split.js と同じ数にする", () => {
  const rule = (selector) => css.match(new RegExp(`^\\${selector} \\{([^}]*)\\}`, "m"))[1];
  assert.equal(rule(".park").match(/flex: 0 1 var\(--park-share, (\d+)%\)/)?.[1], String(DEFAULT_SHARE * 100));
  for (const selector of [".graph", ".park"]) {
    assert.equal(rule(selector).match(/min-height: (\d+)px/)?.[1], String(MIN_PANE), selector);
  }
});

test("メモの一覧の境界: 端まで引いても両方の領域を残し、ダブルクリックで既定の高さに戻す", async () => {
  await withSplit(async ({ pointer, height }) => {
    pointer("pointerdown", 480);
    pointer("pointermove", -1000);
    assert.equal(height(), 600);
    pointer("pointermove", 2000);
    assert.equal(height(), 160);
    pointer("pointerup", 2000);
    q("#park-resize").dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    assert.equal(height(), 200);
  });
});

test("メモの一覧の境界: 変えた高さの割合を、新しいバージョンへの切り替えで渡す", async () => {
  const byName = window.wails.Call.ByName;
  let saved;
  window.wails.Call.ByName = async (name, ...args) => {
    if (name !== "main.Daemon.Upgrade") return byName(name, ...args);
    saved = JSON.parse(args[0]);
    return "";
  };
  try {
    await withSplit(async ({ pointer }) => {
      pointer("pointerdown", 480);
      pointer("pointermove", 280);
      pointer("pointerup", 280);
      await q("#upgrade").onclick();
      assert.equal(saved.parkShare, 0.5);
    });
  } finally {
    window.wails.Call.ByName = byName;
    q("#upgrade").disabled = false;
  }
});

test("下限より小さくしないと収まらない図: 下限で止め、上 (根の側) と横の中心を見せる", async () => {
  const tiny = { width: 120, height: 90 };
  resize(tiny);
  try {
    const v = view();
    assert.equal(v.label, "30%");
    assert.equal(v.fit, "true");
    assert.ok(v.width > tiny.width && v.height > tiny.height, `枠 ${v.width} × ${v.height}`);
    assert.equal(v.marginLeft, 0);
    assert.equal(v.marginTop, CONTROLS_BAND);
    assert.equal(v.scrollTop, 0);
    assert.equal(v.scrollLeft, (v.width - tiny.width) / 2);
    // 拡大率の変わらない描き直しでは、利用者が動かしたスクロールを保つ。
    q("#graph").scrollTo(5, 40);
    q("#completed-check").click();
    q("#completed-check").click();
    assert.deepEqual([q("#graph").scrollLeft, q("#graph").scrollTop], [5, 40]);
    await snapshot("graph-fit-min");
  } finally {
    resize(HOST);
  }
});

test("拡大した図: 操作の置き場の余白を差し引いて、見えている領域の中央の点を同じ画面位置に残す", () => {
  q("#zoom-reset").click();
  q("#graph").scrollTo(0, 0);
  try {
    const canvas = q("#graph .canvas");
    assert.equal(view().marginTop, CONTROLS_BAND);
    q("#zoom-in").click();
    // 窓の中央 (260) が指す図の点は余白を引いた 212。1.2 倍の位置に余白を足して窓の中央へ戻す。
    assert.ok(Math.abs(view().scrollTop - (212 * 1.2 + CONTROLS_BAND - 260)) < 1e-9, `scrollTop ${view().scrollTop}`);
    assert.equal(canvas.style.transform, "scale(1.2)");
  } finally {
    q("#zoom-fit").click();
  }
});

test("全体表示がオンの間は、描き直すたびに合わせ直し、同じ図なら拡大率も位置も変えない", () => {
  const first = view();
  q("#completed-check").click();
  try {
    // 完了も表示すると図が変わり、その図に合わせ直す。
    assertFitted(view(), HOST);
  } finally {
    q("#completed-check").click();
  }
  assert.deepEqual(view(), first);
});

test("利用者が拡大縮小すると全体表示をオフにし、描き直しても拡大率を保つ。押し直すとまた合わせる", async () => {
  const fitted = view();
  q("#zoom-in").click();
  try {
    const zoomed = view();
    assert.equal(zoomed.fit, "false");
    assert.ok(!q("#zoom-fit").classList.contains("on"));
    assert.notEqual(zoomed.label, fitted.label);
    q("#completed-check").click();
    q("#completed-check").click();
    resize(HOST);
    assert.equal(view().label, zoomed.label);
    assert.equal(view().fit, "false");
    q("#zoom-reset").click();
    assert.equal(view().label, "100%");
    assert.equal(view().fit, "false");
    await snapshot("graph-fit-off");
  } finally {
    q("#zoom-fit").click();
  }
  assert.deepEqual(view(), fitted);
  // オンのときに押すとオフになり、拡大率はそのまま残す。
  q("#zoom-fit").click();
  try {
    assert.equal(view().fit, "false");
    assert.equal(view().label, fitted.label);
  } finally {
    q("#zoom-fit").click();
  }
  assert.equal(view().fit, "true");
});

// ---- 単体ビューの中の操作 ----

// verb は開いている単体ビューの動詞のボタンを語で引く。
const verb = (label) => [...q("#pop").querySelectorAll(".acts .act")].find((b) => b.textContent === label);
const buttonTexts = () => [...q("#pop").querySelectorAll("button")].map((b) => b.textContent);

test("タスクの動詞: アイコンの下に短い語を置き、横長のボタンにしない", () => {
  q('.node[data-key="task:beta/1"]').click();
  try {
    const acts = [...q("#pop").querySelectorAll(".acts .act")];
    assert.deepEqual(acts.map((b) => b.textContent), ["Tell", "Link", "Hand", "Start", "Done", "Memo", "Delete"]);
    for (const b of acts) assert.equal(b.querySelectorAll('svg[viewBox="0 0 16 16"]').length, 1, b.textContent);
    assert.match(css, /^\.act \{[^}]*flex-direction: column/m);
  } finally {
    escape();
  }
});

// cssPx は style.css で selector の規則 (行頭から書いたもの) が持つ property の値の px の数を順に返す。
function cssPx(selector, property) {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const m = new RegExp(`^${escaped} \\{[^}]*?(?:^|[\\s;{])${property}: ([^;]+);`, "m").exec(css);
  assert.ok(m, `${selector} の ${property}`);
  return [...m[1].matchAll(/(-?\d+(?:\.\d+)?)px/g)].map((x) => Number(x[1]));
}

// actsLayout は開いている単体ビューの動詞の並びを、ボタンと間隔 (.gap) の class の列で返す。
const actsLayout = () => [...q("#pop .acts").children].map((e) => (e.classList.contains("gap") ? "|" : e.textContent));

test("危ない動詞は右端に寄せ、ほかの動詞との間に間隔を置く", () => {
  q('.node[data-key="task:beta/1"]').click();
  try {
    assert.deepEqual(actsLayout(), ["Tell", "Link", "Hand", "Start", "Done", "Memo", "|", "Delete"]);
  } finally {
    escape();
  }
  q('.mrow[data-memo="memo-1"]').click();
  try {
    assert.deepEqual(actsLayout(), ["Task", "Issue", "|", "Discard"]);
  } finally {
    escape();
  }
  // 間隔は最小の幅を持ち、空きがあれば伸びて危ない動詞を右端へ押す。
  assert.match(css, /^\.acts \.gap \{[^}]*flex: 1 0 \d+px/m);
});

test("最も動詞の多いタスクの単体ビューでも、動詞は最小の幅と間隔を足して 1 行に収まる", () => {
  q('.node[data-key="task:beta/1"]').click();
  let count;
  try {
    count = q("#pop .acts").querySelectorAll(".act").length;
  } finally {
    escape();
  }
  // タスクの動詞は Tell・Link・Hand・Start・Done・Memo・Delete の 7 つが上限 (Open は参照、Remove は終了したもの)。
  assert.equal(count, 7);
  const [popWidth] = cssPx(".pop", "width");
  const [padding] = cssPx(".pop", "padding");
  const [border] = cssPx(".pop", "border");
  // margin は「0 -4px」の形で、px を持つのは左右の値だけ。
  const [side] = cssPx(".acts", "margin");
  const [minWidth] = cssPx(".act", "min-width");
  const [gap] = cssPx(".acts .gap", "flex");
  // .acts の左右の負の margin の分だけ、並べられる幅は中身の幅より広い。
  const row = popWidth - 2 * padding - 2 * border - 2 * side;
  assert.ok(gap >= 8, `間隔 ${gap}px`);
  assert.ok(count * minWidth + gap <= row, `${count} × ${minWidth}px + ${gap}px > ${row}px`);
});

test("指示の欄: 見出しも横長の送るボタンも置かず、枠の中の ⌘↵ で送る", async () => {
  q('.node[data-key="task:beta/1"]').click();
  try {
    verb("Tell").click();
    const box = q("#pop .composer");
    assert.equal(box.querySelector("textarea").placeholder, "Instruction");
    const send = box.querySelector("button.send");
    assert.equal(send.textContent, "⌘↵");
    assert.equal(send.getAttribute("aria-label"), "Send");
    assert.equal(send.disabled, true);
    // 閉じるのは押している動詞をもう一度押す。「やめる」のボタンは置かない。
    assert.equal(buttonTexts().includes("Cancel"), false);
    assert.equal(verb("Tell").getAttribute("aria-pressed"), "true");
    await snapshot("graph-popup-tell");
    verb("Tell").click();
    assert.equal(count("#pop .composer"), 0);
  } finally {
    escape();
  }
});

test("渡す: 補足の欄の下に、生きているセッションと新しく起こす repo を行の一覧で出す", async () => {
  q('.node[data-key="task:beta/1"]').click();
  try {
    verb("Hand").click();
    const pop = q("#pop");
    assert.equal(pop.querySelector(".composer textarea").placeholder, "Note (optional)");
    // 行を押すと渡るので、補足の欄は送る印を持たない。
    assert.equal(count("#pop .composer button.send"), 0);
    assert.deepEqual([...pop.querySelectorAll(".picker .ph")].map((p) => p.textContent), ["Sessions", "New session"]);
    const rows = [...pop.querySelectorAll(".picker .row")];
    assert.deepEqual(rows.filter((r) => r.querySelector(".s") && !/ago$/.test(r.querySelector(".s").textContent)).map((r) => r.querySelector(".t").textContent), ["alpha", "zeta"]);
    // repo の行は名前と、最後に見た時刻からの経過を分けて持つ。
    const repo = rows.find((r) => r.querySelector(".t")?.textContent === "agents-daemon");
    assert.equal(repo.querySelector(".s").textContent, "<1h ago");
    assert.equal(rows.at(-1).textContent, "Choose folder…");
    assert.equal(buttonTexts().includes("Cancel"), false);
    await snapshot("graph-popup-hand");
  } finally {
    escape();
  }
});

test("依存を足す: 先に済ませる候補を行の一覧で出す", async () => {
  q('.node[data-key="task:beta/1"]').click();
  try {
    verb("Link").click();
    const pop = q("#pop");
    assert.deepEqual([...pop.querySelectorAll(".picker .ph")].map((p) => p.textContent), ["Add blocker"]);
    const rows = [...pop.querySelectorAll(".picker .row")];
    assert.ok(rows.length > 0);
    for (const r of rows) assert.equal(r.querySelectorAll(".st").length, 1);
    await snapshot("graph-popup-link");
  } finally {
    escape();
  }
});

test("着手: 補足の欄の枠の中の ⌘↵ で頼み、横長の頼むボタンを置かない", async () => {
  q('.node[data-key="task:beta/1"]').click();
  try {
    verb("Start").click();
    const send = q("#pop .composer button.send");
    assert.equal(send.textContent, "⌘↵");
    assert.equal(send.getAttribute("aria-label"), "Ask to start");
    // 補足は空でも頼める。
    assert.equal(send.disabled, false);
    await snapshot("graph-popup-start");
  } finally {
    escape();
  }
});

test("関係の行: 依存を外す操作は行の右端のアイコンだけのボタンにする", () => {
  q('.node[data-key="pr:usadamasa/agents-daemon#254"]').click();
  try {
    const b = q("#pop .lk button.icon");
    assert.equal(b.textContent, "");
    assert.equal(b.getAttribute("aria-label"), "Unlink");
    assert.equal(b.querySelectorAll("svg").length, 1);
    // 直接か間接かはグループの見出しが示すので、行には印を置かない。
    assert.equal(q("#pop").querySelectorAll(".lk > .ph").length, 0);
  } finally {
    escape();
  }
});

test("終了したセッションから移したメモにだけ adopted の印を付け、ほかのメモには何も添えない", async () => {
  const made = JSON.parse(fixtureDeps);
  const placed = structuredClone(made.repos[0].memos[0]);
  made.repos[0].memos.push({ ...placed, id: "memo-adopted", origin: "adopted", title: "残ったタスク" });
  try {
    await loadDeps(JSON.stringify(made));
    q('.node[data-key="task:alpha/2"]').click();
    const group = [...document.querySelectorAll("#pop .grp")].find((g) => g.querySelector(".gh .ph").textContent === "Memos placed");
    const marks = new Map([...group.querySelectorAll(".lk")].map((row) => [row.querySelector("button").textContent, [...row.querySelectorAll(".chip")].map((c) => c.textContent)]));
    assert.deepEqual(marks, new Map([[placed.title, []], ["残ったタスク", ["adopted"]]]));
    q('.mrow[data-memo="memo-adopted"]').click();
    assert.equal(q("#pop .head .ph").textContent, "agents-daemon · adopted");
  } finally {
    await loadDeps(fixtureDeps);
    escape();
  }
});

test("メモの単体ビュー: 見出しは repo だけで、置いた出どころは表の From の行に 1 行で出す", async () => {
  q('.mrow[data-memo="memo-1"]').click();
  try {
    const pop = q("#pop");
    assert.equal(pop.querySelector(".head .ph").textContent, "agents-daemon");
    assert.deepEqual([...pop.querySelectorAll(".acts .act")].map((b) => b.textContent), ["Task", "Issue", "Discard"]);
    assert.deepEqual([...pop.querySelectorAll(".kv dt")].map((d) => d.textContent), ["Default", "Files", "From"]);
    const from = [...pop.querySelectorAll(".kv dd")].at(-1);
    assert.equal(from.textContent, "alpha · API を実装する · 11/07 10:30");
    // 置いたときのタスクは、押すとそのタスクを選ぶリンクにする。
    from.querySelector("a.ref").click();
    assert.equal(q("#pop .title").textContent, "API を実装する");
    q('.mrow[data-memo="memo-1"]').click();
    await snapshot("graph-popup-memo");
  } finally {
    escape();
  }
});

test("生きているセッションが着手したメモは Task / Issue を押せず、誰が着手したかと外し方を出す。Discard は押せる", async () => {
  const made = JSON.parse(fixtureDeps);
  made.repos[0].memos.find((m) => m.id === "memo-1").taken_by = { session_id: "sid-beta", session: "beta" };
  try {
    // 渡す先を選んでいる間に着手されたら、宛先の欄も閉じる。
    q('.mrow[data-memo="memo-1"]').click();
    [...q("#pop").querySelectorAll(".acts .act")].find((b) => b.textContent === "Task").click();
    assert.notEqual(q("#pop .picker"), null);
    await loadDeps(JSON.stringify(made));

    const pop = q("#pop");
    assert.deepEqual([...pop.querySelectorAll(".acts .act")].map((b) => [b.textContent, b.disabled]), [["Task", true], ["Issue", true], ["Discard", false]]);
    assert.equal(pop.querySelector(".picker"), null);
    assert.deepEqual([...pop.querySelectorAll(".head .chips .chip")].map((c) => c.textContent), ["open", "fixing: beta"]);
    const note = pop.querySelector(".taken").textContent;
    assert.match(note, /^beta is fixing this memo/);
    assert.match(note, /"id":"memo-1","status":"open".*park set/);
    await snapshot("graph-popup-memo-taken");
  } finally {
    await loadDeps(fixtureDeps);
    escape();
  }
});

// popGroups は単体ビューのグループを見出し → 行の字の並びで返す。
function popGroups() {
  return new Map([...document.querySelectorAll("#pop .grp")].map((g) => [g.querySelector(".gh .ph").textContent, [...g.querySelectorAll(".lk button")].map((b) => b.textContent)]));
}

test("渡したメモ (sid:): 宛先のノードの単体ビューに Memos received で出し、押すとメモを開き、To の chip で宛先へ移る (#292)", async () => {
  q('.node[data-key="task:beta/1"]').click();
  try {
    assert.deepEqual(popGroups().get("Memos received"), ["beta に渡した脇のバグ"]);
    // 宛先のノードでないノードには出さない。
    q('.node[data-key="task:alpha/2"]').click();
    assert.equal(popGroups().has("Memos received"), false);
    q('.node[data-key="task:beta/1"]').click();
    [...q("#pop").querySelectorAll(".grp .lk button")].find((b) => b.textContent === "beta に渡した脇のバグ").click();

    const pop = q("#pop");
    assert.equal(pop.hidden, false);
    assert.equal(pop.querySelector(".title").textContent, "beta に渡した脇のバグ");
    assert.equal(pop.querySelector(".head .ph").textContent, "agents-daemon");
    assert.deepEqual([...pop.querySelectorAll(".head .chips .chip")].map((c) => c.textContent), ["handed"]);
    // 渡した後のメモに Task / Issue / Discard の動詞は出さない。
    assert.equal(pop.querySelectorAll(".acts .act").length, 0);
    assert.deepEqual([...pop.querySelectorAll(".kv dt")].map((d) => d.textContent), ["To", "From"]);
    const to = pop.querySelector(".kv dd .chip.link");
    assert.equal(to.textContent, "beta");
    assert.equal(to.getAttribute("role"), "button");
    await snapshot("graph-popup-memo-handed");
    to.click();
    assert.equal(q("#pop .title").textContent, "画面を描く");
  } finally {
    escape();
  }
});

test("単体ビューのセッション名: session_node があれば押すとそのノードへ移り、無ければ押せない chip で出す (#506)", async () => {
  // sessionChip は見出しの chip のうちセッション名のもの。
  const sessionChip = (name) => [...q("#pop").querySelectorAll(".head .chips .chip")].find((c) => c.textContent === name);
  try {
    q('.node[data-key="task:alpha/4"]').click();
    const link = sessionChip("alpha");
    assert.equal(link.getAttribute("class"), "chip link");
    assert.equal(link.getAttribute("role"), "button");
    await snapshot("graph-popup-session-link");
    link.click();
    assert.equal(q("#pop .title").textContent, "API を実装する");

    // 移り先がこのノード自身なら押せない chip で出す。
    const self = sessionChip("alpha");
    assert.equal(self.getAttribute("class"), "chip");
    assert.equal(self.getAttribute("role"), null);

    // キーボードでも移れる。
    q('.node[data-key="task:beta/2"]').click();
    sessionChip("beta").dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    assert.equal(q("#pop .title").textContent, "画面を描く");

    // セッションのノードは移り先を持たない。
    q('.node[data-key="sid:zeta"]').click();
    assert.equal(sessionChip("zeta").getAttribute("class"), "chip");
  } finally {
    escape();
  }
});

test("単体ビューの種類の行: 生きているセッションの pane を Rex で開くボタンを置く (#375)", async () => {
  // chip の行は題と chip の数で折り返す位置が変わるので、題の上の種類の行 (Task · 1、Session) の語の直後に置く。
  const paneButton = () => q('#pop .head .ph button.icon[aria-label="Show pane in Rex"]');
  const ran = [];
  let failure = "";
  const byName = window.wails.Call.ByName;
  window.wails.Call.ByName = async (name, ...args) => {
    if (name !== "main.Daemon.Run") return byName(name, ...args);
    ran.push([args[0], JSON.parse(args[1])]);
    if (failure !== "") throw new Error(failure);
    return "{}";
  };
  try {
    // 打ちかけの指示と開いている動詞を残したまま、pane へ行ける。
    q('.node[data-key="task:beta/1"]').click();
    verb("Tell").click();
    const draft = q("#pop textarea");
    draft.value = "打ちかけの指示";
    draft.dispatchEvent(new Event("input", { bubbles: true }));
    assert.equal(paneButton().querySelectorAll('svg[viewBox="0 0 16 16"]').length, 1);
    assert.equal(q("#pop .head .ph").firstChild.textContent, "Task · 1");
    assert.equal(q("#pop .head .ph").children[0], paneButton());
    assert.equal(count("#pop .head .chips button.icon"), 0);
    await snapshot("graph-popup-show-pane");
    paneButton().click();
    await flush();
    assert.deepEqual(ran, [["focus", { to_session: "sid-beta", session_id: "app" }]]);
    assert.equal(q("#pop textarea").value, "打ちかけの指示");
    assert.equal(verb("Tell").getAttribute("aria-pressed"), "true");

    // 表示させられなかった理由は footer に出す。
    failure = "操作を Rex.app が断った (Rex.app の Settings で Remote Control を有効にする)";
    paneButton().click();
    await flush();
    assert.ok(q("#foot-text").textContent.includes(failure), q("#foot-text").textContent);
    assert.equal(q("#pop textarea").value, "打ちかけの指示");

    // 終了したセッションと、作ったセッションの辺が無い参照のノードには開く pane が無いので置かない。
    for (const key of ["sid:gamma", "pr:usadamasa/agents-daemon#254"]) {
      q(`.node[data-key="${key}"]`).click();
      assert.equal(paneButton(), null, key);
    }

    // PR を作ったセッション (sid: から出た辺の before) が生きていれば、参照のノードからそのセッションの pane を開く。
    escape();
    const made = JSON.parse(fixtureDeps);
    const pr = "pr:usadamasa/agents-daemon#254";
    const link = { before: "task:beta/1", after: pr, kind: "edge", edge: { id: "edge-made", before: { ref: "sid:sid-beta", cwd: "/repo/agents-daemon", repo: "/repo/agents-daemon" }, after: { ref: pr, cwd: "/repo/agents-daemon", repo: "/repo/agents-daemon" }, note: "PR #254" } };
    made.graph.links.push(link);
    await loadDeps(JSON.stringify(made));
    q(`.node[data-key="${pr}"]`).click();
    ran.length = 0;
    failure = "";
    paneButton().click();
    await flush();
    assert.deepEqual(ran, [["focus", { to_session: "sid-beta", session_id: "app" }]]);
  } finally {
    await loadDeps(fixtureDeps);
    window.wails.Call.ByName = byName;
    escape();
  }
});

test("渡したメモ (issue:): パーキングロットの置いた repo の節に Handed で出し、To の chip で issue のページを開く (#774)", () => {
  try {
    const row = q('.mrow[data-memo="handed-issue"]');
    assert.equal(row.querySelector(".s").textContent, "→ usadamasa/agents-daemon#774");
    row.click();
    const pop = q("#pop");
    assert.equal(pop.querySelector(".title").textContent, "issue に起票した脇のバグ");
    assert.deepEqual([...pop.querySelectorAll(".head .chips .chip")].map((c) => c.textContent), ["handed"]);
    const to = pop.querySelector(".kv dd .chip.link");
    assert.equal(to.textContent, "usadamasa/agents-daemon#774");
    opened.length = 0;
    to.click();
    assert.deepEqual(opened, ["https://github.com/usadamasa/agents-daemon/issues/774"]);
    // 開いても単体ビューはそのまま残る。
    assert.equal(q("#pop .title").textContent, "issue に起票した脇のバグ");
  } finally {
    escape();
  }
});

test("渡したメモ (repo:): パーキングロットの宛先の repo の節に Handed で出し、To の chip で宛先の repo に絞る (#292)", async () => {
  const filter = q("#repo-filter");
  const choose = (repo) => {
    filter.value = repo;
    filter.dispatchEvent(new Event("change"));
  };
  try {
    // open のメモの一覧はそのまま。宛先が repo か issue のメモだけを下の Handed の節に並べる。
    assert.deepEqual([...q("#park-list").querySelectorAll(".mrow:not(.handed)")].map((r) => r.dataset.memo), ["memo-2", "memo-1"]);
    assert.equal(q("#park-list .ph").textContent, "Handed");
    assert.deepEqual([...q("#park-list").querySelectorAll(".mrow.handed")].map((r) => r.dataset.memo), ["handed-repo", "handed-issue"]);
    // 宛先の repo で絞ると open の無い repo でも Handed の節は残り、置いた repo で絞ると repo へ渡したメモは出ない
    // (issue に起票したメモは置いた repo に残る)。
    choose("/repo/agents-daemon");
    assert.deepEqual([...q("#park-list").querySelectorAll(".mrow.handed")].map((r) => r.dataset.memo), ["handed-issue"]);
    choose("/repo/other");
    assert.equal(q("#park-list .none").textContent, "No open memos in this repo");
    assert.deepEqual([...q("#park-list").querySelectorAll(".mrow.handed")].map((r) => r.dataset.memo), ["handed-repo"]);

    choose("");
    q('.mrow[data-memo="handed-repo"]').click();
    const pop = q("#pop");
    assert.equal(pop.querySelector(".title").textContent, "other の README を直す");
    const to = pop.querySelector(".kv dd .chip.link");
    assert.equal(to.textContent, "other");
    to.click();
    assert.equal(filter.value, "/repo/other");
    assert.equal(q("#pop .title").textContent, "other の README を直す");
    await snapshot("park-handed");
  } finally {
    escape();
    choose("");
  }
});

test("メモの一覧: 選んだ行は左の線を持たない", () => {
  assert.doesNotMatch(css, /^\.mrow\.sel \{[^}]*box-shadow/m);
});

test("色は Primer のライトの値を使い、ダークの切り替えを持たない", () => {
  assert.match(css, /--ink: #1f2328;/);
  assert.match(css, /--green: #1f883d;/);
  assert.match(css, /--blue: #0969da;/);
  assert.doesNotMatch(css, /prefers-color-scheme/);
  // :root の外に色を直書きしない (白と透明は除く)。
  const body = css.slice(css.indexOf("}", css.indexOf(":root")) + 1).replace(/url\([^)]*\)/g, "");
  assert.deepEqual(body.match(/#[0-9a-f]{6}\b/gi) ?? [], []);
});
