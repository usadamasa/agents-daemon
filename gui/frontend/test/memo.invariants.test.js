import { test } from "node:test";
import assert from "node:assert/strict";
import { isStale, stamp } from "../src/memo.js";
import { SEEDS, forSeeds } from "./random.js";

const DAY_NS = 24n * 60n * 60n * 1_000_000_000n;
const two = (n) => String(n).padStart(2, "0");

// rfc3339 は epoch からの ns を、offset (分) の時刻帯で、小数 digits 桁の RFC 3339 の文字列にする。ns は digits 桁で
// 割り切れる値を渡す。
function rfc3339(ns, offsetMin, digits) {
  const local = ns + BigInt(offsetMin) * 60_000_000_000n;
  const sec = local / 1_000_000_000n;
  const frac = local % 1_000_000_000n;
  const d = new Date(Number(sec) * 1000);
  const date = `${d.getUTCFullYear()}-${two(d.getUTCMonth() + 1)}-${two(d.getUTCDate())}T${two(d.getUTCHours())}:${two(d.getUTCMinutes())}:${two(d.getUTCSeconds())}`;
  const fraction = digits > 0 ? `.${String(frac).padStart(9, "0").slice(0, digits)}` : "";
  const abs = Math.abs(offsetMin);
  const zone = offsetMin === 0 && digits % 2 === 0 ? "Z" : `${offsetMin < 0 ? "-" : "+"}${two(Math.floor(abs / 60))}:${two(abs % 60)}`;
  return `${date}${fraction}${zone}`;
}

// randomTime は ns の時刻を digits 桁の精度に丸めたものと、その文字列。
function randomTime(r, ns) {
  const digits = r.int(0, 9);
  const unit = 10n ** BigInt(9 - digits);
  const at = ns - (((ns % unit) + unit) % unit);
  const offsetMin = r.pick([0, 540, -300, 330, -720, 840, r.int(-14 * 60, 14 * 60)]);
  return { ns: at, text: rfc3339(at, offsetMin, digits) };
}

// isStale は、Go の park discard (internal/parking の DiscardBefore) と同じ境界で古さを判定する。Go は sources の最大の
// at が now - days*24h より前のメモを捨てる。時刻は ns の精度、now は Date.now() と同じ ms の整数。sources は deps が
// 新しい順に並べて渡す。境界がずれると、アプリが「古い」と数えたメモを discard が捨てない (逆も)。
test("isStale: Go の park discard と同じ境界で古さを判定する", () => {
  forSeeds(SEEDS * 10, (r) => {
    const now = r.int(1_000_000_000_000, 4_000_000_000_000);
    const nowNs = BigInt(now) * 1_000_000n;
    const days = r.int(1, 60);
    const cutoff = nowNs - BigInt(days) * DAY_NS;
    const near = () => cutoff + BigInt(r.pick([0, 1, -1, 999_999, -999_999, 1_000_000, -1_000_000, 1_000_001, -1_000_001, r.int(-1e9, 1e9)]));
    const sources = Array.from({ length: r.int(1, 3) }, () => randomTime(r, r.bool(0.7) ? near() : cutoff + BigInt(r.int(-60, 60)) * DAY_NS / 7n));
    sources.sort((a, b) => (a.ns > b.ns ? -1 : a.ns < b.ns ? 1 : 0));
    const last = sources.reduce((m, s) => (s.ns > m ? s.ns : m), sources[0].ns);
    const want = last < cutoff;
    const memo = { sources: sources.map((s) => ({ at: s.text })) };
    assert.equal(isStale(memo, now, days), want, JSON.stringify({ now, days, sources: sources.map((s) => s.text), cutoffMs: Number(cutoff / 1_000_000n) }));
  });
});

const JST = new Intl.DateTimeFormat("en-US", { timeZone: "Asia/Tokyo", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" });

// stamp は RFC 3339 の時刻を、文字列の offset に依らず JST の「MM/DD HH:MM」にする。読めない文字列はそのまま返す。
// 参照は Intl の Asia/Tokyo の書式。offset を読み違えると、メモの時刻が時差の分ずれて出る。
test("stamp: 任意の offset の RFC 3339 の時刻を、Intl の Asia/Tokyo と同じ MM/DD HH:MM にする", () => {
  forSeeds(SEEDS * 10, (r) => {
    const ms = r.int(0, 4_102_444_800_000);
    const { text } = randomTime(r, BigInt(ms) * 1_000_000n + BigInt(r.int(0, 999_999)));
    const parts = Object.fromEntries(JST.formatToParts(new Date(Date.parse(text))).map((p) => [p.type, p.value]));
    assert.equal(stamp(text), `${parts.month}/${parts.day} ${parts.hour}:${parts.minute}`, text);
    const broken = r.pick(["", "not a time", text.slice(0, r.int(0, 9)), `${text}x`]);
    if (Number.isNaN(Date.parse(broken))) assert.equal(stamp(broken), broken);
  });
});
