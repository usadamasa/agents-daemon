import { test } from "node:test";
import assert from "node:assert/strict";
import { MIN_PANE, parkShare, savedShare } from "../src/split.js";
import { SEEDS, forSeeds } from "./random.js";

// 両方に MIN_PANE を取れる窓では、どこまで引いてもメモの一覧と依存図が MIN_PANE 以上残り、範囲の内の高さは
// そのまま割合になる。割合は切り替えの受け渡し (JSON) を往復しても変わらない。
test("parkShare: どの高さを渡しても両方の領域が MIN_PANE 以上残り、割合は受け渡しで変わらない", () => {
  forSeeds(SEEDS * 10, (r) => {
    const legend = r.int(0, 120);
    const main = legend + 2 * MIN_PANE + r.int(0, 3000);
    const height = r.int(-500, main + 500);
    const share = parkShare(height, main, legend);
    const park = share * main;
    const input = JSON.stringify({ legend, main, height, share });
    assert.ok(park >= MIN_PANE - 1e-9, input);
    assert.ok(main - legend - park >= MIN_PANE - 1e-9, input);
    if (height >= MIN_PANE && main - legend - height >= MIN_PANE) assert.ok(Math.abs(park - height) < 1e-9, input);
    assert.equal(savedShare(JSON.parse(JSON.stringify(share))), share, input);
  });
});
