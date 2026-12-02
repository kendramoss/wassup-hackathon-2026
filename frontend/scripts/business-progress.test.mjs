import "./render-support.mjs";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import ts from "typescript";
import { React, instance, findAll } from "./lib/hook-runtime.mjs";

const source = await readFile(new URL("../src/components/op/business/business-check.tsx", import.meta.url), "utf8");
const js = ts.transpileModule(source.slice(source.indexOf("function CheckProgress(")), { fileName: "progress.tsx", compilerOptions: { target: ts.ScriptTarget.ES2022, jsx: ts.JsxEmit.React } }).outputText;
const words = (n) => n == null || typeof n === "boolean" ? "" : Array.isArray(n) ? n.map(words).join("") : typeof n === "object" ? words(n.props?.children) : String(n);

test("each check mounts its own timer, keeps elapsed seconds through stage updates, and cleans up", () => {
  assert.doesNotMatch(source, /setSince\(Date\.now\(\)\)/, "the parent must not capture the clock through its render closure");
  assert.match(source, /busy \?\s*\(\s*<CheckProgress/, "the timer is mounted only while checking");
  let now = 100000;
  let callback;
  let cleaned = 0;
  const real = Date.now;
  Date.now = () => now;
  try {
    const Progress = new Function("React", "useState", "useEffect", "setInterval", "clearInterval", "STAGES", "marketName", "matchCountry", js + ";return CheckProgress;")(
      React, React.useState, React.useEffect, (fn, ms) => { assert.equal(ms, 1000); callback = fn; return 42; }, (id) => { assert.equal(id, 42); cleaned++; }, [{ name: "router", text: "Checking which rules apply" }], (s) => s, (s) => s,
    );
    const props = { stages: [], parts: [], runs: [] };
    const inst = instance(Progress, () => {});
    inst.render(props);
    assert.match(words(inst.tree), /0 s/);
    assert.match(words(inst.tree), /in progress/);
    now += 76000;
    callback();
    inst.render({ ...props, stages: [{ name: "router", status: "done", ms: 1250 }] });
    assert.match(words(inst.tree), /76 s/);
    assert.match(words(inst.tree), /1\.3 s/);
    assert.match(words(inst.tree), /Taking longer than usual/);
    assert.equal(findAll(inst.tree, (e) => e.type === "li")[0].props.className, "done");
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
