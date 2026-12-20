// models/noterepo の NoteRepo.tla から作った入力と答えを、実物の edgeNoteRepo に解かせる。表が今のモデルと同じことは
// mention の model_test.go が確かめる。作り直すのは go run ./tools/conformance cases。
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { edgeNoteRepo } from "../src/links.js";

const GITHUB = { r1: "o/r1", r2: "o/r2", nolink: undefined };
const repos = [
  { repo: "/repo/r1", github_repo: GITHUB.r1 },
  { repo: "/repo/r2", github_repo: GITHUB.r2 },
];
const githubOf = (end) => repos.find((r) => r.repo === end.repo).github_repo;

function load(name) {
  const { fields, cases } = JSON.parse(readFileSync(new URL(`./fixtures/${name}`, import.meta.url), "utf8"));
  assert.ok(cases.length > 0, `${name} に入力が無い`);
  return cases.map((row) => ({ input: Object.fromEntries(fields.map((f, i) => [f, row[i]])), answer: row.at(-1) }));
}

// noteEnd はモデルの端点。参照は種類を kind にする。GitHub の owner/repo は大文字小文字を区別しないので、before の参照だけ
// 大文字で書き、同じ repo と数えることも見る。
function noteEnd(input, side, kind) {
  const repo = GITHUB[input[`${side}Ref`]];
  const ref = input[`${side}Kind`] === "ref" ? `${kind}:${side === "before" ? repo.toUpperCase() : repo}#${input[`${side}Num`]}` : "sid:s1";
  return { ref, repo: `/repo/${input[`${side}Home`]}` };
}

// diffs は rule の答えがモデルと違う入力。参照が pr: か issue: かはモデルに無く、答えを変えない。
function diffs(cases, rule) {
  const out = [];
  for (const { input, answer } of cases) {
    assert.ok(answer in GITHUB, `知らない答え ${answer}`);
    for (const [b, a] of [["pr", "pr"], ["pr", "issue"], ["issue", "pr"], ["issue", "issue"]]) {
      const edge = { before: noteEnd(input, "before", b), after: noteEnd(input, "after", a) };
      const got = rule(edge, repos, Number(input.n))?.toLowerCase();
      if (got !== GITHUB[answer]) out.push({ edge, n: input.n, got, want: GITHUB[answer] });
    }
  }
  return out;
}

test("edgeNoteRepo: モデルの答えどおりに補う", () => {
  const cases = load("NoteRepoGen.json");
  assert.deepEqual(diffs(cases, edgeNoteRepo), []);
  // 比べ方が甘いと、どの決め方も通る。NoteRepo の violated の cfg と同じ、辺の向きで選ぶ決め方を落とすことを確かめる。
  // mention の model_test.go にも同じ決め方がある。足すときは両方に足す。
  const own = (end) => /^(?:pr|issue):(.+)#/.exec(end.ref)?.[1] ?? githubOf(end);
  const matches = (end, n) => end.ref.endsWith(`#${n}`);
  const wrong = {
    after: (edge) => githubOf(edge.after),
    before: (edge) => own(edge.before),
    preferBefore: (edge, rs, n) => (matches(edge.before, n) && matches(edge.after, n) ? own(edge.before) : edgeNoteRepo(edge, rs, n)),
    fallbackBefore: (edge, rs, n) => (!matches(edge.before, n) && !matches(edge.after, n) ? own(edge.before) : edgeNoteRepo(edge, rs, n)),
  };
  for (const [name, rule] of Object.entries(wrong)) assert.notEqual(diffs(cases, rule).length, 0, name);
});
