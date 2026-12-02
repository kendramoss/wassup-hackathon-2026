import "./render-support.mjs";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import ts from "typescript";
import { React, findAll } from "./lib/hook-runtime.mjs";
const { suggestCountry } = await import("../src/lib/country-match.ts");

const source = await readFile(new URL("../src/components/op/business/business-check.tsx", import.meta.url), "utf8");
const handlers = source.slice(source.indexOf("  const applySuggestion ="), source.indexOf('\n  return (\n    <div className="biz">'));
const js = ts.transpileModule(handlers, { fileName: "country.tsx", compilerOptions: { target: ts.ScriptTarget.ES2022, jsx: ts.JsxEmit.React } }).outputText;
const words = (n) => n == null || typeof n === "boolean" ? "" : Array.isArray(n) ? n.map(words).join("") : typeof n === "object" ? words(n.props?.children) : String(n);

function error(fid, typed) {
  const updates = [];
  const suggestion = suggestCountry(typed);
  const errors = { [fid]: suggestion ? `Not on the list. Did you mean ${suggestion}?` : "Choose a country from the list." };
  const fieldError = new Function("React", "errors", "id", "setAssembly", "clear", "setPart", "document", js + ";return fieldError;")(
    React, errors, "form", (country) => updates.push(["assembly", country]), (id) => updates.push(["clear", id]), (i, field, country) => updates.push([i, field, country]), { getElementById: (id) => ({ focus: () => updates.push(["focus", id]) }) },
  );
  return { tree: fieldError(fid), updates };
}

test("the existing part-country suggestion stays explicit, clickable and targeted", () => {
  const { tree, updates } = error("form-p2-country", "Tailand");
  const [button] = findAll(tree, (e) => e.type === "button");
  assert.match(words(tree), /Did you mean Thailand\?/);
  assert.equal(button.props.type, "button");
  assert.equal(tree.props.id, "form-p2-country-err");
  assert.equal(tree.props["aria-live"], "polite");
  button.props.onClick();
  assert.deepEqual(updates, [[2, "country", "Thailand"], ["focus", "form-p2-country"]]);
});

test("the existing assembly suggestion changes only the assembly field and clears its error", () => {
  const { tree, updates } = error("form-assembly", "Singapor");
  findAll(tree, (e) => e.type === "button")[0].props.onClick();
  assert.deepEqual(updates, [["assembly", "Singapore"], ["clear", "form-assembly"], ["focus", "form-assembly"]]);
});

test("unknown and ambiguous countries do not expose a correction button", () => {
  for (const typed of ["Mars", "Aigeria", "中囯"]) {
    const { tree, updates } = error("form-p0-country", typed);
    assert.equal(findAll(tree, (e) => e.type === "button").length, 0);
    assert.equal(words(tree), "Choose a country from the list.");
    assert.deepEqual(updates, []);
  }
});
