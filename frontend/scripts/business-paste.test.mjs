import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import ts from "typescript";

// Execute the component's paste handler with its real helper, without mounting
// unrelated authentication, uploads or prediction effects.
const source = await readFile(new URL("../src/components/op/business/business-check.tsx", import.meta.url), "utf8");
const handler = source.slice(source.indexOf("  const pasteRows ="), source.indexOf("  const removePart ="));
const js = ts.transpileModule(handler, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
const blank = () => ({ name: "", country: "" });
async function paste(parts, text, { row = 0, field = "name", selection = [0, 0], needsCodes = false } = {}) {
  const original = structuredClone(parts);
  let result = parts;
  let note = null;
  let prevented = false;
  let focus = null;
  const helper = /pasteIntoParts/.test(handler) ? (await import("../src/lib/paste-parts.ts")).pasteIntoParts : undefined;
  const run = new Function("parts", "setParts", "setErrors", "setProblem", "setPasteNote", "PARTS_MAX", "PART_MAX", "blank", "pasteIntoParts", "needsCodes", "id", "setTimeout", "document", js + "; return pasteRows;")(
    parts, (v) => { result = typeof v === "function" ? v(result) : v; }, () => {}, () => {}, (v) => { note = v; }, 40, 120, blank, helper, needsCodes, "form", (fn) => fn(), { getElementById: (id) => ({ focus: () => { focus = id; } }) },
  );
  run(row, field, { clipboardData: { getData: () => text }, currentTarget: { selectionStart: selection[0], selectionEnd: selection[1] }, preventDefault: () => { prevented = true; } });
  assert.deepEqual(parts, original, "the original rows are not mutated");
  return { parts: result, note, prevented, focus };
}

test("business paste inserts at the selection and preserves occupied rows and other fields", async () => {
  const r = await paste([{ name: "Big old fan", country: "China", hs: "8501" }, { name: "Existing", country: "India", hs: "8502" }], "motor\nGear", { selection: [4, 7] });
  assert.deepEqual(r.parts, [{ name: "Big motor fan", country: "China", hs: "8501" }, { name: "Gear", country: "" }, { name: "Existing", country: "India", hs: "8502" }]);
  assert.equal(r.prevented, true);
  assert.equal(r.focus, "form-p1-name");
});

test("business paste joins only connective wrapped names, including within existing text", async () => {
  const r = await paste([{ name: "Big  assembly", country: "Japan" }], "Motor\nwith fan", { selection: [4, 4] });
  assert.equal(r.parts[0].name, "Big Motor with fan assembly");
  assert.equal(r.parts.length, 1);
  assert.deepEqual((await paste([blank(), blank()], "screws\nbolts")).parts.map((p) => p.name), ["screws", "bolts"]);
  assert.deepEqual((await paste([blank(), blank()], "Thailand\nvietnam", { field: "country" })).parts.map((p) => p.country), ["Thailand", "vietnam"]);
});

test("business paste reports leftovers without replacing any occupied row at the cap", async () => {
  const parts = Array.from({ length: 40 }, (_, i) => ({ name: `Existing ${i}`, country: "India" }));
  const r = await paste(parts, "Motor\tChina\nGear\tJapan", { row: 39 });
  assert.deepEqual(r.parts, parts);
  assert.match(r.note, /Added 0 of 2/);
  assert.match(r.note, /Motor, Gear/);
  assert.match(source, /pasteNote && <p role="status"/);
});

test("business paste handles quoted newlines and the optional tariff column", async () => {
  const r = await paste([blank(), blank()], '"Motor\nBig fan"\tChina\t8501\nGear\tJapan\t8502', { needsCodes: true });
  assert.deepEqual(r.parts, [{ name: "Motor Big fan", country: "China", hs: "8501" }, { name: "Gear", country: "Japan", hs: "8502" }]);
});

test("editing or removing a part clears the paste status without clearing it through generic errors", () => {
  const changes = source.slice(source.indexOf("  const setPart ="), source.indexOf("  // Enter in the parts table"));
  const js = ts.transpileModule(changes, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
  let note = "These pasted lines were not added: Gear.";
  let parts = [{ name: "Motor", country: "China" }, { name: "Gear", country: "Japan" }];
  const handlers = new Function("setPasteNote", "clear", "setParts", "setErrors", "setProblem", "id", js + ";return {setPart, removePart};")(
    (v) => { note = v; }, () => {}, (fn) => { parts = fn(parts); }, () => {}, () => {}, "form",
  );
  handlers.setPart(0, "name", "Motor with fan");
  assert.equal(note, null, "a field edit dismisses the old paste status");
  assert.equal(parts[0].name, "Motor with fan");
  note = "These pasted lines were not added: Cap.";
  handlers.removePart(1);
  assert.equal(note, null, "removing a row dismisses the old paste status");
  assert.equal(parts.length, 1);
  const clear = source.slice(source.indexOf("  const clear ="), source.indexOf("  const setPart ="));
  assert.doesNotMatch(clear, /setPasteNote/, "generic error clearing must not dismiss a newly produced paste status");
});

test("business plain single-line paste stays native", async () => {
  const parts = [{ name: "Existing", country: "India" }];
  const r = await paste(parts, "Motor");
  assert.equal(r.prevented, false);
  assert.deepEqual(r.parts, parts);
});
