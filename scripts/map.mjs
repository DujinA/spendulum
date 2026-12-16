import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const OUTPUT = fileURLToPath(new URL("../map.html", import.meta.url));
const QUERY = `query($owner: String!, $repo: String!, $endCursor: String) {
  repository(owner: $owner, name: $repo) { issues(first: 50, after: $endCursor, orderBy: {field: CREATED_AT, direction: ASC}) {
    pageInfo { hasNextPage endCursor }
    nodes {
      number title url state stateReason bodyHTML
      author { __typename }
      parent { number }
      subIssues(first: 1) { totalCount }
      labels(first: 20) { nodes { name } }
      blockedBy(first: 50) { nodes { number title url state } }
      closedByPullRequestsReferences(first: 10, includeClosedPrs: true) { nodes { number title url merged bodyHTML } }
      comments(first: 50) { nodes { authorAssociation bodyHTML } }
    }
  } }
}`;

const BANDS = [
  ["done", "Done"],
  ["decision", "Needs a decision"],
  ["ready", "Can start now"],
  ["waiting", "Waits for another issue"],
];

export function status(issue) {
  if (issue.state === "CLOSED") return "done";
  if (hasLabel(issue, "needs-info")) return "decision";
  return issue.blockedBy.nodes.some((b) => b.state === "OPEN") ? "waiting" : "ready";
}

export function depth(issue, issues) {
  const open = issue.blockedBy.nodes.filter((b) => b.state === "OPEN");
  return Math.max(0, ...open.map((b) => {
    const blocker = issues.find((i) => i.number === b.number);
    return 1 + (blocker ? depth(blocker, issues) : 0);
  }));
}

export function sections(html) {
  // The newline keeps an empty intro: split never cuts at position 0.
  const [intro, ...rest] = `\n${html}`.split(/(?=<h2[ >])/);
  const found = new Map([["", intro.replace(/^\s*<p[^>]*>Parent: .*?<\/p>/s, "").trim()]]);
  for (const part of rest) {
    const [, title, body] = part.match(/^<h2[^>]*>(.*?)<\/h2>(.*)$/s);
    found.set(title.trim(), body.trim());
  }
  return found;
}

export function summary(pullRequest) {
  const html = pullRequest.bodyHTML
    .replace(/<h3[^>]*><strong>User description<\/strong><\/h3>/, "")
    .replace(/<p[^>]*><span class="issue-keyword.*?<\/p>/s, "")
    .replace(/<table.*?<\/table>/gs, "");
  return [...sections(html).values()].find(Boolean) ?? "";
}

function hasLabel(issue, name) {
  return issue.labels.nodes.some((l) => l.name === name);
}

function isPlanning(issue) {
  return issue.labels.nodes.some((l) => l.name.startsWith("wayfinder:"));
}

function isGoal(issue) {
  return issue.subIssues.totalCount > 0;
}

function escape(text) {
  return text.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);
}

function card(issue) {
  const tags = [
    issue.state === "OPEN" && hasLabel(issue, "next") && "Next",
    hasLabel(issue, "ready-for-human") && "Operator",
  ].filter(Boolean);
  return `<a class="card ${status(issue)}" href="#${issue.number}" target="_self" data-number="${issue.number}" data-needs="${issue.blockedBy.nodes.map((b) => b.number).join(" ")}">
    <small>#${issue.number}${tags.map((t) => ` <mark>${t}</mark>`).join("")}</small>${escape(issue.title)}</a>`;
}

function band([name, title], group, issues) {
  const own = group.filter((i) => status(i) === name);
  if (own.length === 0) return "";
  const rows = Object.values(Object.groupBy(own, (i) => depth(i, issues)));
  const nextFirst = (a, b) => hasLabel(b, "next") - hasLabel(a, "next");
  return `<section><h2>${title} <span>${own.length}</span></h2>
    ${rows.map((row) => `<div class="row">${row.toSorted(nextFirst).map(card).join("")}</div>`).join("")}</section>`;
}

function links(items, issues) {
  if (items.length === 0) return "<p>Nothing.</p>";
  return `<ul>${items.map((item) => {
    const onMap = issues.find((i) => i.number === item.number);
    const target = onMap ? `href="#${item.number}" target="_self"` : `href="${item.url}"`;
    const label = onMap ? BANDS.find(([name]) => name === status(onMap))[1] : item.state.toLowerCase();
    return `<li><a ${target}>#${item.number} ${escape(item.title)}</a> <small>${label}</small></li>`;
  }).join("")}</ul>`;
}

function how(issue) {
  if (issue.state === "OPEN") return "<p>Not built yet.</p>";
  const merged = issue.closedByPullRequestsReferences.nodes.filter((p) => p.merged);
  if (merged.length === 0) return "<p>Done by hand, without a pull request.</p>";
  return merged.map((p) => `<p><a href="${p.url}">Pull request #${p.number}: ${escape(p.title)}</a></p>${summary(p)}`).join("");
}

function notes(issue) {
  return issue.comments.nodes
    .filter((c) => ["OWNER", "MEMBER", "COLLABORATOR"].includes(c.authorAssociation))
    .map((c) => c.bodyHTML).join("<hr>");
}

function details(issue, issues) {
  const text = sections(issue.bodyHTML);
  const take = (...titles) => {
    const title = titles.find((t) => text.get(t));
    const html = text.get(title);
    text.delete(title);
    return html;
  };
  const expected = isPlanning(issue) ? "" : "<p>Not written yet.</p>";
  const unlocks = issues.filter((i) => i.blockedBy.nodes.some((b) => b.number === issue.number));
  const parts = [
    ["What", take("What to build", "Question", "") ?? expected],
    ["Why", take("Why", "Problem") ?? expected],
    isPlanning(issue) ? ["Decision", notes(issue)] : ["How", how(issue)],
    ["Needs", links(issue.blockedBy.nodes, issues)],
    ["Unlocks", links(unlocks, issues)],
    ["Constraints", take("Constraints") ?? expected],
    ["Steps", take("Acceptance criteria", "Steps") ?? expected],
    ...text,
    ["Notes", isPlanning(issue) ? "" : notes(issue)],
  ];
  const question = parts.findIndex(([title]) => title.startsWith("Open question"));
  if (question > 0) parts.unshift(...parts.splice(question, 1));
  return panel(issue, parts);
}

function panel(issue, parts) {
  return `<article id="${issue.number}">
    <nav><a href="${issue.url}">Open #${issue.number} on GitHub</a><a href="#" target="_self">Close</a></nav>
    <h2>${escape(issue.title)}</h2>
    ${parts.filter(([title, html]) => title && html).map(([title, html]) => `<h3>${title}</h3>${html}`).join("")}</article>`;
}

function goalPanel(goal) {
  const { "": intro, ...rest } = Object.fromEntries(sections(goal.bodyHTML));
  return panel(goal, [["What", intro], ...Object.entries(rest)]);
}

function group(goal, issues) {
  const goalOf = (issue) => issues.find((g) => isGoal(g) && g.number === issue.parent?.number);
  const own = issues.filter((i) => !isGoal(i) && goalOf(i) === goal);
  if (own.length === 0) return "";
  const done = own.filter((i) => status(i) === "done").length;
  const about = goal ? ` <a href="#${goal.number}" target="_self">About this goal</a>` : "";
  return `<details${done < own.length ? " open" : ""}>
    <summary><b>${goal ? escape(goal.title) : "Not part of a goal"}</b> <small>${done} of ${own.length} done</small>${about}</summary>
    ${BANDS.map((b) => band(b, own, issues)).join("")}</details>`;
}

export function missing(issue) {
  if (isPlanning(issue) || isGoal(issue)) return [];
  const text = sections(issue.bodyHTML);
  return [
    !text.has("Why") && !text.has("Problem") && "Why",
    !text.has("Constraints") && "Constraints",
  ].filter(Boolean);
}

export function onMap(issues) {
  return issues.filter((i) => !["NOT_PLANNED", "DUPLICATE"].includes(i.stateReason) && i.author?.__typename !== "Bot");
}

export function page(all, builtAt) {
  const issues = onMap(all);
  const goals = issues.filter(isGoal);
  const open = goals.filter((g) => g.state === "OPEN");
  const closed = goals.filter((g) => g.state === "CLOSED");
  const work = issues.filter((i) => !isGoal(i));
  const nonce = randomUUID();
  const shared = open.flatMap((g) => [...sections(g.bodyHTML)].map(([title, html]) => ({ title, html, goal: g.title })));
  return `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src https:; style-src 'unsafe-inline'; script-src 'nonce-${nonce}'">
<base target="_blank">
<title>Spendulum map</title>
<style>${STYLE}</style>
<main>
  <header>
    <h1>Spendulum</h1>
    <p>The whole project, by goal. Built ${escape(builtAt)} from GitHub; run <code>task map</code> to refresh.</p>
  </header>
  <div id="map"><svg aria-hidden="true"><defs>
    <marker id="tip" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0L8 4L0 8z"/></marker>
    <marker id="tip-on" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="5" markerHeight="5" orient="auto"><path d="M0 0L8 4L0 8z"/></marker>
  </defs><g></g></svg>
  ${[...open, undefined, ...closed].map((g) => group(g, issues)).join("")}</div>
</main>
<aside>
  <div class="about">
    <p>Pick an issue to see what it is, why and how it is done, what it needs and its steps.</p>
    ${["Constraints on every issue", "Non-functional targets", "Out of scope"]
      .flatMap((start) => shared.filter((s) => s.title.startsWith(start)))
      .map((s) => `<h3>${s.title} <small>${escape(s.goal)}</small></h3>${s.html}`).join("")}
  </div>
  ${goals.map(goalPanel).join("")}
  ${work.map((i) => details(i, issues)).join("")}
</aside>
<script nonce="${nonce}">(${client})()</script>
</html>`;
}

function client() {
  const map = document.querySelector("#map");
  const svg = map.querySelector("svg");
  const cards = new Map([...map.querySelectorAll(".card")].map((c) => [c.dataset.number, c]));

  const shown = (card) => card.closest("details").open;

  function draw() {
    const picked = location.hash.slice(1);
    if (cards.has(picked)) cards.get(picked).closest("details").open = true;
    const near = new Set([picked]);
    const origin = map.getBoundingClientRect();
    let paths = "";
    for (const [number, to] of cards) {
      for (const need of to.dataset.needs.split(" ")) {
        const from = cards.get(need);
        if (!from || !shown(from) || !shown(to)) continue;
        const on = picked === number || picked === need;
        if (on) near.add(number).add(need);
        if (!on && (picked || from.matches(".done"))) continue;
        const a = from.getBoundingClientRect();
        const b = to.getBoundingClientRect();
        const below = b.top > a.bottom;
        const x1 = a.left + a.width / 2 - origin.left;
        const x2 = b.left + b.width / 2 - origin.left;
        const y1 = a.bottom - origin.top;
        const y2 = (below ? b.top : b.bottom) - origin.top;
        const bend = below ? Math.min(60, (y2 - y1) / 2) : 28;
        paths += `<path class="${on ? "on" : ""}" marker-end="url(#${on ? "tip-on" : "tip"})" d="M${x1} ${y1}C${x1} ${y1 + bend} ${x2} ${y2 + (below ? -bend : bend)} ${x2} ${y2}"/>`;
      }
    }
    svg.querySelector("g").innerHTML = paths;
    for (const [number, card] of cards) {
      card.classList.toggle("far", cards.has(picked) && !near.has(number));
      card.ariaCurrent = number === picked ? "true" : null;
    }
  }

  function middle(card) {
    const xs = card.dataset.needs.split(" ").map((n) => cards.get(n)).filter((c) => c && !c.matches(".done"))
      .map((c) => c.getBoundingClientRect().left);
    return xs.reduce((sum, x) => sum + x, 0) / xs.length;
  }

  for (const row of map.querySelectorAll(".row:has(.waiting)")) {
    row.append(...[...row.children].sort((a, b) => middle(a) - middle(b)));
  }

  addEventListener("hashchange", draw);
  new ResizeObserver(draw).observe(map);
}

const STYLE = `
:root { color-scheme: light; --line: #d4d4d4; --muted: #666; --accent: #0f766e; }
* { box-sizing: border-box; }
body { margin: 0; display: grid; grid-template-columns: minmax(0, 1fr) minmax(380px, 34vw); height: 100vh; font: 14px/1.5 system-ui, sans-serif; background: #fff; color: #171717; }
main, aside { overflow-y: auto; padding: 24px; }
aside { border-left: 1px solid var(--line); background: #fafafa; overflow-wrap: anywhere; }
h1 { font-size: 22px; margin: 0; } h2 { font-size: 15px; margin: 0 0 10px; } h3 { font-size: 14px; margin: 24px 0 4px; }
header p, h2 span, small, nav { color: var(--muted); }
a { color: var(--accent); }
#map { position: relative; }
#map svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; pointer-events: none; }
#map g path { fill: none; stroke: #a3a3a3; stroke-width: 1.25; }
#map g path.on { stroke: var(--accent); stroke-width: 2.25; }
#tip path { fill: #a3a3a3; } #tip-on path { fill: var(--accent); }
details { margin-top: 24px; border-top: 1px solid var(--line); padding-top: 14px; } summary { cursor: pointer; } summary b { font-size: 17px; } summary a { margin-left: 8px; }
section { margin-top: 22px; } section h2 { position: relative; width: fit-content; padding-right: 6px; background: #fff; }
.row { display: flex; flex-wrap: wrap; gap: 12px; margin-bottom: 40px; }
.card { position: relative; width: 168px; min-height: 76px; padding: 8px 10px; border: 1px solid; border-radius: 8px; font-size: 13px; line-height: 1.35; text-decoration: none; color: inherit; }
.card small { display: block; font-size: 12px; }
.card:hover { box-shadow: 0 0 0 1px currentColor; }
.card:focus-visible, .card[aria-current] { outline: 3px solid var(--accent); outline-offset: 1px; }
.card.far { opacity: .35; }
.done { background: #dcfce7; border-color: #86c89b; }
.ready { background: #dbeafe; border-color: #8db4ec; }
.decision { background: #ffedd5; border-color: #eaae6f; }
.waiting { background: #f0f0f0; border-color: var(--line); }
mark { padding: 0 5px; border-radius: 4px; background: #fff; color: inherit; }
article { display: none; scroll-margin-top: 24px; } article:target { display: block; } aside:has(:target) .about { display: none; }
article h2 { font-size: 19px; line-height: 1.3; margin-top: 12px; } article h2 ~ h3 { border-top: 1px solid var(--line); padding-top: 14px; }
nav { display: flex; justify-content: space-between; }
ul, ol { padding-left: 22px; } li { margin: 4px 0; } .contains-task-list { list-style: none; padding-left: 4px; } .contains-task-list ul { padding-left: 22px; }
code { font-size: 12.5px; background: #ececec; padding: 1px 4px; border-radius: 4px; } pre { overflow-x: auto; padding: 10px; border-radius: 6px; background: #ececec; } pre code { padding: 0; }
table { display: block; overflow-x: auto; border-collapse: collapse; } th, td { border: 1px solid var(--line); padding: 4px 8px; text-align: left; vertical-align: top; }
@media (max-width: 900px) {
  body { display: block; height: auto; } aside { border: 0; }
  aside:has(:target) { position: fixed; inset: 0; z-index: 1; }
}
`;

if (import.meta.main) {
  let reply;
  try {
    reply = execFileSync(
      "gh",
      ["api", "graphql", "--paginate", "--slurp", "-F", "owner={owner}", "-F", "repo={repo}", "-f", `query=${QUERY}`],
      { encoding: "utf8", maxBuffer: 64 * 1024 * 1024, stdio: ["ignore", "pipe", "inherit"] },
    );
  } catch {
    console.error("Could not read the issues from GitHub. Check `gh auth status` and your connection.");
    process.exit(1);
  }
  const issues = JSON.parse(reply).flatMap((p) => p.data.repository.issues.nodes);
  writeFileSync(OUTPUT, page(issues, new Date().toLocaleString("en-GB", { dateStyle: "medium", timeStyle: "short" })));
  console.log(`Wrote ${OUTPUT}`);
  for (const issue of onMap(issues)) {
    const gaps = missing(issue);
    if (gaps.length > 0) console.warn(`#${issue.number} has no ${gaps.join(" or ")} section`);
  }
}
