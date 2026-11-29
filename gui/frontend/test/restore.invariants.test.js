import { test } from "node:test";
import assert from "node:assert/strict";
import { apply, capture } from "../src/restore.js";
import { SEEDS, forSeeds } from "./random.js";

// randomValue は JSON で往復できる値。
function randomValue(r, depth = 0) {
  switch (r.pick(depth > 1 ? ["num", "str", "bool", "null"] : ["num", "str", "bool", "null", "arr", "obj"])) {
    case "num":
      return r.int(-1e6, 1e6) / r.pick([1, 10, 1000]);
    case "str":
      return r.pick(["", "a", "見る", "x\ny", '"q"']);
    case "bool":
      return r.bool();
    case "null":
      return null;
    case "arr":
      return Array.from({ length: r.int(0, 3) }, () => randomValue(r, depth + 1));
    default:
      return Object.fromEntries(Array.from({ length: r.int(0, 3) }, (_, i) => [`k${i}`, randomValue(r, depth + 1)]));
  }
}

// capture した値を JSON にして別のバージョンの views へ apply すると、両方にある鍵は capture した値へ戻る。
// 片方にしか無い鍵 (古い・新しいバージョンにしか無い項目) は飛ばし、set が投げる鍵があっても残りの鍵は戻る。
// 1 つの項目の失敗で残りが止まると、切り替えのたびに画面の状態が既定へ戻る。
test("capture と apply: JSON で渡した値は両方にある鍵へ戻り、知らない鍵と set の例外は残りを止めない", () => {
  forSeeds(SEEDS * 3, (r) => {
    const keys = Array.from({ length: r.int(0, 6) }, (_, i) => `v${i}`);
    const values = new Map(keys.map((k) => [k, randomValue(r)]));
    const old = Object.fromEntries(keys.map((k) => [k, { get: () => values.get(k), set: () => assert.fail("capture 側の set") }]));
    const saved = JSON.parse(JSON.stringify(capture(old)));
    if (r.bool()) saved[`gone${r.int(0, 9)}`] = randomValue(r);
    const got = new Map();
    const throwing = new Set();
    const newKeys = [...keys.filter(() => r.bool(0.8)), ...(r.bool() ? ["added"] : [])];
    const next = Object.fromEntries(
      r.shuffle(newKeys).map((k) => {
        const fails = r.bool(0.2);
        if (fails) throwing.add(k);
        return [
          k,
          {
            get: () => undefined,
            set: (v) => {
              if (fails) throw new Error(`set ${k}`);
              got.set(k, v);
            },
          },
        ];
      }),
    );
    const input = JSON.stringify({ values: [...values], newKeys, throwing: [...throwing], saved });
    assert.doesNotThrow(() => apply(next, saved), input);
    for (const k of newKeys) {
      if (throwing.has(k) || !values.has(k)) assert.ok(!got.has(k), `${k} を戻した ${input}`);
      else assert.deepEqual(got.get(k), values.get(k), `${k} が戻らない ${input}`);
    }
    for (const bad of [null, undefined, 1, "s", true]) assert.doesNotThrow(() => apply(next, bad));
  });
});
