import "./render-support.mjs";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { React, json } from "./lib/hook-runtime.mjs";
import { deepMount, textOf } from "./lib/deep-mount.mjs";
const demos = Array.from({ length: 16 }, (_, i) => ({
  id: `demo_${i}`, title: `Product ${i}, recorded setup`, pinned_case_id: `case_${i}`,
  cbp_held: "China (N328954)", has_plan: true,
  recorded: { run: "Committed development run", file: "eval/results/demo.json", engine_origin: "Thailand", cbp_origin: "China", agrees_with_cbp: false, stated_confidence: 0.95, calibrated_confidence: 0.9, calibration: "cal-v2", best_plan: "Move motor", best_plan_words: "Move motor to Thailand", plan_check: 0.96, plan_ruling: "N000001" },
}));
const rows = demos.map((d) => ({ id: d.pinned_case_id, display_name: d.title, demo_id: d.id, pinned: true, step: "origin", predicted_origin: "China", triage_route: "auto", confidence: 0.99 }));

const { CasesHome, DemoCard } = await import("../src/components/op/screens/cases-home.tsx");
const { api } = await import("../src/lib/api/client.ts");
const { forget, load, peek } = await import("../src/lib/page-cache.ts");
globalThis.window = new EventTarget();
const stalled = [];
const stall = () => new Promise((_, no) => stalled.push(() => no(new Error("stopped"))));
const release = async () => { for (let n = 0; n < 50 && stalled.length; n++) { stalled.splice(0).forEach((f) => f()); await new Promise((r) => setTimeout(r, 0)); } };
const texts = (app) => app.find((e) => typeof e.type === "string").map((e) => textOf(e)).join(" ");

for (const signedOut of [false, true]) test(`recorded cards need only lists, stable order, signedOut=${signedOut}`, async () => {
  forget();
  const calls = [];
  globalThis.fetch = async (url) => {
    calls.push(String(url));
    if (url === "/api/v1/cases") return json(signedOut ? { signin_required: { code: "unauthenticated", message: "Sign in" } } : { cases: [...rows].reverse() });
    if (url === "/api/v1/demos") return json({ demos });
    if (String(url).match(/\/cases\/|\/demos\//)) return stall();
    return json({});
  };
  const app = deepMount(React.createElement(CasesHome));
  try {
    app.refresh(); await app.flush();
    const t = texts(app);
    assert.doesNotMatch(t, /Recorded result not available/);
    const cards = app.find((e) => typeof e.type === "string" && /\bcs-card\b/.test(e.props?.className ?? ""));
    assert.equal(cards.length, 16);
    assert.match(textOf(cards[0]), /Product 0/);
    assert.match(textOf(cards[15]), /Product 15/);
    assert.equal(calls.filter((u) => /\/cases\//.test(u)).length, 4);
    assert.equal(calls.filter((u) => u === "/api/v1/demos").length, 1);
    assert.doesNotMatch(t, /Answered on its own|No plan yet|matches the real change|a year/);
  } finally { app.unmount(); await release(); }
});

test("public fallback uses list identity, never current-run predictions", async () => {
  globalThis.fetch = async (url) => { assert.equal(url, "/api/v1/demos"); return json({ demos }); };
  const found = await api.publicDemoCases();
  assert.equal(found.length, 16);
  assert.equal(found[0].id, "case_0");
  assert.equal(found[0].predicted_origin, null);
  assert.equal(found[0].triage_route, null);
});

test("a slow card never blocks another; a failed read keeps its link", async () => {
  forget();
  globalThis.fetch = async (url) => {
    if (url === "/api/v1/cases/lazy_0") return stall();
    if (url === "/api/v1/cases/lazy_1") return json({ id: "lazy_1", product: { name: "Heat gun" }, prediction: { origin_country: "Vietnam" } });
    if (url === "/api/v1/cases/lazy_2") return json({ message: "Unavailable" }, 503);
    return stall();
  };
  const plain = demos.map((d) => ({ ...d, has_plan: false }));
  const app = deepMount(React.createElement("div", {}, ...[0, 1, 2].map((i) => React.createElement(DemoCard, { key: i, c: { ...rows[i], id: `lazy_${i}` }, demo: plain[i], story: i === 0 }))));
  try {
    app.refresh(); await app.flush();
    assert.match(texts(app), /Product 0/);
    assert.ok(app.find((e) => e.props?.src === "/flags/vn.svg").length);
    assert.ok(app.find((e) => e.type === "a" && e.props.href === "/cases/lazy_2/origin").length);
  } finally { app.unmount(); await release(); }
});

test("demos render before a stalled private list; navigation shares the array cache", async () => {
  forget();
  let lists = 0;
  let release;
  globalThis.fetch = async (url) => {
    if (url === "/api/v1/cases") return new Promise(() => {});
    if (url === "/api/v1/demos") { lists++; return new Promise((ok) => { release = () => ok(json({ demos })); }); }
    return json({});
  };
  const nav = load("examples:demos", () => api.demos().then((r) => r.demos));
  const app = deepMount(React.createElement(CasesHome));
  try {
    app.refresh(); release(); await nav; await app.flush();
    assert.equal(lists, 1);
    assert.equal(peek("examples:demos").length, 16);
    assert.equal(app.find((e) => typeof e.type === "string" && /\bcs-card\b/.test(e.props?.className ?? "")).length, 16);
  } finally { app.unmount(); }
});


test("the story card shows the later official decision once its case arrives", async () => {
  forget();
  const fixture = JSON.parse(readFileSync(new URL("../../backend/internal/demos/fixtures/heatgun_2022.json", import.meta.url), "utf8"));
  const full = JSON.parse(readFileSync(new URL("../../eval/results/demo-seed-heatgun-scenarios-vertex-prod.json", import.meta.url), "utf8"));
  const c = { ...rows[0], id: "story_case", display_name: "Heat gun, 2022 setup" };
  globalThis.fetch = async (url) => json(String(url).includes("/demos/") ? fixture : { ...full, id: c.id });
  const app = deepMount(React.createElement(DemoCard, { c, demo: { ...demos[0], id: "heatgun_2022" }, story: true }));
  try {
    app.refresh(); await app.flush();
    assert.match(texts(app), /2026: Customs said Thailand/);
    assert.match(texts(app), /Open the full story/);
  } finally { app.unmount(); }
});

for (const mode of ["signed-out", "pending", "signed-in"]) test(`metadata-only destinations defer to CaseRedirect; ${mode}`, async () => {
  forget();
  const calls = [];
  globalThis.fetch = async (url) => {
    calls.push(String(url));
    if (url === "/api/v1/cases") return mode === "pending" ? new Promise(() => {}) : json(mode === "signed-out" ? { signin_required: { code: "unauthenticated" } } : { cases: rows.map((r) => ({ ...r, step: "export" })) });
    if (url === "/api/v1/demos") return json({ demos });
    return json({});
  };
  const app = deepMount(React.createElement(CasesHome));
  try {
    app.refresh(); await app.flush();
    const destination = mode === "signed-in" ? "/cases/case_0/draft" : "/cases/case_0";
    assert.ok(app.find((e) => e.type === "a" && e.props.href === destination).length, destination);
  } finally { app.unmount(); }
});

test("a private list arriving first never claims recorded results are unavailable", async () => {
  forget();
  let release;
  globalThis.fetch = async (url) => {
    if (url === "/api/v1/cases") return json({ cases: rows });
    if (url === "/api/v1/demos") return new Promise((ok) => { release = () => ok(json({ demos })); });
    return json({});
  };
  const app = deepMount(React.createElement(CasesHome));
  try {
    app.refresh(); await app.flush();
    assert.doesNotMatch(texts(app), /Recorded result not available/);
    assert.equal(app.find((e) => e.type === "article" && /cs-card/.test(e.props.className ?? "")).length, 0);
    release(); await app.flush();
    assert.equal(app.find((e) => typeof e.type === "string" && /\bcs-card\b/.test(e.props?.className ?? "")).length, 16);
  } finally { app.unmount(); }
});
