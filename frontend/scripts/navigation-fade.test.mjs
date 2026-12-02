// #1173: every page and tab switch is one 200 ms ease-out opacity fade. No
// direction, no transform, instant under reduced motion, and nothing moves on
// first load or when data in place updates.
import "./render-support.mjs";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

const { createFader, fadeIn, visibleMain, fadeMainWhenReady, FADE_KEYFRAMES, FADE_OPTIONS } = await import("../src/components/op/motion.ts");

let reduced = false;
beforeEach(() => {
  reduced = false;
  globalThis.window = { matchMedia: (q) => ({ matches: reduced && /reduce/.test(q) }) };
});

const el = () => {
  const calls = [];
  return {
    calls,
    animate(frames, opts) {
      const a = { frames, opts, cancelled: false, cancel() { this.cancelled = true; } };
      calls.push(a);
      return a;
    },
  };
};

test("one shared fade: opacity only, 200 ms, ease-out", () => {
  const e = el();
  fadeIn(e);
  const [{ frames, opts }] = e.calls;
  assert.deepEqual(frames, FADE_KEYFRAMES);
  assert.deepEqual(frames.map((f) => Object.keys(f)), [["opacity"], ["opacity"]]);
  assert.deepEqual(frames.map((f) => f.opacity), [0, 1]);
  assert.equal(opts.duration, 200);
  assert.equal(opts.easing, "ease-out");
  assert.deepEqual(FADE_OPTIONS, opts);
});

test("first run and an unchanged key never animate; a changed key does", () => {
  const e = el();
  const f = (k) => fade(k, () => e);
  const fade = createFader();
  assert.equal(f("a"), null);
  assert.equal(f("a"), null);
  assert.equal(f("a"), null);
  assert.equal(e.calls.length, 0);
  assert.ok(f("b"));
  assert.equal(f("b"), null);
  assert.equal(e.calls.length, 1);
  assert.ok(f("a"));
  assert.equal(e.calls.length, 2);
});

test("a second switch cancels the running fade, so fades never stack", () => {
  const e = el();
  const f = (k) => fade(k, () => e);
  const fade = createFader();
  f(1);
  f(2);
  f(3);
  assert.equal(e.calls.length, 2);
  assert.equal(e.calls[0].cancelled, true);
  assert.equal(e.calls[1].cancelled, false);
});

test("reduced motion: instant, no animation", () => {
  reduced = true;
  const e = el();
  const f = (k) => fade(k, () => e);
  const fade = createFader();
  f("a");
  assert.equal(f("b"), null);
  assert.equal(e.calls.length, 0);
});

test("a missing element is safe (streamed page without its main yet)", () => {
  const fade = createFader();
  const f = (k) => fade(k, () => null);
  f("a");
  assert.equal(f("b"), null);
  assert.equal(fadeIn(undefined), null);
});

test("visibleMain picks the shown #main, not a hidden earlier page", () => {
  const mk = (shown) => ({ getAttribute: () => null, getClientRects: () => (shown ? [1] : []) });
  const hidden = mk(false), shown = mk(true);
  assert.equal(visibleMain({ querySelectorAll: () => [hidden, shown] }), shown);
  assert.equal(visibleMain({ querySelectorAll: () => [hidden] }), null);
  assert.equal(visibleMain({ querySelectorAll: () => [] }), null);
});

const main = (shown = true, busy = false) => ({ ...el(), getAttribute: (n) => (n === "aria-busy" && busy ? "true" : null), getClientRects: () => (shown ? [1] : []) });

test("visibleMain skips an aria-busy loading placeholder", () => {
  const busy = main(true, true), real = main();
  assert.equal(visibleMain({ querySelectorAll: () => [busy] }), null);
  assert.equal(visibleMain({ querySelectorAll: () => [busy, real] }), real);
});

function world(initial) {
  const mains = [...initial];
  const watchers = [];
  const timers = [];
  const doc = { body: {}, querySelectorAll: () => mains };
  class Observer {
    constructor(cb) { this.cb = cb; this.live = true; watchers.push(this); }
    observe(_t, o) { this.opts = o; }
    disconnect() { this.live = false; }
  }
  const env = { Observer, setTimeout: (fn, ms) => (timers.push({ fn, ms, cleared: false }), timers.length - 1), clearTimeout: (i) => { if (timers[i]) timers[i].cleared = true; } };
  const mutate = () => watchers.filter((w) => w.live).forEach((w) => w.cb());
  return { mains, watchers, timers, doc, env, mutate };
}

test("page switch with the real main already shown fades it at once, no watcher", () => {
  const m = main();
  const w = world([m]);
  fadeMainWhenReady(w.doc, 10000, w.env);
  assert.equal(m.calls.length, 1);
  assert.equal(w.watchers.length, 0);
});

test("busy placeholder is not faded; the real main fades once when it arrives", () => {
  const ph = main(true, true);
  const w = world([ph]);
  fadeMainWhenReady(w.doc, 10000, w.env);
  assert.equal(ph.calls.length, 0);
  assert.equal(w.watchers.length, 1);
  w.mutate();
  assert.equal(ph.calls.length, 0, "still busy: nothing");
  const real = main();
  w.mains.splice(0, 1, real);
  w.mutate();
  assert.equal(real.calls.length, 1);
  assert.equal(ph.calls.length, 0);
  assert.equal(w.watchers[0].live, false, "watcher stops after the fade");
  assert.equal(w.timers[0].cleared, true);
  w.mutate();
  assert.equal(real.calls.length, 1, "once only");
});

test("watcher sees attribute changes: a busy main finishing, a cached page shown again", () => {
  const m = main(false);
  const w = world([m]);
  fadeMainWhenReady(w.doc, 10000, w.env);
  assert.deepEqual([...w.watchers[0].opts.attributeFilter].sort(), ["aria-busy", "class", "hidden", "style"]);
  assert.equal(w.watchers[0].opts.attributes, true);
  assert.equal(w.watchers[0].opts.childList, true);
  m.getClientRects = () => [1];
  w.mutate();
  assert.equal(m.calls.length, 1);
});

test("cancel (next switch or unmount) stops the watcher and its timer; no late fade", () => {
  const m = main(false);
  const w = world([m]);
  const cancel = fadeMainWhenReady(w.doc, 10000, w.env);
  cancel();
  assert.equal(w.watchers[0].live, false);
  assert.equal(w.timers[0].cleared, true);
  m.getClientRects = () => [1];
  w.mutate();
  assert.equal(m.calls.length, 0);
});

test("a page that never gets a main gives up after the wait, silently", () => {
  const w = world([]);
  fadeMainWhenReady(w.doc, 10000, w.env);
  assert.equal(w.timers[0].ms, 10000);
  w.timers[0].fn();
  assert.equal(w.watchers[0].live, false);
});

// #1241: the default timers must be called with the global as `this`. The
// browser's setTimeout throws "Illegal invocation" otherwise; these stand-ins
// do the same, so the default env is tested as the browser runs it.
test("default env: no Illegal invocation when the main is not ready yet", () => {
  const realSet = globalThis.setTimeout, realClear = globalThis.clearTimeout, realObs = globalThis.MutationObserver;
  const strict = (real) => function (...a) {
    if (this !== undefined && this !== globalThis) throw new TypeError("Illegal invocation");
    return real(...a);
  };
  globalThis.setTimeout = strict(realSet);
  globalThis.clearTimeout = strict(realClear);
  globalThis.MutationObserver = class { observe() {} disconnect() {} };
  try {
    const stop = fadeMainWhenReady({ body: {}, querySelectorAll: () => [main(true, true)] });
    assert.doesNotThrow(stop);
  } finally {
    globalThis.setTimeout = realSet;
    globalThis.clearTimeout = realClear;
    globalThis.MutationObserver = realObs;
  }
});

const read = (p) => readFile(new URL(p, import.meta.url), "utf8");

test("no directional slide or row entrance is left", async () => {
  const motion = await read("../src/components/op/motion.ts");
  const css = (await read("../src/app/globals.css")) + (await read("../src/components/op/screens/cases.css"));
  assert.doesNotMatch(motion, /slideIn|pageDir|Dir\b|translate/);
  assert.doesNotMatch(css, /slide-in|cs-in/);
  assert.doesNotMatch(await read("../src/components/op/page-motion.tsx"), /pageDir|slideIn|getElementById\("main"\)/);
});

test("every tab set fades its panel on change", async () => {
  const files = {
    "../src/app/technical/developers/dev-ui.tsx": /useFadeOnChange\(`\$\{id\}-panel`, active\)/,
    "../src/components/op/screens/product-step.tsx": /useFadeOnChange\("step1-panel", tab\)/,
    "../src/components/op/method-architecture.tsx": /useFadeOnChange\(inspector, active\)/,
    "../src/components/op/money-drawer.tsx": /useFadeOnChange\(`\$\{id\}-cost-panel`, mode\)/,
    "../src/components/op/landing/judge-tabs.tsx": /useFadeOnChange\(`\$\{id\}-panel-\$\{selected\}`, selected(, \{ box: "parent" \})?\)/,
  };
  for (const [f, re] of Object.entries(files)) assert.match(await read(f), re, f);
});
