import assert from "node:assert/strict";
import { test } from "node:test";
import { depth, missing, page, sections, status, summary, timeline } from "./map.mjs";

function issue(number, { blockedBy = [], labels = [], pullRequests = [], ...rest } = {}) {
  return {
    number, title: `Issue ${number}`, url: `https://example.test/${number}`, state: "OPEN", stateReason: null,
    bodyHTML: "<p>Parent: v1</p>\n<p>Intro</p>",
    labels: { nodes: labels.map((name) => ({ name })) },
    blockedBy: { nodes: blockedBy },
    closedByPullRequestsReferences: { nodes: pullRequests },
    closedAt: rest.state === "CLOSED" ? "2026-03-02T12:00:00Z" : null,
    author: { __typename: "User" }, parent: null, subIssues: { totalCount: 0 }, comments: { nodes: [] },
    ...rest,
  };
}

const done = issue(1, { state: "CLOSED", stateReason: "COMPLETED", labels: ["next"] });
const ready = issue(2, { blockedBy: [done], labels: ["next"] });
const waiting = issue(3, { blockedBy: [done, ready] });
const last = issue(4, { blockedBy: [waiting, ready] });
const undecided = issue(5, { labels: ["needs-info"] });
const dropped = issue(6, { state: "CLOSED", stateReason: "NOT_PLANNED" });

test("status follows the issue state, its label and its blockers", () => {
  assert.deepEqual([done, ready, waiting, undecided].map(status), ["done", "ready", "waiting", "decision"]);
});

test("depth is the longest chain of open blockers", () => {
  assert.deepEqual([ready, waiting, last].map((i) => depth(i, [done, ready, waiting, last])), [0, 1, 2]);
});

test("issues that block each other still end up on the map", () => {
  const one = issue(90);
  const two = issue(91, { blockedBy: [one] });
  one.blockedBy.nodes = [two];
  assert.deepEqual([one, two].map((i) => depth(i, [one, two])), [1, 1]);
  assert.match(page([one, two], "today"), /data-number="90"[^]*data-number="91"/);
});

test("finished issues run in the order they were closed, and within a day each comes after the ones it needed", () => {
  const closed = (number, closedAt, blockedBy = []) => issue(number, { state: "CLOSED", closedAt, blockedBy });
  const first = closed(80, "2026-03-01T12:00:00Z");
  const second = closed(81, "2026-03-02T10:00:00Z", [first]);
  const third = closed(82, "2026-03-02T11:00:00Z", [second]);
  const alone = closed(83, "2026-03-02T12:00:00Z");
  const rows = timeline([alone, third, second, first]).map((row) => row.map((i) => i.number));
  assert.deepEqual(rows, [[80], [81, 83], [82]]);
});

test("sections split a body at its headings and drop the parent link", () => {
  const found = sections('<p dir="auto">Parent: <a>v1</a></p>\n<p>Intro</p>\n<h2 dir="auto">Why</h2>\n<p>Because</p>');
  assert.deepEqual([...found], [["", "<p>Intro</p>"], ["Why", "<p>Because</p>"]]);
});

test("a pull request summary skips the closing line and tables, and falls back to the first section", () => {
  const closes = '<p dir="auto"><span class="issue-keyword x">Closes</span> <a>#1</a></p>';
  assert.equal(summary({ bodyHTML: `${closes}<p>Adds it.</p><table><tr><td>1</td></tr></table><h2>Evidence</h2><p>x</p>` }), "<p>Adds it.</p>");
  assert.equal(summary({ bodyHTML: `${closes}<h2>Summary</h2><p>Adds it.</p>` }), "<p>Adds it.</p>");
});

test("missing names the sections an issue lacks, and Problem counts as Why", () => {
  assert.deepEqual(missing(issue(7)), ["Why", "Constraints"]);
  assert.deepEqual(missing(issue(8, { bodyHTML: "<h2>Problem</h2><p>x</p><h2>Constraints</h2><p>y</p>" })), []);
});

test("the page groups every issue by goal, and closes a finished goal", () => {
  const goal = (number, title, state) => issue(number, { title, state, subIssues: { totalCount: 1 } });
  const child = (number, parent, rest) => issue(number, { parent: { number: parent }, ...rest });
  const html = page([
    goal(20, "Plan", "CLOSED"), child(21, 20, { state: "CLOSED", stateReason: "COMPLETED" }),
    goal(30, "Version 1", "OPEN"), child(31, 30, { state: "CLOSED", stateReason: "COMPLETED" }), child(32, 30),
    issue(40),
  ], "today");
  const groups = [...html.matchAll(/<details( open)?>\s*<summary><b>(.*?)<\/b> <small>(.*?)<\/small>/g)].map((m) => m.slice(1));
  assert.deepEqual(groups, [
    [" open", "Version 1", "1 of 2 done"], [" open", "Not part of a goal", "0 of 1 done"], [undefined, "Plan", "1 of 1 done"],
  ]);
});

test("an issue of a dropped goal stays on the map without a goal", () => {
  const goal = issue(70, { state: "CLOSED", stateReason: "NOT_PLANNED", subIssues: { totalCount: 1 } });
  const html = page([goal, issue(71, { parent: { number: 70 } })], "today");
  assert.match(html, /<b>Not part of a goal<\/b> <small>0 of 1 done<\/small>[^]*data-number="71"/);
});

test("the front panel shows the rules and exclusions of every open goal", () => {
  const goal = (number, title, bodyHTML, state = "OPEN") => issue(number, { title, bodyHTML, state, subIssues: { totalCount: 1 } });
  const html = page([
    goal(60, "v1", "<h2>Constraints on every issue</h2><p>a</p><h2>Out of scope for v1</h2><p>b</p>"),
    goal(61, "v1.1", "<h2>Out of scope for v1.1</h2><p>c</p>"),
    goal(62, "v0", "<h2>Out of scope for v0</h2><p>d</p>", "CLOSED"),
  ], "today");
  const front = html.slice(html.indexOf('class="about"'), html.indexOf("<article"));
  assert.deepEqual([...front.matchAll(/<h3>(.*?) <small>(.*?)<\/small>/g)].map((m) => m.slice(1)), [
    ["Constraints on every issue", "v1"], ["Out of scope for v1", "v1"], ["Out of scope for v1.1", "v1.1"],
  ]);
});

test("a planning issue shows the maintainers' comments as its decision", () => {
  const comment = (authorAssociation, bodyHTML) => ({ authorAssociation, bodyHTML });
  const html = page([issue(50, {
    labels: ["wayfinder:research"],
    comments: { nodes: [comment("OWNER", "<p>Use B2.</p>"), comment("NONE", "<p>Spam.</p>")] },
  })], "today");
  assert.match(html, /<h3>Decision<\/h3><p>Use B2\.<\/p>/);
  assert.doesNotMatch(html, /Spam|Not written yet/);
});

test("the page leaves out dropped and bot issues and escapes titles", () => {
  const hostile = issue(9, { title: "<script>alert(1)</script>" });
  const bot = issue(10, { author: { __typename: "Bot" } });
  const html = page([done, ready, waiting, last, undecided, dropped, hostile, bot], "today");
  assert.match(html, /1 of 6 done/);
  assert.doesNotMatch(html, /id="(6|10)"/);
  assert.doesNotMatch(html, /<script>alert/);
  assert.match(html, /#2 <mark>Next<\/mark>/);
  assert.doesNotMatch(html, /#1 <mark>Next<\/mark>/);
});
