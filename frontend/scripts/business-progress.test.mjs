import "./render-support.mjs";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import ts from "typescript";
import { React, instance, findAll } from "./lib/hook-runtime.mjs";

const source = await readFile(new URL("../src/components/op/business/business-check.tsx", import.meta.url), "utf8");
const js = ts.transpileModule(source.slice(source.indexOf("function CheckProgress(")), { fileName: "progress.tsx", compilerOptions: { target: ts.ScriptTarget.ES2022, jsx: ts.JsxEmit.React } }).outputText;
const css = await readFile(new URL("../src/components/op/business/business.css", import.meta.url), "utf8");
const words = (n) => n == null || typeof n === "boolean" ? "" : Array.isArray(n) ? n.map(words).join("") : typeof n === "object" ? words(n.props?.children) : String(n);

test("only the current marker spins under normal motion and working text keeps a fixed width", () => {
  assert.match(css, /@media \(prefers-reduced-motion: no-preference\)\s*\{\s*\.biz-check \.biz-progress li\.now \.dot::after\s*\{[^}]*animation: biz-progress-spin/);
  assert.match(css, /\.biz-check \.biz-working\s*\{[^}]*width: 10ch/);
  assert.match(css, /\.biz-check \.biz-progress \.ms\s*\{[^}]*flex: 0 0 10ch/);
});

test("each check mounts its own timer, keeps elapsed seconds through stage updates, and cleans up", () => {
  assert.doesNotMatch(source, /setSince\(Date\.now\(\)\)/, "the parent must not capture the clock through its render closure");
  assert.match(source, /busy \?\s*\(\s*(<>\s*)?<CheckProgress/, "the timer is mounted only while checking");
  let now = 100000;
  let callback;
  let cleaned = 0;
  const real = Date.now;
  Date.now = () => now;
  try {
    const Progress = new Function("React", "useState", "useEffect", "setInterval", "clearInterval", "STAGES", "marketName", "matchCountry", js + ";return CheckProgress;")(
      React, React.useState, React.useEffect, (fn, ms) => { assert.equal(ms, 1000); callback = fn; return 42; }, (id) => { assert.equal(id, 42); cleaned++; }, [{ name: "router", text: "Checking which rules apply" }, { name: "precedents", text: "Finding past decisions" }], (s) => s, (s) => s,
    );
    const props = { stages: [], parts: [], runs: [] };
    const inst = instance(Progress, () => {});
    inst.render(props);
    assert.match(words(inst.tree), /0 s/);
    assert.match(words(inst.tree), /in progress/);
    const working = () => findAll(inst.tree, (e) => e.props.className === "biz-working");
    const accessible = () => findAll(inst.tree, (e) => e.props.className === "sr-only").map(words).join("");
    const label = accessible();
    assert.equal(working().length, 1);
    assert.equal(working()[0].props["aria-hidden"], "true");
    for (const dots of [".", "..", "...", "."]) {
      assert.equal(words(working()[0]), `Working${dots}`);
      assert.equal(accessible(), label, "timer ticks must not change announced progress");
      now += 1000;
      callback();
      inst.render(props);
    }
    now = 176000;
    callback();
    inst.render({ ...props, stages: [{ name: "router", status: "done", ms: 1250 }] });
    assert.match(words(inst.tree), /76 s/);
    assert.match(words(inst.tree), /1\.3 s/);
    assert.match(words(inst.tree), /Taking longer than usual/);
    assert.equal(findAll(inst.tree, (e) => e.type === "li")[0].props.className, "done");
    assert.equal(working().length, 1, "working moves to the next real stage");
    assert.equal(findAll(inst.tree, (e) => e.type === "li")[1].props.className, "now");
    inst.render({ ...props, stages: [{ name: "router", status: "done", ms: 1250 }, { name: "precedents", status: "done", ms: 2000 }] });
    assert.equal(working().length, 0, "completed stages retain ticks, not working text");
    assert.equal(findAll(inst.tree, (e) => e.type === "svg").length, 2);
    inst.mounted = false;
    for (const h of inst.hooks) h?.cleanup?.();
    assert.equal(cleaned, 1);
    const retry = instance(Progress, () => {});
    retry.render(props);
    assert.match(words(retry.tree), /0 s/);
    for (const h of retry.hooks) h?.cleanup?.();
    assert.equal(cleaned, 2);
  } finally {
    Date.now = real;
  }
});

// #1244: a later step that ends first never shows done above an earlier one.
test("steps finish in order: a step ending early waits for the ones before it", () => {
  const Progress = new Function("React", "useState", "useEffect", "setInterval", "clearInterval", "STAGES", "marketName", "matchCountry", js + ";return CheckProgress;")(
    React, React.useState, React.useEffect, () => 1, () => {}, [{ name: "router", text: "Rules" }, { name: "precedents", text: "Past" }, { name: "engine", text: "Compare" }], (s) => s, (s) => s,
  );
  const inst = instance(Progress, () => {});
  inst.render({ stages: [{ name: "router", status: "started" }, { name: "precedents", status: "done", ms: 900 }], parts: [], runs: [] });
  const classes = () => findAll(inst.tree, (e) => e.type === "li").map((e) => e.props.className);
  assert.deepEqual(classes(), ["now", "todo", "todo"]);
  assert.doesNotMatch(words(inst.tree), /0\.9 s/);
  inst.render({ stages: [{ name: "router", status: "done", ms: 3000 }, { name: "precedents", status: "done", ms: 900 }], parts: [], runs: [] });
  assert.deepEqual(classes(), ["done", "done", "now"]);
  assert.match(words(inst.tree), /0\.9 s/);
  for (const h of inst.hooks) h?.cleanup?.();
});
