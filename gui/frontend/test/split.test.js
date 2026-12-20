import { test } from "node:test";
import assert from "node:assert/strict";
import { DEFAULT_SHARE, parkShare, savedShare } from "../src/split.js";

test("parkShare は px の高さを、左の列の高さに対する割合にする", () => {
  assert.equal(parkShare(400, 800, 40), 0.5);
});

test("parkShare はメモの一覧と依存図のどちらも 160px より低くしない", () => {
  assert.equal(parkShare(10, 800, 40), 160 / 800);
  assert.equal(parkShare(790, 800, 40), (800 - 40 - 160) / 800);
});

test("parkShare は両方に 160px を取れない窓では、メモの一覧を 160px にする", () => {
  assert.equal(parkShare(300, 320, 40), 160 / 320);
});

test("savedShare は 0 と 1 の間の数だけを戻し、それ以外は既定の割合にする", () => {
  assert.equal(savedShare(0.55), 0.55);
  for (const v of [0, 1, -0.2, 3, NaN, null, undefined, "0.5", {}]) assert.equal(savedShare(v), DEFAULT_SHARE, String(v));
});
