import "./render-support.mjs";
import assert from "node:assert/strict";
import { register } from "node:module";
import { test } from "node:test";

// Source-backed predictions (preservation fix4). A document's sealed facts
// (quantity, unit, cost, edition) ride on the prediction only while the request
// product reads the same as the draft the server stored. The real ProductStep and
// BomImport run against the hook shim in family-race.test.mjs; the HTS suggestion
// comes through the real prefillMoney path with api.moneyPrefill stubbed (no
// provider), and the body is what the page really sends.




// The PDF reader needs PDF.js and a real file; swap it for a controllable one.
register(
  "data:text/javascript," +
    encodeURIComponent(`
export async function resolve(spec, ctx, next) {
  if (spec === "@/lib/pdf-bom") return { url: "data:text/javascript," + encodeURIComponent(${JSON.stringify(`
    export class PdfTableError extends Error { constructor(m, text) { super(m); this.text = text; } }
    export const pdfToBomCsv = (f) => globalThis.__pdfToBomCsv(f);
  `)}), shortCircuit: true };
  return next(spec, ctx);
}`),
);

const React = await import("react");
const internals = React.__CLIENT_INTERNALS_DO_NOT_USE_OR_WARN_USERS_THEY_CANNOT_UPGRADE;
const { ProductStep } = await import("../src/components/op/screens/product-step.tsx");
const { api } = await import("../src/lib/api/client.ts");

// ---- hook runtime -------------------------------------------------------
const tick = () => new Promise((r) => setImmediate(r));
function instance(Component, onDirty, strict = false) {
  const inst = { hooks: [], i: 0, effects: [], mounted: true, tree: null, dirty: false, Component, strict, rendered: false };
  inst.dispatcher = {
    useState(init) {
      const h = (inst.hooks[inst.i] ??= { v: typeof init === "function" ? init() : init });
      inst.i++;
      h.set ??= (n) => {
        if (!inst.mounted) return;
        const nv = typeof n === "function" ? n(h.v) : n;
        if (Object.is(nv, h.v)) return;
        h.v = nv;
        inst.dirty = true;
        onDirty();
      };
      return [h.v, h.set];
    },
    useRef(init) {
      return (inst.hooks[inst.i++] ??= { current: init });
    },
    useId() {
      return `:id${inst.i++}`;
    },
    useLayoutEffect() {},
    useEffect(fn, deps) {
      const h = (inst.hooks[inst.i++] ??= { deps: undefined, first: true });
      const changed = h.first || !deps || !h.deps || deps.some((d, k) => !Object.is(d, h.deps[k]));
      if (changed) inst.effects.push({ h, fn, deps });
    },
  };
  inst.render = (props) => {
    inst.i = 0;
    inst.dirty = false;
    const prev = internals.H;
    internals.H = inst.dispatcher;
    try {
      inst.tree = inst.Component(props);
    } finally {
      internals.H = prev;
    }
    const pending = inst.effects.splice(0);
    const run = (list) => {
      for (const e of list) {
        e.h.cleanup?.();
        e.h.first = false;
        e.h.deps = e.deps;
        e.h.cleanup = e.fn() ?? undefined;
      }
    };
    run(pending);
    // React strict mode: the first mount is set up, cleaned up and set up again.
    if (inst.strict && !inst.rendered) {
      for (const e of pending) {
        e.h.cleanup?.();
        e.h.cleanup = undefined;
      }
      run(pending);
    }
    inst.rendered = true;
  };
  inst.unmount = () => {
    inst.mounted = false;
    for (const h of inst.hooks) h?.cleanup?.();
  };
  return inst;
}

const walk = (node, visit) => {
  if (node == null || typeof node !== "object") return;
  if (Array.isArray(node)) return node.forEach((n) => walk(n, visit));
  if (!React.isValidElement(node)) return;
  visit(node);
  // Field passes its input as a render function of the id.
  const kids = node.props.children;
  walk(typeof kids === "function" ? kids(":field") : kids, visit);
};
const findAll = (tree, pred) => {
  const out = [];
  walk(tree, (el) => pred(el) && out.push(el));
  return out;
};
const textOf = (tree) => {
  let s = "";
  const go = (n) => {
    if (n == null || typeof n === "boolean") return;
    if (typeof n === "string" || typeof n === "number") s += ` ${n}`;
    else if (Array.isArray(n)) n.forEach(go);
    else if (React.isValidElement(n)) go(n.props.children);
  };
  go(tree);
  return s.replace(/\s+/g, " ").trim();
};

// ProductStep with its BomImport child, mounted while the tab is "bom".
function mountApp({ strict = false } = {}) {
  const app = { child: null, childUnmounts: 0 };
  const scheduled = { v: false };
  const parent = instance(ProductStep, () => schedule(), strict);
  function schedule() {
    if (scheduled.v) return;
    scheduled.v = true;
    queueMicrotask(() => {
      scheduled.v = false;
      app.refresh();
    });
  }
  app.refresh = () => {
    for (let n = 0; n < 20 && (parent.dirty || app.child?.dirty); n++) {
      if (parent.dirty) parent.render({});
      const el = findAll(parent.tree, (e) => typeof e.type === "function" && e.type.name === "BomImport")[0];
      if (el && !app.child) app.child = instance(el.type, schedule, strict);
      if (!el && app.child) {
        app.child.unmount();
        app.child = null;
        app.childUnmounts++;
      }
      if (el) app.child.render(el.props);
    }
  };
  parent.render({});
  parent.dirty = true; // lets refresh() mount the child
  app.refresh();
  app.parent = parent;
  app.flush = async () => {
    for (let n = 0; n < 5; n++) await tick();
  };
  app.text = () => textOf(parent.tree);
  app.childTree = () => app.child?.tree;
  app.spinner = () => findAll(app.childTree(), (e) => typeof e.type === "function" && e.type.name === "Spinner").length > 0;
  app.errorBox = () => findAll(app.childTree(), (e) => "error" in (e.props ?? {}) && typeof e.type === "function" && e.type.name === "ErrorBox")[0]?.props.error ?? null;
  app.dropLabel = () => textOf(findAll(app.childTree(), (e) => e.type === "span" && /\.(csv|pdf|xlsx)$/.test(textOf(e)))[0]);
  const pickWith = (file) => {
    const input = findAll(app.childTree(), (e) => e.type === "input" && e.props.type === "file")[0];
    input.props.onChange({ target: { files: [file] } });
  };
  const dropWith = (file) => {
    const label = findAll(app.childTree(), (e) => e.type === "label")[0];
    label.props.onDrop({ preventDefault() {}, dataTransfer: { files: [file] } });
  };
  app.select = (file) => {
    pickWith(file);
    app.refresh();
  };
  app.drop = (file) => {
    dropWith(file);
    app.refresh();
  };
  app.tab = (t) => {
    findAll(parent.tree, (e) => e.type === "button" && e.props.id === `step1-tab-${t}`)[0].props.onClick();
    app.refresh();
  };
  app.typeName = (v) => {
    findAll(parent.tree, (e) => e.type === "input" && e.props["data-field"] === "name")[0].props.onChange({ target: { value: v } });
    app.refresh();
  };
  app.goButton = () => findAll(parent.tree, (e) => typeof e.type === "function" && e.type.name === "Button" && "aria-busy" in e.props)[0];
  // What the next prediction would be sent with.
  app.submit = async () => {
    let body = null;
    const realFetch = globalThis.fetch;
    globalThis.fetch = async (url, init) => {
      body = JSON.parse(init.body);
      return new Response(JSON.stringify({ id: "c1" }), { status: 200, headers: { "content-type": "application/json" } });
    };
    try {
      app.goButton().props.onClick();
      app.refresh();
      await app.flush();
    } finally {
      globalThis.fetch = realFetch;
    }
    return body;
  };
  app.unmount = () => {
    app.child?.unmount();
    parent.unmount();
  };
  return app;
}


// ---- boundaries: the wire is stubbed, the page is real -----------------------
const SRC = "src_" + "a".repeat(40);
const drafted = (product, extra = {}) => ({
  source_id: SRC,
  expires_at: "2099-01-01T00:00:00Z",
  product: { name: "Heat gun X7", components: [{ name: "Housing", plant: "p1", made_in: "VN" }], plants: [{ id: "p1", name: "P1", country: "VN" }], operations: [], ...product },
  name_source: "file",
  warnings: [],
  ...extra,
});
const SUGGESTION = { economics: { illustrative: true, duty_rates: { Vietnam: 0.05 } }, duty_sources: { Vietnam: "table" }, hts: "8467.21.00", hts_source: "suggested" };

async function scenario(reply, run, { prefill = SUGGESTION, upload = { source_id: SRC, expires_at: "2099-01-01T00:00:00Z" } } = {}) {
  const saved = { uploadSourceFiles: api.uploadSourceFiles, extractSource: api.extractSource, moneyPrefill: api.moneyPrefill };
  api.uploadSourceFiles = async () => upload;
  api.extractSource = async () => reply;
  let prefillCalls = 0;
  api.moneyPrefill = async () => (prefillCalls++, prefill);
  const app = mountApp();
  try {
    app.select(new File(["f.csv"], "f.csv", { type: "text/csv" }));
    await app.flush();
    await app.flush();
    assert.equal(prefillCalls, 1, "the real money-prefill path ran");
    await run(app);
  } finally {
    app.unmount();
    Object.assign(api, saved);
  }
}
const htsInput = (app) => findAll(app.parent.tree, (e) => e.props?.id === "field-good-hts")[0] ?? findAll(app.parent.tree, (e) => typeof e.type === "function" && e.type.name === "HtsField")[0];

test("a source-backed draft with no code is not given the suggested code: the request product matches the draft, the suggestion stays visible", () =>
  scenario(drafted({}), async (app) => {
    const body = await app.submit();
    assert.equal(body.source_id, SRC);
    assert.equal(body.product.hts, undefined, "the suggested code was not written into the request");
    assert.equal(body.product.components[0].hts, undefined);
    assert.ok(body.economics?.duty_rates?.Vietnam === 0.05, "the duty looked up from the suggestion is still filled");
    const note = textOf(findAll(app.parent.tree, (e) => typeof e.type === "function" && e.type.name === "PrefillNote")[0]?.type(findAll(app.parent.tree, (e) => typeof e.type === "function" && e.type.name === "PrefillNote")[0].props));
    assert.match(note, /HTS 8467\.21\.00 was suggested/);
    assert.match(note, /not in your check: enter it above/);
  }));

test("a code the file or the user states is used, and a different suggestion never replaces it", () =>
  scenario(drafted({ hts: "8419.89.95" }), async (app) => {
    const body = await app.submit();
    assert.equal(body.product.hts, "8419.89.95");
    assert.equal(body.source_id, SRC);
  }));

test("the user entering the suggested code themselves is an edit and is sent as typed", () =>
  scenario(drafted({}), async (app) => {
    const field = htsInput(app);
    field.props.onChange("8467.21.00");
    app.refresh();
    const body = await app.submit();
    assert.equal(body.product.hts, "8467.21.00", "the reviewed code reaches the prediction as the user's own edit");
    assert.equal(body.source_id, SRC);
  }));

// The server (extract.StructuredFacts) tells the page's generated facts from a
// narrative by comparing text, and backend/internal/httpapi/testdata holds what
// predictBody sends. The same fixture is read there; it must stay what the real
// predictBody produces, or the server's comparison drifts from the client.
test("the shared no-family request fixture is what predictBody sends", async () => {
  const { predictBody } = await import("../src/lib/product-facts-reconcile.ts");
  const { readFileSync } = await import("node:fs");
  const fixture = JSON.parse(readFileSync(new URL("../../backend/internal/httpapi/testdata/predict-body-none-family.json", import.meta.url), "utf8"));
  assert.ok(fixture.length >= 4);
  for (const c of fixture) {
    assert.deepEqual(JSON.parse(JSON.stringify(predictBody(c.input))), c.body, c.name);
    assert.equal(c.body.family, undefined, `${c.name}: no family`);
    assert.ok(c.body.facts.startsWith("Product: "), `${c.name}: generated facts`);
  }
});
