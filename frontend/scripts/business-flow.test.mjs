import "./render-support.mjs";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import ts from "typescript";
import { React, tick } from "./lib/hook-runtime.mjs";
import { deepMount, textOf } from "./lib/deep-mount.mjs";
const { api, ApiError, unavailableMessage, streamPredict } = await import("../src/lib/api/client.ts");
const { isSigninRequired } = await import("../src/lib/roles.ts");
const { matchCountry, suggestCountry, severalCountries, matchedAs } = await import("../src/lib/country-match.ts");
const { predictBody } = await import("../src/lib/product-facts-reconcile.ts");

const source = await readFile(new URL("../src/components/op/business/business-check.tsx", import.meta.url), "utf8");
const js = ts.transpileModule(source.replace(/^import .*$/gm, "").replace(/^export .* from .*$/gm, "").replace(/\bexport /g, ""), { compilerOptions: { target: ts.ScriptTarget.ES2022, jsx: ts.JsxEmit.React } }).outputText;
const key = "unde.business-check.draft";
const draft = () => ({ name: "Workshop fan", markets: ["us", "ca"], parts: [{ name: "Motor", country: "China" }], assembly: "Thailand", productHs: "8414", bom: null });
const imported = { product: { name: "Imported fan", components: [{ name: "Fan housing", made_in: "China" }], plants: [{ id: "p1", country: "Thailand" }], operations: [{ name: "Assembly", plant: "p1" }] }, family: "general", source_id: "source-test", warnings: [] };
const event = { preventDefault() {} };

function setup({ url = "/business/check", retained = null, running = null, linkedFrom = null } = {}) {
  const storage = new Map(retained ? [[key, JSON.stringify(retained)]] : []);
  if (running) storage.set("unde.business-check.running", JSON.stringify(running));
  globalThis.sessionStorage = { getItem: (k) => storage.get(k) ?? null, setItem: (k, v) => storage.set(k, v), removeItem: (k) => storage.delete(k) };
  const entries = [{ url: new URL(url, "http://localhost"), state: { next: "keep", custom: 7 } }];
  let at = 0;
  let backs = 0;
  let pushes = 0;
  const listeners = new Set();
  const history = {
    get state() { return entries[at].state; },
    pushState(state, _, value) { entries.splice(at + 1); entries.push({ url: new URL(value, entries[at].url), state }); at++; pushes++; },
    replaceState(state, _, value) { entries[at] = { url: new URL(value, entries[at].url), state }; },
    back() { backs++; if (at > 0) { at--; listeners.forEach((f) => f()); } },
    forward() { if (at + 1 < entries.length) { at++; listeners.forEach((f) => f()); } },
  };
  let committed = !linkedFrom;
  const from = linkedFrom && new URL(linkedFrom, "http://localhost");
  globalThis.window = { dispatchEvent() {}, get location() { return committed ? entries[at].url : from; }, history, addEventListener: (_, fn) => listeners.add(fn), removeEventListener: (_, fn) => listeners.delete(fn) };
  globalThis.document = { getElementById: () => ({ focus() {}, scrollIntoView() {} }) };
  const routes = [];
  const cached = [];
  const context = {
    React, useState: React.useState, useRef: React.useRef, useEffect: React.useEffect,
    useLayoutEffect: (fn, deps) => React.useLayoutEffect(() => { committed = true; return fn(); }, deps), api, useId: React.useId, useSyncExternalStore: () => true,
    useRouter: () => ({ push: (url) => routes.push(url) }), canCreate: () => true, useWorkspaceRole: () => "owner", useSignedIn: () => true,
    ApiError, unavailableMessage, streamPredict, isSigninRequired, matchCountry, suggestCountry, severalCountries, matchedAs, predictBody,
    allCountries: [], familyName: (s) => s, pasteIntoParts: () => null, put: (...args) => cached.push(args),
    BusinessBar: () => null, BomDrop: () => null, Link: ({ children }) => children,
  };
  const { BusinessCheck } = new Function(...Object.keys(context), js + ";return {BusinessCheck};")(...Object.values(context));
  const app = deepMount(React.createElement(BusinessCheck));
  app.refresh();
  const form = () => app.find((e) => e.type === "form")[0];
  const field = (suffix) => app.find((e) => e.type === "input" && e.props.id?.endsWith(suffix))[0];
  const upload = () => app.find((e) => e.type === context.BomDrop)[0].props.onImported;
  return { app, form, field, upload, routes, cached, history, storage, listeners, get pushes() { return pushes; }, get backs() { return backs; }, saved: () => JSON.parse(storage.get(key)), url: () => window.location.pathname + window.location.search + window.location.hash };
}

for (const entry of ["manual", "upload", "reload", "direct", "only", "fresh"]) {
  test(`form Back is local and preserves the draft after ${entry}`, async () => {
    const suffix = entry === "reload" || entry === "direct" ? "?step=2" : entry === "only" ? "?only=ca" : entry === "fresh" ? "?fresh=1" : "";
    const h = setup({ url: `/business/check${suffix}`, retained: draft() });
    try {
      if (entry === "upload") h.upload()(imported, "parts.csv");
      else if (entry === "manual" || entry === "fresh") {
        if (entry === "fresh") h.app.find((e) => e.type === "input" && e.props.type === "checkbox")[0].props.onChange();
        await h.app.flush();
        h.form().props.onSubmit(event);
      }
      await h.app.flush();
      assert.ok(h.app.btn("Back"));
      const before = h.saved();
      h.app.btn("Back").props.onClick();
      await h.app.flush();
      assert.equal(h.backs, 0, "the form Back must never traverse browser history");
      assert.equal(h.url(), "/business/check");
      assert.equal(h.field("-name").props.value, before.name);
      assert.deepEqual(h.saved(), before);
      assert.deepEqual(h.history.state, { next: "keep", custom: 7 });
      h.form().props.onSubmit(event);
      await h.app.flush();
      assert.equal(h.field("-p0-name").props.value, before.parts[0].name);
      assert.equal(h.field("-assembly").props.value, before.assembly);
    } finally { h.app.unmount(); }
  });
}

test("direct step 2 without a draft returns to the form and preserves unrelated URL/state", () => {
  const h = setup({ url: "/business/check?step=2&ref=local#details" });
  try {
    assert.ok(h.field("-name"));
    assert.equal(h.url(), "/business/check?ref=local#details");
    assert.deepEqual(h.history.state, { next: "keep", custom: 7 });
  } finally { h.app.unmount(); }
});

test("Next is idempotent; browser Back/Forward and a late import use the current URL, not a captured step", async () => {
  const h = setup({ url: "/business/check?ref=local#details", retained: draft() });
  try {
    const lateImport = h.upload();
    const next = h.form().props.onSubmit;
    next(event);
    next(event);
    await h.app.flush();
    assert.equal(h.pushes, 1);
    assert.equal(h.url(), "/business/check?ref=local&step=2#details");
    lateImport(imported, "parts.csv");
    await h.app.flush();
    assert.equal(h.pushes, 1, "upload begun on step 1 must not push duplicate step 2");
    const before = h.saved();
    h.history.back();
    await h.app.flush();
    assert.ok(h.field("-name"));
    assert.deepEqual(h.saved(), before);
    const fromStepOne = h.upload();
    h.history.forward();
    await h.app.flush();
    assert.ok(h.app.btn("Back"));
    assert.deepEqual(h.saved(), before);
    fromStepOne(imported, "later.csv");
    await h.app.flush();
    assert.equal(h.pushes, 1);
    h.app.btn("Back").props.onClick();
    await h.app.flush();
    assert.equal(h.url(), "/business/check?ref=local#details");
    assert.deepEqual(h.history.state, { next: "keep", custom: 7 });
  } finally { h.app.unmount(); }
});

test("an import callback captured on step 2 advances again after form Back", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft() });
  try {
    const lateImport = h.upload();
    h.app.btn("Back").props.onClick();
    await h.app.flush();
    lateImport(imported, "late.csv");
    await h.app.flush();
    // The draft has typed parts, so the file asks before replacing them (#1268).
    h.app.btn("Replace").props.onClick();
    await h.app.flush();
    assert.ok(h.app.btn("Back"));
    assert.equal(h.url(), "/business/check?step=2");
    assert.equal(h.saved().bom.source_id, "source-test");
  } finally { h.app.unmount(); }
});

const guidance = 'Name the unclear part: "item 7". Keep the supplier’s wording.';
for (const [label, status, body, expected] of [
  ["invalid input", 400, { code: "invalid_input", message: guidance }, guidance],
  ["other 400", 400, { code: "model_error", message: guidance }, "The check did not finish. Nothing is lost. Try again in a moment."],
  ["502 invalid_input", 502, { code: "invalid_input", message: guidance }, "The check did not finish. Nothing is lost. Try again in a moment."],
  ["closed stream", 200, null, "The check did not finish. Nothing is lost. Try again in a moment."],
  ["sign in", 401, { code: "unauthenticated", message: "Private detail" }, "Sign in with Google to check a product. The button is at the top right."],
  ["privacy", 400, { code: "privacy_blocked", message: "Remove the private details." }, "Remove the private details."],
  ["unavailable", 503, { code: "privacy_unavailable", message: "Private detail" }, "Your private files cannot be opened right now, so nothing was sent. Try again in a minute."],
]) {
  test(`${label} keeps the expected guidance and retains the draft`, async () => {
    const h = setup({ url: "/business/check?step=2", retained: { ...draft(), markets: ["us"] } });
    const original = globalThis.fetch;
    globalThis.fetch = async () => body ? new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } }) : new Response("event: stage\ndata: {\"name\":\"router\",\"status\":\"started\",\"ms\":0}\n\n", { headers: { "content-type": "text/event-stream" } });
    try {
      const before = h.saved();
      await h.form().props.onSubmit(event);
      await h.app.flush();
      const alert = h.app.find((e) => e.props.role === "alert")[0];
      assert.equal(textOf(alert), expected);
      assert.deepEqual(h.saved(), before);
      assert.equal(h.field("-p0-name").props.value, "Motor");
      assert.equal(h.routes.length, 0);
    } finally { h.app.unmount(); globalThis.fetch = original; }
  });
}

test("partial success still opens the completed country with the failed country retained", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft() });
  const original = globalThis.fetch;
  globalThis.fetch = async (_, init) => JSON.parse(init.body).jurisdiction === "us" ? new Response(JSON.stringify({ id: "case-stub" }), { headers: { "content-type": "application/json" } }) : new Response(JSON.stringify({ code: "invalid_input", message: guidance }), { status: 400, headers: { "content-type": "application/json" } });
  try {
    const before = h.saved();
    await h.form().props.onSubmit(event);
    await tick();
    assert.deepEqual(h.routes, ["/business/answers?ids=case-stub&failed=ca"]);
    assert.deepEqual(h.cached.map(([k]) => k), ["case:case-stub"]);
    assert.deepEqual(h.saved(), before);
  } finally { h.app.unmount(); globalThis.fetch = original; }
});

// #1248: a refresh during a check finds the saved answers instead of
// losing them or running the check a second time.
test("the running check is recorded while it runs and cleared when it ends", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft() });
  const original = globalThis.fetch;
  let during = null;
  globalThis.fetch = async (_, init) => {
    during = h.storage.get("unde.business-check.running");
    return new Response(JSON.stringify({ id: `case-${JSON.parse(init.body).jurisdiction}` }), { headers: { "content-type": "application/json" } });
  };
  try {
    await h.form().props.onSubmit(event);
    await tick();
    const r = JSON.parse(during);
    assert.equal(r.name, "Workshop fan");
    assert.equal(r.count, 2);
    assert.equal(h.storage.has("unde.business-check.running"), false);
  } finally { h.app.unmount(); globalThis.fetch = original; }
});

test("after a refresh during a check, the page waits for the saved answers and opens them, with no second check", async () => {
  const startedAt = Date.now() - 20000;
  const h = setup({ url: "/business/check?step=2", retained: draft(), running: { startedAt, name: "Workshop fan", count: 2 } });
  const original = globalThis.fetch;
  const sent = [];
  const at = (s) => new Date(startedAt + s * 1000).toISOString();
  globalThis.fetch = async (url) => {
    sent.push(String(url));
    return new Response(JSON.stringify({ cases: [
      { id: "old", display_name: "Workshop fan", product_name: "Workshop fan", updated_at: at(-600), pinned: false },
      { id: "demo", display_name: "Workshop fan", product_name: "Workshop fan", updated_at: at(30), pinned: true },
      { id: "case-us", display_name: "Workshop fan", product_name: "Workshop fan", updated_at: at(40), pinned: false },
      { id: "case-ca", display_name: "Workshop fan", product_name: "Workshop fan", updated_at: at(35), pinned: false },
      { id: "other", display_name: "Kettle", product_name: "Kettle", updated_at: at(36), pinned: false },
    ] }), { headers: { "content-type": "application/json" } });
  };
  try {
    await h.app.flush();
    assert.match(textOf(h.app.find((e) => e.type === "h1")[0]), /still running/);
    assert.equal(h.app.find((e) => e.type === "form").length, 0, "no Check button while waiting");
    await tick(); await tick(); await h.app.flush();
    assert.ok(sent.every((u) => !u.includes("predict")), "no second check is sent");
    assert.deepEqual(h.routes, ["/business/answers?ids=case-us%2Ccase-ca"]);
    assert.equal(h.storage.has("unde.business-check.running"), false);
  } finally { h.app.unmount(); globalThis.fetch = original; }
});

// #1277: a reload aborts the open requests as the page goes. The record
// stays, so the reloaded page can say the check is still running.
test("a reload mid-check keeps the running record", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft() });
  const original = globalThis.fetch;
  globalThis.fetch = async () => {
    for (const f of [...h.listeners]) f({ type: "pagehide" });
    throw new TypeError("Failed to fetch");
  };
  try {
    await h.form().props.onSubmit(event);
    await tick();
    assert.equal(JSON.parse(h.storage.get("unde.business-check.running")).name, "Workshop fan");
  } finally { h.app.unmount(); globalThis.fetch = original; }
});

test("a running record older than 3 minutes is ignored", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft(), running: { startedAt: Date.now() - 4 * 60000, name: "Workshop fan", count: 1 } });
  try {
    await h.app.flush();
    assert.match(textOf(h.app.find((e) => e.type === "h1")[0]), /List the main parts/);
    assert.equal(h.storage.has("unde.business-check.running"), false);
  } finally { h.app.unmount(); }
});

// #1268: a file over typed parts asks first; the last row is cleared.
test("a parts list over typed parts asks: Keep mine changes nothing, Replace fills the table", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft() });
  try {
    const before = h.saved();
    h.upload()(imported, "heatgun-bom.csv");
    await h.app.flush();
    const ask = h.app.find((e) => e.props?.role === "alertdialog")[0];
    assert.match(textOf(ask), /Replace your 1 part with the 1 from heatgun-bom\.csv\?/);
    h.app.btn("Keep mine").props.onClick();
    await h.app.flush();
    assert.equal(h.app.find((e) => e.props?.role === "alertdialog").length, 0);
    assert.deepEqual(h.saved(), before);
    h.upload()(imported, "heatgun-bom.csv");
    await h.app.flush();
    h.app.btn("Replace").props.onClick();
    await h.app.flush();
    assert.equal(h.field("-p0-name").props.value, "Fan housing");
    // A second file over the unchanged first one replaces it without asking.
    h.upload()({ ...imported, source_id: "second" }, "second.csv");
    await h.app.flush();
    assert.equal(h.app.find((e) => e.props?.role === "alertdialog").length, 0);
    assert.equal(h.saved().bom.source_id, "second");
  } finally { h.app.unmount(); }
});

test("the last row's button clears it instead of doing nothing", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft() });
  try {
    const x = h.app.find((e) => e.type === "button" && /part 1$/.test(e.props["aria-label"] ?? ""))[0];
    assert.equal(x.props["aria-label"], "Clear part 1");
    assert.equal(x.props.disabled, false);
    x.props.onClick();
    await h.app.flush();
    assert.equal(h.field("-p0-name").props.value, "");
    assert.equal(h.app.find((e) => e.type === "button" && e.props["aria-label"] === "Clear part 1")[0].props.disabled, true);
  } finally { h.app.unmount(); }
});

// #1252: tariff codes with dashes or an HS prefix are taken and sent as digits.
test("tariff codes: HS prefix and dashes are accepted; more than 10 digits is named", async () => {
  const h = setup({ url: "/business/check?step=2", retained: { ...draft(), markets: ["ca"], parts: [{ name: "Motor", country: "China", hs: "HS 8501-10" }], productHs: "8414-51" } });
  const original = globalThis.fetch;
  let body = null;
  globalThis.fetch = async (_, init) => { body = JSON.parse(init.body); return new Response(JSON.stringify({ id: "c1" }), { headers: { "content-type": "application/json" } }); };
  try {
    await h.app.flush();
    await h.form().props.onSubmit(event);
    await tick();
    assert.equal(body.product.components[0].hts, "8501.10");
    assert.equal(body.product.hts, "8414.51");
  } finally { h.app.unmount(); globalThis.fetch = original; }
  const g = setup({ url: "/business/check?step=2", retained: { ...draft(), markets: ["ca"], parts: [{ name: "Motor", country: "China", hs: "850110909012" }] } });
  try {
    await g.app.flush();
    await g.form().props.onSubmit(event);
    await g.app.flush();
    assert.ok(g.app.all().some((e) => e.props?.className === "biz-field-error" && textOf(e).includes("at most 10 digits")));
  } finally { g.app.unmount(); }
});

// #1268: the answers page learns why a country did not finish.
test("a 429 country is named as busy in the answers link", async () => {
  const h = setup({ url: "/business/check?step=2", retained: draft() });
  const original = globalThis.fetch;
  globalThis.fetch = async (_, init) => JSON.parse(init.body).jurisdiction === "us"
    ? new Response(JSON.stringify({ id: "case-us" }), { headers: { "content-type": "application/json" } })
    : new Response(JSON.stringify({ code: "too_many_in_flight", message: "wait" }), { status: 429, headers: { "content-type": "application/json" } });
  try {
    await h.form().props.onSubmit(event);
    await tick();
    assert.deepEqual(h.routes, ["/business/answers?ids=case-us&failed=ca&busy=ca"]);
  } finally { h.app.unmount(); globalThis.fetch = original; }
});

// #1279: on a link inside the app the first render still sees the page
// linked from; the form starts over once the address is the new one.
test("a link from the answers page reads ?only once the address updates", async () => {
  const h = setup({ url: "/business/check?only=ca", retained: { ...draft(), markets: ["us", "ca"] }, linkedFrom: "/business/answers?ids=a,b" });
  try {
    await h.app.flush();
    // The harness keeps one instance per place and ignores keys, so this
    // checks what the form is started with: a new key, step 2, Canada only.
    const form = h.app.find((e) => e.type?.name === "CheckForm")[0];
    assert.notEqual(form.key, "0", "started over");
    assert.equal(form.props.initialStep, 2);
    assert.deepEqual(form.props.draft.markets, ["ca"]);
  } finally { h.app.unmount(); }
});

test("?only can name several countries: step 2 with just those ticked", async () => {
  const h = setup({ url: "/business/check?only=ca,us,xx", retained: { ...draft(), markets: ["eu"] } });
  try {
    await h.app.flush();
    assert.ok(h.app.btn("Back"), "step 2");
    assert.deepEqual(h.saved().markets, ["us", "ca"]);
  } finally { h.app.unmount(); }
});
