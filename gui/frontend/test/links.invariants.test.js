import { test } from "node:test";
import assert from "node:assert/strict";
import { edgeNoteKind, edgeNoteRepo, segments, textNoteKind, textNoteRepo } from "../src/links.js";
import { SEEDS, forSeeds } from "./random.js";

const GITHUB = ["a/b", "c/d"];
const NUMBERS = [1, 2, 3];
const repos = [
  { repo: "/repo/ab", github_repo: "a/b" },
  { repo: "/repo/cd", github_repo: "c/d" },
];

// bareLinks は segments の結果のうち #N だけのリンクを、文の中の順に返す。
const bareLinks = (segs) => segs.filter((s) => s.target !== undefined && /^#\d+$/.test(s.text));

const url = (repo, kind, n) => `https://github.com/${repo}/${kind === "pr" ? "pull" : "issues"}/${n}`;

// 辺の note の #N のリンクは、番号の合う端点の参照がどれも pr: なら pull、それ以外は issues を指し、
// 番号の合う端点が 1 つならその参照の repo を指す (#709、#750)。
test("辺の note: #N のリンク先の種類は、番号と repo の合う端点の参照の種類と一致する (#709)", () => {
  forSeeds(SEEDS, (r) => {
    const endpoint = () => {
      const repo = r.pick(repos).repo;
      const kind = r.pick(["pr", "issue", "sid", "task"]);
      if (kind === "sid") return { ref: "sid:s1", cwd: repo, repo, kind };
      if (kind === "task") return { ref: "task:s1/1", cwd: repo, repo, kind };
      const github = r.pick(GITHUB);
      const n = r.pick(NUMBERS);
      return { ref: `${kind}:${github}#${n}`, cwd: repo, repo, kind, github, n };
    };
    const edge = { before: endpoint(), after: endpoint() };
    const n = r.pick(NUMBERS);
    // app.js の nodeRow が辺の note に渡す ctx。
    const ctx = { githubRepo: (k) => edgeNoteRepo(edge, repos, k), githubKind: (k, repo) => edgeNoteKind(edge, repo, k) };
    const got = bareLinks(segments(`#${n} を見る`, ctx));
    const input = JSON.stringify({ edge, n, got });
    if (got.length === 0) return;
    assert.equal(got.length, 1, input);
    const target = got[0].target;
    const m = /^https:\/\/github\.com\/([^/]+\/[^/]+)\/(pull|issues)\/(\d+)$/.exec(target);
    assert.ok(m, input);
    assert.equal(Number(m[3]), n, input);
    const matched = [edge.before, edge.after].filter((e) => e.n === n);
    if (matched.length === 1) assert.equal(m[1], matched[0].github, input);
    const same = matched.filter((e) => e.github === m[1]);
    const pull = same.length > 0 && same.every((e) => e.kind === "pr");
    assert.equal(m[2], pull ? "pull" : "issues", input);
  });
});

// 文の #N は、同じ文に番号の合う pr: / issue: の参照があればその repo と種類でリンクし (repo が 2 つに割れたら
// リンクにしない)、無ければ fallback の repo の issues へリンクする。接頭辞の無い owner/repo#N と URL の中の参照は
// 数えない (#562、#583、#752)。
test("文: #N のリンクの repo と種類は、同じ文の番号の合う参照と一致し、無ければ fallback の repo になる (#562、#752)", () => {
  const fallback = "o/r";
  forSeeds(SEEDS, (r) => {
    const tokens = Array.from({ length: r.int(1, 7) }, () => {
      const repo = r.pick(GITHUB);
      const n = r.pick(NUMBERS);
      switch (r.pick(["pr", "issue", "bare", "bare", "plain", "url", "word"])) {
        case "pr":
          return { text: `pr:${repo}#${n}`, ref: { kind: "pr", repo, n } };
        case "issue":
          return { text: `issue:${repo}#${n}`, ref: { kind: "issue", repo, n } };
        case "bare":
          return { text: `#${n}`, bare: n };
        case "plain":
          return { text: `${repo}#${n}` };
        case "url":
          return { text: `https://x.example/pr:${repo}#${n}` };
        default:
          return { text: "見る" };
      }
    });
    const text = tokens.map((t) => t.text).join(" と ");
    // app.js の linkContext が渡す ctx。
    const ctx = { githubRepo: (k) => textNoteRepo(text, k, fallback), githubKind: (k, repo) => textNoteKind(text, repo, k) };
    const want = tokens
      .filter((t) => t.bare !== undefined)
      .flatMap((t) => {
        const refs = tokens.filter((u) => u.ref?.n === t.bare).map((u) => u.ref);
        if (refs.length === 0) return [url(fallback, "issue", t.bare)];
        const repoSet = new Set(refs.map((x) => x.repo));
        if (repoSet.size > 1) return [];
        const kinds = new Set(refs.map((x) => x.kind));
        return [url(refs[0].repo, kinds.size === 1 ? [...kinds][0] : "issue", t.bare)];
      });
    const got = bareLinks(segments(text, ctx)).map((s) => s.target);
    assert.deepEqual(got, want, text);
  });
});

// GitHub の owner/repo は大文字小文字を区別しない。recase は表記だけを変えた同じ repo、lower は比べるための表記。
const recase = (r, repo) => [...repo].map((c) => (r.bool() ? c.toUpperCase() : c)).join("");
const lower = (segs) => bareLinks(segs).map((s) => s.target.toLowerCase());

test("辺の note: 端点と repos の owner/repo の大文字小文字を変えても、#N のリンク先は変わらない", () => {
  forSeeds(SEEDS, (r) => {
    const ends = [0, 1].map(() => ({ kind: r.pick(["pr", "issue", "sid"]), github: r.pick(GITHUB), n: r.pick(NUMBERS), repo: r.pick(repos).repo }));
    const n = r.pick(NUMBERS);
    const links = (spell) => {
      const [before, after] = ends.map((e) => ({ ref: e.kind === "sid" ? "sid:s1" : `${e.kind}:${spell(e.github)}#${e.n}`, repo: e.repo }));
      const edge = { before, after };
      const rs = repos.map((x) => ({ ...x, github_repo: spell(x.github_repo) }));
      return lower(segments(`#${n}`, { githubRepo: (k) => edgeNoteRepo(edge, rs, k), githubKind: (k, repo) => edgeNoteKind(edge, repo, k) }));
    };
    assert.deepEqual(links((repo) => recase(r, repo)), links((repo) => repo), JSON.stringify({ ends, n }));
  });
});

test("文: 参照の owner/repo の大文字小文字を変えても、#N のリンク先は変わらない", () => {
  forSeeds(SEEDS, (r) => {
    const refs = Array.from({ length: r.int(1, 4) }, () => ({ kind: r.pick(["pr", "issue"]), repo: r.pick(GITHUB), n: r.pick(NUMBERS) }));
    const n = r.pick(NUMBERS);
    const links = (spell) => {
      const text = [...refs.map((x) => `${x.kind}:${spell(x.repo)}#${x.n}`), `#${n}`].join(" と ");
      return lower(segments(text, { githubRepo: (k) => textNoteRepo(text, k, "o/r"), githubKind: (k, repo) => textNoteKind(text, repo, k) }));
    };
    assert.deepEqual(links((repo) => recase(r, repo)), links((repo) => repo), JSON.stringify({ refs, n }));
  });
});

// PIECES は segments に渡す本文の部品。リンクになる形、なりかけの形、区切りの記号、日本語を混ぜる。
const PIECES = ["https://", "http://", "x.example", "/", "//", "a", "b.go", ":12", ".", "..", "~", "#", "#7", "o/r", "pr:", "issue:", "(", ")", "[", "]", "{", "}", ",", " ", "\n", "見る", "@", "+", "-", "_", "'", '"', "<", ">", "`", "&", "?", "!", ";", ":", "0", "123"];

const BASE = "/repo/base";

// randomText は PIECES をつないだ本文と、segments に渡す ctx。
function randomText(r) {
  const text = Array.from({ length: r.int(0, 24) }, () => r.pick(PIECES)).join("");
  const ctx = { githubRepo: () => (r.bool() ? "o/r" : undefined), githubKind: () => r.pick(["pr", "issue", undefined]), base: r.bool() ? BASE : undefined };
  return { text, ctx, input: JSON.stringify({ text, base: ctx.base }) };
}

// segments の片をつなぐと元の本文に戻り、どの片も空でない。リンクの target は http(s):// で始まるか、/ で始まる
// (絶対パスか base に結んだ相対パス)。どの本文でも返る (無限に回らない)。片が欠けたり重なったりすると本文の文字が
// 消えるか二重に出る。
test("segments: 任意の本文で、片をつなぐと元に戻り、リンク先は http(s) か / で始まる", () => {
  forSeeds(SEEDS * 10, (r) => {
    const { text, ctx, input } = randomText(r);
    const segs = segments(text, ctx);
    assert.equal(segs.map((s) => s.text).join(""), text, input);
    for (const s of segs) {
      assert.ok(s.text.length > 0, `空の片 ${input}`);
      if (s.target === undefined) continue;
      assert.ok(/^https?:\/\//.test(s.target) || s.target.startsWith("/"), `target ${JSON.stringify(s.target)} ${input}`);
      if (s.target.startsWith("/") && !s.target.startsWith(`${BASE}/`)) assert.ok(s.text.startsWith(s.target), `絶対パスが本文に無い ${JSON.stringify(s)} ${input}`);
    }
  });
});

// http(s) のリンク先は、URL として読めて host を持つ。読めない URL はリンクに見えても開けない。
test("segments: 任意の本文で、http(s) のリンク先は host を持つ URL として読める", () => {
  forSeeds(SEEDS * 10, (r) => {
    const { text, ctx, input } = randomText(r);
    for (const s of segments(text, ctx)) {
      if (!/^https?:/.test(s.target ?? "")) continue;
      let host = "";
      try {
        host = new URL(s.target).host;
      } catch {
        // 読めなければ host は空のまま。
      }
      assert.notEqual(host, "", `target ${JSON.stringify(s.target)} ${input}`);
    }
  });
});
