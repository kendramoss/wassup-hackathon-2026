import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { instance, findAll, tick } from "./lib/hook-runtime.mjs";

// The business parts-list drop mounted on a hook runtime (no DOM, no browser):
// real component, real draftFromFiles and api client, stubbed fetch.
const { BomDrop } = await import("../src/components/op/business/business-bom-drop.tsx");

const deferred = () => {
  let resolve, reject;
  const promise = new Promise((a, b) => ((resolve = a), (reject = b)));
  return { promise, resolve, reject };
};
const reply = (status, body) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
const csv = (n) => new File([n], n, { type: "text/csv" });

async function mount(run) {
  const real = globalThis.fetch;
  const requests = [];
  const held = new Map();
  globalThis.fetch = (url, init = {}) => {
    const u = String(url);
    requests.push({ url: u, signal: init.signal, body: init.body });
    if (u.endsWith("/api/v1/sources")) {
      const id = "src_" + String(requests.length).padStart(40, "0");
      return Promise.resolve().then(async () => reply(201, { source_id: id, expires_at: "2099-01-01T00:00:00Z", _file: await init.body.getAll("file")[0].text() }));
    }
    const d = deferred();
    held.set(u, d);
    init.signal?.addEventListener("abort", () => d.reject(new DOMException("aborted", "AbortError")));
    return d.promise;
  };
  const imported = [];
  let dirty = false;
  const inst = instance(BomDrop, () => (dirty = true));
  const props = { name: "", onImported: (r, file) => imported.push({ r, file }) };
  inst.render(props);
  const app = {
    imported,
    requests,
    held,
    pick: async (file) => {
      findAll(inst.tree, (e) => e.type === "input" && e.props.type === "file")[0].props.onChange({ target: { files: [file], value: "" } });
      for (let i = 0; i < 5; i++) await tick();
      if (dirty) (dirty = false), inst.render(props);
    },
    refresh: async () => {
      for (let i = 0; i < 5; i++) await tick();
      if (dirty) (dirty = false), inst.render(props);
    },
    unmount: () => {
      inst.mounted = false;
      for (const h of inst.hooks) h?.cleanup?.();
    },
    problem: () => findAll(inst.tree, (e) => e.props?.role === "alert").length > 0,
    problemText: () => JSON.stringify(findAll(inst.tree, (e) => e.props?.role === "alert").map((e) => e.props.children)),
  };
  try {
    await run(app);
  } finally {
    globalThis.fetch = real;
  }
}
const extractKey = (app, n) => [...app.held.keys()][n];
const draft = (tag, extra = {}) => ({ product: { name: tag, components: [{ name: "Motor", made_in: "China" }], operations: [], hts: "8516.31.00" }, warnings: [], ...extra });

test("empty file is refused before upload", () => mount(async (app) => {
  await app.pick(new File([], "empty.csv", { type: "text/csv" }));
  assert.equal(app.requests.length, 0);
  assert.match(app.problemText(), /This file is empty/);
}));

for (const [label, components, message] of [
  ["empty", [], /No parts were found/],
  ["no countries", [{ name: "Motor", made_in: "" }], /country for each part/],
  ["over 40", Array.from({ length: 41 }, (_, i) => ({ name: `Part ${i}`, made_in: "China" })), /41 parts.*at most 40/],
]) {
  test(`${label} draft does not replace the form and gives truthful feedback`, () => mount(async (app) => {
    await app.pick(csv("parts.csv"));
    app.held.get(extractKey(app, 0)).resolve(reply(200, { product: { name: "Parts", components, operations: [] } }));
    await app.refresh();
    assert.equal(app.imported.length, 0);
    assert.equal(app.problem(), true);
    assert.match(app.problemText(), message);
  }));
}

for (const [label, file] of [
  ["named money", new File(["x"], "hair-dryer-money.csv", { type: "text/csv" })],
  ["money layout", new File(["Imports a year,1110000\nDuty rate,China,0.25\n"], "plant-costs.csv", { type: "text/csv" })],
]) {
  test(`${label} file with no parts says it is a money file (#1316)`, () => mount(async (app) => {
    await app.pick(file);
    app.held.get(extractKey(app, 0)).resolve(reply(200, { product: { name: "Parts", components: [], operations: [] } }));
    await app.refresh();
    assert.equal(app.imported.length, 0);
    assert.match(app.problemText(), /money file, not a parts list/);
    assert.doesNotMatch(app.problemText(), /No parts were found/);
  }));
}

test("the business drop forwards the draft's money, code and sources to the form", () =>
  mount(async (app) => {
    await app.pick(csv("a.csv"));
    const k = extractKey(app, 0);
    app.held.get(k).resolve(reply(200, draft("A", { economics: { illustrative: true, annual_import_value_usd: 480000 }, economics_sources: { annual_import_value_usd: "file" }, name_source: "file", family: "hand_tools", family_source: "file" })));
    await app.refresh();
    assert.equal(app.imported.length, 1);
    const r = app.imported[0].r;
    assert.equal(r.economics.annual_import_value_usd, 480000);
    assert.equal(r.product.hts, "8516.31.00");
    assert.equal(r.family, "hand_tools");
    assert.equal(r.family_source, "file");
    assert.equal(r.name_source, "file");
  }));

test("a newer file aborts the older request; only the newer fills the form", () =>
  mount(async (app) => {
    await app.pick(csv("older.csv"));
    const first = app.requests.filter((r) => r.url.includes("/extract"))[0];
    await app.pick(csv("newer.csv"));
    assert.equal(first.signal.aborted, true, "the older request was cancelled");
    const k = [...app.held.keys()];
    assert.equal(k.length, 2);
    app.held.get(k[1]).resolve(reply(200, draft("NEWER")));
    await app.refresh();
    assert.deepEqual(app.imported.map((x) => x.r.product.name), ["NEWER"]);
    assert.equal(app.problem(), false, "the abort of the older request is not shown as an error");
  }));

test("leaving the page aborts the pending request and nothing fills the form", () =>
  mount(async (app) => {
    await app.pick(csv("a.csv"));
    const req = app.requests.filter((r) => r.url.includes("/extract"))[0];
    app.unmount();
    assert.equal(req.signal.aborted, true);
    app.held.get(extractKey(app, 0)).reject(new Error("late"));
    await app.refresh();
    assert.deepEqual(app.imported, []);
  }));
