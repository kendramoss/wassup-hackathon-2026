// #1152: a long unbroken product name must wrap inside its card or row and
// never push past the border. Mock fixtures only; no backend is involved.
import assert from "node:assert/strict";
import { test } from "node:test";
import { readFileSync } from "node:fs";
import { html } from "./render-support.mjs";

const { YourCases, DemoCardBody, LoadDemoCard } = await import("../src/components/op/screens/cases-home.tsx");

const TOKEN = "[PERSON_24xjwikncbtvvy6fvlx6ytnlabcdefghijklmnopqrstuvwxyz0123456789]";
const summary = (id, name) => ({
  id, product_name: name, display_name: name, date: "2026-01-01", predicted_origin: "China",
  triage_route: "auto", confidence: 0.9, step: "origin", updated_at: "2026-01-01T00:00:00Z",
  watch_status: null, scenario_count: 0, pinned: false, can_write: true,
});

const wraps = (tag) => /overflow-wrap:anywhere|\[overflow-wrap:anywhere\]|break-words/.test(tag);

test("the Your checks row wraps a long name inside a shrinkable cell", () => {
  const m = html(YourCases, { cases: [summary("c1", TOKEN)], onChange() {} });
  const link = m.match(/<a [^>]*>[^<]*PERSON_24[^<]*<\/a>/)?.[0] ?? "";
  assert.ok(link, "name link rendered");
  assert.ok(wraps(link), `name link wraps long words: ${link.slice(0, 160)}`);
  const cell = m.match(/<td[^>]*>(?=<a [^>]*>[^<]*PERSON_24)/)?.[0] ?? "";
  assert.match(cell, /class="min-w-0 /, "grid cell can shrink below its content");
});

test("a card keeps its title wrapper shrinkable and the title wrapping", () => {
  const m = html(DemoCardBody, { c: summary("c2", `${TOKEN}, mock detail`), full: null, change: null });
  assert.match(m, /class="cs-card"/);
  assert.match(m, /<h3>\[PERSON_24/);
  const wide = html(DemoCardBody, { c: { ...summary("c3", `${TOKEN}, mock`) }, story: true, full: null, change: null });
  assert.ok(wide.includes(TOKEN));
});

test("a normal title is unchanged", () => {
  const m = html(YourCases, { cases: [summary("c4", "Plush dinosaur")], onChange() {} });
  assert.match(m, />Plush dinosaur</);
});

test("a demo card renders the raw title text untouched", () => {
  const m = html(LoadDemoCard, { d: { id: "d1", title: `${TOKEN}, mock`, has_plan: false } });
  assert.ok(m.includes(TOKEN));
});

test("card title wrappers can shrink and titles wrap anywhere", () => {
  const css = readFileSync(new URL("../src/components/op/screens/cases.css", import.meta.url), "utf8");
  assert.match(css, /\.cs-card > div[^{]*\{[^}]*min-width: 0/);
  assert.match(css, /\.cs-card h3[^{]*\{[^}]*overflow-wrap: anywhere/);
});
