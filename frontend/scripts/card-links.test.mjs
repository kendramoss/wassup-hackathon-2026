// Cards on /cases must not put a link inside a link: browsers re-parent the
// inner <a>, React logs a hydration warning, and the card's own layout breaks.
// Renders each card component with react-dom/server and walks the markup.
import assert from "node:assert/strict";
import { test } from "node:test";
import { html } from "./render-support.mjs";

const { LoadDemoCard, DemoCardBody, DemoCard } = await import("../src/components/op/screens/cases-home.tsx");

const INTERACTIVE = new Set(["a", "button"]);
const VOID = new Set(["area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"]);

// Returns "outer > inner" for every interactive element inside another one.
function nested(markup) {
  const open = [];
  const found = [];
  for (const [, close, name] of markup.matchAll(/<(\/?)([a-zA-Z][\w-]*)\b[^>]*?>/g)) {
    const tag = name.toLowerCase();
    if (VOID.has(tag)) continue;
    if (close) {
      const i = open.lastIndexOf(tag);
      if (i >= 0) open.length = i;
      continue;
    }
    const outer = open.find((t) => INTERACTIVE.has(t));
    if (outer && INTERACTIVE.has(tag)) found.push(`${outer} > ${tag}`);
    open.push(tag);
  }
  return found;
}

test("the nested-link check catches a link inside a link", () => {
  assert.deepEqual(nested('<a href="/x"><span><a href="/y">y</a></span></a>'), ["a > a"]);
  assert.deepEqual(nested('<article><a href="/x">x</a><a href="/y">y</a></article>'), []);
});

const recorded = {
  run: "dev run",
  file: "eval/results/demo.json",
  engine_origin: "China",
  stated_confidence: 0.95,
  calibrated_confidence: 0.9,
  agrees_with_cbp: true,
  best_plan: "Move the motor to Thailand",
  best_plan_words: "Move the motor to Thailand",
  plan_check: 0.96,
  plan_ruling: "N000001",
  best_plan_includes: ["Motor"],
};
const demo = { id: "demo-1", title: "Heat gun", description: "Assembled in Thailand.", cbp_held: "China (N328954)", has_plan: true };

test("a demo card with a committed-run link has no link inside a link", () => {
  const m = html(LoadDemoCard, { d: { ...demo, recorded } });
  assert.match(m, /href="\/cases\/new\?demo=demo-1"/);
  assert.match(m, /href="https:\/\/github\.com\/[^"]+eval\/results\/demo\.json"/);
  assert.deepEqual(nested(m), []);
});

test("a demo card without a recorded run has no nested interactive elements", () => {
  assert.deepEqual(nested(html(LoadDemoCard, { d: demo })), []);
});

test("a pinned demo card has no nested interactive elements", () => {
  const c = { id: "case_1", display_name: "Heat gun", step: "origin", predicted_origin: "China", confidence: 0.9, triage_route: "auto_accept", pinned: true };
  assert.deepEqual(nested(html(DemoCardBody, { c, full: null, change: null })), []);
});

// Judge panel round 3 (D270): a card that starts a live run never says a plan
// is included, and a pinned demo with no recorded current origin (the dryer
// latches) still says what CBP held, from its demo entry.
test("a live-run card says it will search plans, not that a plan is included", () => {
  const m = html(LoadDemoCard, { d: demo });
  assert.doesNotMatch(m, /Plan included/);
  // #685 review: the honesty label says it is a live run, and the move
  // search is the user's next step, not something that runs on opening.
  assert.match(m, /Live run, then you can search for moves/);
  assert.doesNotMatch(m, /Runs when opened/);
});

test("a pinned example card gives the past official decision from its demo entry", () => {
  const c = { id: "case_2", display_name: "Dryer door latch", step: "origin", predicted_origin: "China", confidence: 0.99, triage_route: "auto", pinned: true, demo_id: "dryer" };
  assert.match(html(DemoCardBody, { c, demo: { id: "dryer", title: "Dryer door latch", cbp_held: "China" }, full: null, change: null }), /Past official decision/);
  assert.doesNotMatch(html(DemoCardBody, { c, full: null, change: null }), /Past official decision/);
});

test("the per-family disagreement chart draws 29 tiles, 8 of them differing", async () => {
  const { Disagreement } = await import("../src/components/op/screens/cases-home.tsx");
  const m = html(Disagreement, {});
  assert.equal((m.match(/<i /g) || []).length, 29);
  assert.equal((m.match(/data-differs="true"/g) || []).length, 8);
  assert.doesNotMatch(m, /bg-fail/);
  assert.match(m, /Development checks, one run each\./);
  assert.match(m, /29 checks: 21 agree with CBP, 8 differ/);
  assert.match(m, /Across all 29 per-family checks, UndeLabs disagreed with CBP/);
});

// P2-Cases mock: the section is headed Examples, so a card has no Demo
// chip; each card shows the country with its flag and the status in plain words.
test("example cards show the country with its flag and a plain status", () => {
  const c = { id: "case_1", display_name: "Heat gun, 2022 setup", step: "origin", predicted_origin: "China", triage_route: "needs_review", pinned: true };
  const m = html(DemoCardBody, { c, full: null, change: null });
  assert.match(m, /src="\/flags\/cn\.svg"/);
  assert.match(m, /Needs a broker&#x27;s review/);
  assert.match(m, /<h3>Heat gun<\/h3>/);
  assert.match(m, /2022 setup/);
  assert.doesNotMatch(m, /<span[^>]*>Demo<\/span>/);
});


test("summary card keeps pinned destination separate from committed record provenance", () => {
  const c = { id: "pinned/id", display_name: "Heat gun", step: "plan", pinned: true };
  const m = html(DemoCard, { c, demo: { ...demo, recorded } });
  assert.match(m, /href="\/cases\/pinned%2Fid\/plan"/);
  assert.doesNotMatch(m, /cases\/new/);
  assert.match(m, /Committed development run, not the current saved check/);
  assert.match(m, /Recorded test run/);
  assert.match(m, /eval\/results\/demo.json/);
  assert.deepEqual(nested(m), []);
});

test("missing recorded result or plan fields never imply absent plans or current status", () => {
  const c = { id: "pinned", display_name: "Heat gun", step: "origin", pinned: true, triage_route: "auto" };
  const m = html(DemoCard, { c, demo });
  assert.match(m, /Recorded result not available/);
  assert.doesNotMatch(m, /No plan|No backed plan|Answered on its own|matches the real change/);
  const partial = html(DemoCard, { c, demo: { ...demo, recorded: { ...recorded, best_plan: undefined } } });
  assert.doesNotMatch(partial, /No backed plan|No plan/);
});
