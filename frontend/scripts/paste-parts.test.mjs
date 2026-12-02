import assert from "node:assert/strict";
import { test } from "node:test";
import { pasteIntoParts, pasteLines } from "../src/lib/paste-parts.ts";

const blank = () => ({ name: "", country: "" });
const rows = (n) => Array.from({ length: n }, blank);
const opts = { max: 40, nameMax: 120, hs: false };
const at = (text, parts = rows(3), row = 0, field = "name", sel = [0, 0], o = opts) => pasteIntoParts(parts, row, field, text, sel, o);

// Heuristic (#1205): a pasted block is a column of cells (one row per line),
// except that one break inside a single part name is a wrapped name and is
// joined with a space. A break is a wrap only when the text is exactly two
// lines, has no trailing break, and the second line starts with a connecting
// word (with, of, and, for ...). Country lists are never joined. A cell quoted
// the way spreadsheets quote multi-line cells is always one cell.

test("one break inside a name is joined with a space", () => {
  assert.deepEqual(pasteLines("Motor\nwith fan"), [{ name: "Motor with fan" }]);
  assert.deepEqual(pasteLines("Motor\r\nwith fan"), [{ name: "Motor with fan" }]);
  const r = at("Motor\nwith fan");
  assert.equal(r.parts[0].name, "Motor with fan");
  assert.equal(r.parts.length, 3);
});

test("a column of cells fills one row per line", () => {
  const r = at("Motor\nGear\nHousing");
  assert.deepEqual(r.parts.map((p) => p.name), ["Motor", "Gear", "Housing"]);
  assert.deepEqual(at("Motor\nGear").parts.map((p) => p.name), ["Motor", "Gear", ""]);
});

test("CRLF, a trailing line break and blank lines make no empty rows", () => {
  assert.deepEqual(at("Motor\r\nGear\r\n").parts.map((p) => p.name), ["Motor", "Gear", ""]);
  assert.deepEqual(at("Motor\n\n  \nGear\n\n").parts.map((p) => p.name), ["Motor", "Gear", ""]);
  // two cells copied from a spreadsheet end with a break: rows, not a wrap
  assert.deepEqual(at("Motor\nwith fan\n").parts.map((p) => p.name), ["Motor", "with fan", ""]);
  assert.equal(at("Motor\n\n"), null);
});

test("a quoted multi-line cell is one cell", () => {
  assert.deepEqual(pasteLines('"Motor\nBig fan"\nGear'), [{ name: "Motor Big fan" }, { name: "Gear" }]);
  assert.deepEqual(pasteLines('"say ""hi"""\nGear'), [{ name: 'say "hi"' }, { name: "Gear" }]);
});

test("a plain single line is left to the browser", () => {
  assert.equal(at("Motor"), null);
  assert.equal(at("Motor\n"), null);
  assert.equal(at("  "), null);
});

test("tab columns fill the name and country of each row", () => {
  const r = at("Motor\tChina\nGear\tJapan\r\n");
  assert.deepEqual(r.parts, [{ name: "Motor", country: "China" }, { name: "Gear", country: "Japan" }, blank()]);
  const one = at("Motor\tChina");
  assert.deepEqual(one.parts[0], { name: "Motor", country: "China" });
});

test("the tariff column is used only where the form asks for it", () => {
  const text = "Motor\tChina\t8501.10";
  assert.equal(at(text).parts[0].hs, undefined);
  assert.equal(at(text, rows(3), 0, "name", [0, 0], { ...opts, hs: true }).parts[0].hs, "8501.10");
});

test("the first line is inserted at the cursor and keeps the text around it", () => {
  const parts = [{ name: "Big  fan", country: "China" }, blank()];
  const r = at("motor\nGear", parts, 0, "name", [4, 4]);
  assert.equal(r.parts[0].name, "Big motor fan");
  assert.equal(r.parts[0].country, "China");
  assert.equal(r.parts[1].name, "Gear");
});

test("rows below keep their other fields; filled rows are never overwritten", () => {
  const parts = [blank(), { name: "", country: "Japan" }, { name: "Existing", country: "India" }, blank()];
  const r = at("A\nB\nC", parts);
  assert.deepEqual(r.parts, [
    { name: "A", country: "" },
    { name: "B", country: "Japan" },
    { name: "C", country: "" },
    { name: "Existing", country: "India" },
    blank(),
  ]);
});

test("a tab row whose country would replace an existing one goes to its own row", () => {
  const parts = [{ name: "", country: "India" }];
  const r = at("Motor\tChina", parts);
  assert.deepEqual(r.parts, [{ name: "", country: "India" }, { name: "Motor", country: "China" }]);
});

test("country paste fills the country column and keeps the names", () => {
  const parts = [{ name: "Motor", country: "" }, { name: "Gear", country: "" }, { name: "Cap", country: "Peru" }];
  const r = at("China\nJapan\nChile", parts, 0, "country");
  assert.deepEqual(r.parts.map((p) => `${p.name}|${p.country}`), ["Motor|China", "Gear|Japan", "|Chile", "Cap|Peru"]);
  assert.equal(at('"United\nStates"\nChile', rows(2), 0, "country").parts[0].country, "United States");
});

test("pasting past the 40-part limit adds what fits and says what was left out", () => {
  const parts = rows(38);
  const text = Array.from({ length: 6 }, (_, i) => `Part ${i + 1}`).join("\n");
  const r = at(text, parts, 37);
  assert.equal(r.parts.length, 40);
  assert.equal(r.parts[39].name, "Part 3");
  assert.match(r.note, /3 of 6/);
  assert.match(r.note, /40/);
  assert.match(r.note, /Part 4/);
  assert.equal(at("A\nB", rows(3)).note, null);
});

test("long names are cut to the field length and the cursor goes to the last row", () => {
  const r = at("x".repeat(200) + "\nB", rows(2), 0, "name", [0, 0], { ...opts, nameMax: 120 });
  assert.equal(r.parts[0].name.length, 120);
  assert.deepEqual(r.focus, { row: 1, field: "name" });
});

test("a paste replaces the selected text", () => {
  const r = at("Motor\nGear", [{ name: "old text", country: "" }, blank()], 0, "name", [0, 8]);
  assert.equal(r.parts[0].name, "Motor");
});

test("lowercase parts and countries are rows, not a wrapped name", () => {
  assert.deepEqual(at("screws\nbolts").parts.map((p) => p.name), ["screws", "bolts", ""]);
  assert.deepEqual(at("Motor\nand fan").parts[0].name, "Motor and fan");
  assert.deepEqual(at("Thailand\nvietnam", rows(3), 0, "country").parts.map((p) => p.country), ["Thailand", "vietnam", ""]);
});

test("an insert never cuts the text already in the field", () => {
  const tail = "END";
  const v = "x".repeat(100) + tail;
  const r = at("y".repeat(50) + "\nGear", [{ name: v, country: "" }, blank()], 0, "name", [100, 100], { ...opts, nameMax: 120 });
  assert.ok(r.parts[0].name.endsWith(tail));
  assert.equal(r.parts[0].name.length, 120);
  assert.match(r.note, /cut/);
  const full = at("y\nGear", [{ name: "z".repeat(120), country: "" }, blank()], 0, "name", [5, 5]);
  assert.equal(full.parts[0].name, "z".repeat(120));
});

test("cells that are not used are reported, not dropped silently", () => {
  assert.match(at("Motor\tChina\t8501.10\tx\nGear\tJapan", rows(3), 0, "name", [0, 0], { ...opts, hs: true }).note, /1 extra cell was not used/);
  assert.match(at("Motor\tChina\t8501.10").note, /1 extra cell/);
  assert.match(at("China\tx\nJapan", rows(3), 0, "country").note, /extra cell/);
  assert.equal(at("Motor\tChina").note, null);
});

test("a paste that adds nothing changes nothing", () => {
  const parts = rows(40);
  parts[39] = { name: "kept", country: "India" };
  const r = at("M\tChina\nN\tJapan", parts, 39);
  assert.equal(r.changed, false);
  assert.equal(r.parts, parts);
  assert.match(r.note, /Added 0 of 2/);
});
