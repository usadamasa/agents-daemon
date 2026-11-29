import { test } from "node:test";
import assert from "node:assert/strict";
import { adopt, askUnlink, discardStale, dismissAll, dismissOne, handOff, handOffTask, instruct, rename, setStatus, showPane, start, toParking } from "../src/actions.js";

const memo = { id: "m1", kind: "aside", origin: "placed", title: "T", sources: [] };
const spawnTo = { route: "spawn", repo: "/r/a", title: "a" };
const peerTo = { route: "peer", session_id: "s2", session: "fix-lint", subject: "" };
const task = { key: "task:s1/3", kind: "task", task_id: "3", title: "lint を直す", description: "閾値を見直す", session: "deps-app", session_id: "s1", live: true, state: "pending", memos: [] };

// fakeIO は park と run の呼び出しを記録し、答えを順に返す。
function fakeIO({ park = [], run = [] }) {
  const calls = [];
  return {
    calls,
    park: async (command, req) => {
      calls.push([command, req]);
      return park.shift() ?? "";
    },
    run: async (command, req) => {
      calls.push([command, req]);
      return run.shift() ?? { stdout: "{}" };
    },
  };
}

function json(result) {
  return { stdout: JSON.stringify(result) };
}

const toldOK = json({ pane_id: "p1" });

test("handOff は park hand を 1 回呼び、宛先と補足と操作主体を渡す", async () => {
  const io = fakeIO({ run: [json({ delivered: true, status: "handed", to: "s2", pane_id: "p1" })] });
  const res = await handOff(memo, peerTo, "issue", "急ぎ", io);
  assert.deepEqual(io.calls, [["park hand", { id: "m1", intent: "issue", note: "急ぎ", to_session: "s2", session_id: "app" }]]);
  assert.deepEqual(res, { ok: true, message: "Sent to fix-lint and handed off the memo" });
});

test("handOff は新しいセッションへは to_repo で渡す", async () => {
  const io = fakeIO({ run: [json({ delivered: true, status: "handed", to: "s9", pane_id: "p1" })] });
  const res = await handOff(memo, spawnTo, "task", "", io);
  assert.equal(io.calls[0][1].to_repo, "/r/a");
  assert.deepEqual(res, { ok: true, message: "Started a new session in a and handed off the memo" });
});

test("handOff は届かず open に戻ったことを文面にする", async () => {
  const io = fakeIO({ run: [json({ delivered: false, status: "open", to: "s2", reason: "prompt が開いている" })] });
  const res = await handOff(memo, peerTo, "task", "", io);
  assert.deepEqual(res, { ok: false, message: "Could not send to fix-lint: prompt が開いている. The memo is open again" });
});

test("handOff は claude が前景にならなかったメモが handed のまま残ることを文面にする", async () => {
  const io = fakeIO({ run: [json({ delivered: false, status: "handed", to: "s9", pane_id: "p1", reason: "待ち切れた" })] });
  const res = await handOff(memo, spawnTo, "task", "", io);
  assert.equal(res.ok, false);
  assert.ok(res.message.startsWith("Created a new rex session in a, but"));
  assert.ok(res.message.includes("stays handed"));
});

test("handOff は文面を打った後に止まったメモを open に戻す案内にしない", async () => {
  const io = fakeIO({ run: [json({ delivered: false, status: "handed", to: "s2", pane_id: "p1", reason: "Enter を送れない" })] });
  const res = await handOff(memo, peerTo, "task", "", io);
  assert.equal(res.ok, false);
  assert.ok(res.message.startsWith("Typed into fix-lint's input but could not send: Enter を送れない"));
  assert.ok(res.message.includes("stays handed"));
  assert.ok(!res.message.includes("restore with"), "戻すと、入力欄に残った文面と合わせて同じメモが 2 回届く");
});

test("handOff は取れなかった (exit 1) ときに理由を返す", async () => {
  const io = fakeIO({ run: [{ failure: "メモを取れない (ほかが先に渡したか、捨てたかもしれない): status は handed" }] });
  const res = await handOff(memo, peerTo, "task", "", io);
  assert.equal(res.ok, false);
  assert.ok(res.message.startsWith("Could not hand off the memo: メモを取れない"));
});

test("showPane はノードのセッションを focus に渡し、失敗の理由を返す (成功なら空)", async () => {
  const io = fakeIO({ run: [json({ pane_id: "p1", rex_session_id: "session:s", window_id: "window:w" }), { failure: "操作を Rex.app が断った" }] });
  assert.equal(await showPane(task, io), "");
  assert.deepEqual(io.calls[0], ["focus", { to_session: "s1", session_id: "app" }]);
  assert.equal(await showPane(task, io), "Could not show deps-app in Rex: 操作を Rex.app が断った");
});

test("instruct は出どころとタスクを前置きして tell に渡し、拒まれたら理由を返す", async () => {
  const io = fakeIO({ run: [toldOK, { failure: "入力欄に打ちかけの文がある" }] });
  const res = await instruct(task, "先にテストを書いて", io);
  assert.deepEqual(io.calls[0], ["tell", { to_session: "s1", text: "依存図のアプリ (agent-tasks) から利用者が送った指示です。\n対象: タスク #3「lint を直す」\n指示: 先にテストを書いて", session_id: "app" }]);
  assert.deepEqual(res, { ok: true, message: "deps-app: typed into the input" });
  const refused = await instruct(task, "もう一度", io);
  assert.deepEqual(refused, { ok: false, message: "Could not send to deps-app: 入力欄に打ちかけの文がある" });
});

test("askUnlink は待っている側のセッションへ解消を頼む", async () => {
  const io = fakeIO({ run: [toldOK] });
  const before = { ...task, key: "task:s1/2", task_id: "2", title: "準備" };
  await askUnlink(before, task, io);
  assert.equal(io.calls[0][1].to_session, "s1");
  assert.ok(io.calls[0][1].text.startsWith("タスク #3「lint を直す」が #2「準備」の完了待ち"));
});

test("start と setStatus は持ち主へ TaskUpdate を頼む", async () => {
  const io = fakeIO({ run: [toldOK, toldOK] });
  const started = await start(task, "急ぎ", io);
  assert.ok(io.calls[0][1].text.includes("in_progress にしてから"));
  assert.ok(io.calls[0][1].text.endsWith("利用者からの補足: 急ぎ"));
  assert.equal(started.message, "deps-app: asked to start");
  const done = await setStatus(task, "completed", io);
  assert.ok(io.calls[1][1].text.includes("completed にしてください"));
  assert.equal(done.message, "deps-app: asked to set completed");
});

test("handOffTask は相手へ送れたら持ち主にタスクを消すよう頼む", async () => {
  const io = fakeIO({ run: [toldOK, toldOK] });
  const res = await handOffTask(task, peerTo, "", io);
  assert.equal(io.calls[0][1].to_session, "s2");
  assert.ok(io.calls[0][1].text.startsWith("deps-app (session ID s1) からタスク「lint を直す」を渡します。"));
  assert.ok(io.calls[0][1].text.includes("詳細: 閾値を見直す"));
  assert.equal(io.calls[1][1].to_session, "s1");
  assert.ok(io.calls[1][1].text.includes("fix-lint へ渡しました"));
  assert.deepEqual(res, { ok: true, message: "Handed off to fix-lint; asked deps-app to delete the task" });
});

test("handOffTask は相手へ送れなければ持ち主に頼まない", async () => {
  const io = fakeIO({ run: [{ failure: "prompt が開いている" }] });
  const res = await handOffTask(task, peerTo, "", io);
  assert.equal(io.calls.length, 1);
  assert.deepEqual(res, { ok: false, message: "Could not send to fix-lint: prompt が開いている" });
});

test("handOffTask は新しいセッションを起こし、前景にならなければタスクを残す", async () => {
  const io = fakeIO({ run: [json({ session_id: "s9", pane_id: "p9", foreground: true }), toldOK] });
  const res = await handOffTask(task, spawnTo, "補足", io);
  assert.equal(io.calls[0][0], "spawn");
  assert.ok(io.calls[0][1].prompt.startsWith("このタスクを渡すため、a (/r/a) で新しいセッションとして起こしました。\n"));
  assert.ok(io.calls[0][1].prompt.endsWith("利用者からの補足: 補足"));
  assert.ok(res.ok && res.message.startsWith("Started a new session in a and handed off"));

  const io2 = fakeIO({ run: [json({ session_id: "s9", pane_id: "p9", foreground: false, detail: "待ち切れた" })] });
  const res2 = await handOffTask(task, spawnTo, "", io2);
  assert.equal(io2.calls.length, 1);
  assert.ok(!res2.ok && res2.message.includes("The task is kept"));
});

test("toParking は扱うメモが無ければ park tool で置くよう頼む", async () => {
  const io = fakeIO({ run: [toldOK] });
  const res = await toParking(task, io);
  assert.ok(io.calls[0][1].text.includes("park tool で"));
  assert.deepEqual(res, { ok: true, message: "Asked deps-app to park it as a memo" });
});

test("toParking は handed のメモを open に戻してから頼み、頼めなくてもメモは open のまま残す", async () => {
  const node = { ...task, memos: [{ id: "m1", title: "a", status: "handed" }, { id: "m2", title: "b", status: "discarded" }, { id: "m3", title: "c", status: "open" }] };
  const io = fakeIO({ run: [toldOK] });
  const res = await toParking(node, io);
  assert.deepEqual(io.calls[0], ["park set", { id: "m1", status: "open", from: "handed" }]);
  assert.ok(io.calls[1][1].text.includes("元のメモ (m1, m3) を"));
  assert.equal(res.message, "Reopened memo m1, m3; asked deps-app to delete the task");

  // 頼めなくてもメモは一覧に戻っているので取り直さない (#380)。押し直すとタスクを消す依頼だけが送り直される。
  const io2 = fakeIO({ run: [{ failure: "上限の画面" }] });
  const res2 = await toParking(node, io2);
  assert.equal(io2.calls.length, 2);
  assert.deepEqual(res2, {
    ok: false,
    message: "Reopened memo m1, m3, but could not ask deps-app to delete the task: 上限の画面. Press Memo again to resend only the request",
  });

  const reopened = { ...node, memos: [{ id: "m1", title: "a", status: "open" }, { id: "m3", title: "c", status: "open" }] };
  const io3 = fakeIO({ run: [toldOK] });
  const res3 = await toParking(reopened, io3);
  assert.equal(io3.calls.length, 1);
  assert.ok(io3.calls[0][1].text.includes("元のメモ (m1, m3) を"));
  assert.ok(res3.ok);
});

test("toParking は扱うメモが無くて頼めなければ、そのまま理由を返す", async () => {
  const io = fakeIO({ run: [{ failure: "上限の画面" }] });
  const res = await toParking(task, io);
  assert.deepEqual(res, { ok: false, message: "Could not send to deps-app: 上限の画面" });
});

test("dismissAll は 1 つが外せなくても残りを続け、数と最初の理由を返す", async () => {
  const io = fakeIO({ park: ["", "まだ生きている", ""] });
  const message = await dismissAll([{ key: "a" }, { key: "b" }, { key: "c" }], io);
  assert.equal(io.calls.length, 3);
  assert.equal(message, "Dismissed 2 tasks and work of ended sessions (1 failed: まだ生きている)");
});

test("dismissOne と adopt は作業のノード (sid:) も key をそのまま渡し、呼び名を作業にする", async () => {
  const work = { key: "sid:s9", kind: "session", title: "README を直す", session_id: "s9", live: false, state: "exited" };
  let io = fakeIO({});
  assert.equal(await dismissOne(work, io), 'Dismissed work "README を直す"');
  assert.deepEqual(io.calls, [["task dismiss", { ref: "sid:s9" }]]);
  io = fakeIO({});
  assert.equal(await adopt(work, io), 'Moved work "README を直す" to parking');
  assert.deepEqual(io.calls, [["park adopt", { ref: "sid:s9" }]]);
});

test("dismissOne は辺の端点だけの置き場のカードをセッションと呼ぶ", async () => {
  const placeholder = { key: "sid:s9", kind: "ref", title: "deps-app", session_id: "s9", live: false, state: "exited" };
  const io = fakeIO({});
  assert.equal(await dismissOne(placeholder, io), 'Dismissed session "deps-app"');
  assert.deepEqual(io.calls, [["task dismiss", { ref: "sid:s9" }]]);
});

test("rename は work set に session_id と題を渡す", async () => {
  const work = { key: "sid:s9", kind: "session", title: "推定の題", session_id: "s9", origin: "inferred" };
  let io = fakeIO({});
  assert.equal(await rename(work, "人の題", io), 'Renamed to "人の題"');
  assert.deepEqual(io.calls, [["work set", { session_id: "s9", subject: "人の題" }]]);
  io = fakeIO({ run: [{ failure: "記録が無い" }] });
  assert.equal(await rename(work, "人の題", io), "Could not rename: 記録が無い");
});

test("discardStale は捨てた数を返す", async () => {
  const io = fakeIO({ run: [{ stdout: "[{}, {}, {}]" }] });
  const message = await discardStale(14, io);
  assert.equal(io.calls[0][1].days, 14);
  assert.ok(message.startsWith("Discarded 3 memos older than 14 days"));
});
