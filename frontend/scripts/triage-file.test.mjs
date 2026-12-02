import assert from "node:assert/strict";
import { deflateRawSync } from "node:zlib";
import { test } from "node:test";
import { fileKind, fileProblem, inspectCsv, inspectRows, inspectXlsxRows, serverUnreadable } from "../src/lib/triage-csv.ts";
import { xlsxRows } from "../src/lib/xlsx-rows.ts";

// #1206: say what to change before anything is sent.
test("a picture or other file type is refused with what to save instead", () => {
  assert.equal(fileProblem({ name: "x.png", type: "image/png" }), "Save your product list as .csv or .xlsx");
  assert.equal(fileProblem({ name: "list.xls", type: "application/vnd.ms-excel" }), "Save your product list as .csv or .xlsx");
  assert.equal(fileProblem({ name: "list.pdf", type: "application/pdf" }), "Save your product list as .csv or .xlsx");
});

test("csv and xlsx files pass the type check, by name or by type", () => {
  assert.equal(fileProblem({ name: "a.CSV", type: "" }), null);
  assert.equal(fileProblem({ name: "a.xlsx", type: "" }), null);
  assert.equal(fileProblem({ name: "export", type: "text/csv" }), null);
});

test("an empty csv says to add a header row and products", () => {
  for (const text of ["", "\n\n", "   \n"]) {
    assert.deepEqual(inspectCsv(text), { error: "Add one row per product below a header row" });
  }
});

test("a header with no product rows says the same", () => {
  assert.deepEqual(inspectCsv("name,description\n"), { error: "Add one row per product below a header row" });
});

test("a missing description column names the column and the columns the file has", () => {
  assert.deepEqual(inspectCsv("product,stuff\nWidget,x"), { error: 'Add a "description" column. Your file has: product, stuff' });
});

test("a long list of columns is cut short", () => {
  const cols = Array.from({ length: 12 }, (_, i) => `c${i}`);
  const r = inspectCsv(`${cols.join(",")}\n${cols.join(",")}`);
  assert.match(r.error, /^Add a "description" column\. Your file has: c0, c1, c2, c3, c4, c5, c6, c7 and 4 more$/);
});

test("a valid csv gives its rows", () => {
  assert.deepEqual(inspectCsv("name,description\nWidget,Made in Thailand"), { rows: [{ name: "Widget", facts: "Made in Thailand", date: "", row: 2, market: "us" }] });
});

test("inspectRows takes parsed sheet rows", () => {
  assert.deepEqual(inspectRows([]), { error: "Add one row per product below a header row" });
  assert.equal(inspectRows([["Product", "Description"], ["A", "b"]]).rows.length, 1);
});

// A minimal .xlsx: a zip of the three parts a reader needs.
function crc32(b) {
  let c, crc = ~0;
  for (const x of b) {
    c = (crc ^ x) & 0xff;
    for (let k = 0; k < 8; k++) c = c & 1 ? (c >>> 1) ^ 0xedb88320 : c >>> 1;
    crc = (crc >>> 8) ^ c;
  }
  return ~crc >>> 0;
}
function zip(files, { store = false } = {}) {
  const locals = [], central = [];
  let off = 0;
  const list = Array.isArray(files) ? files : Object.entries(files);
  for (const [name, text] of list) {
    const raw = Buffer.from(text), data = store ? raw : deflateRawSync(raw), n = Buffer.from(name);
    const l = Buffer.alloc(30);
    l.writeUInt32LE(0x04034b50, 0); l.writeUInt16LE(20, 4); l.writeUInt16LE(store ? 0 : 8, 8);
    l.writeUInt32LE(crc32(raw), 14); l.writeUInt32LE(data.length, 18); l.writeUInt32LE(raw.length, 22); l.writeUInt16LE(n.length, 26);
    const c = Buffer.alloc(46);
    c.writeUInt32LE(0x02014b50, 0); c.writeUInt16LE(20, 4); c.writeUInt16LE(20, 6); c.writeUInt16LE(store ? 0 : 8, 10);
    c.writeUInt32LE(crc32(raw), 16); c.writeUInt32LE(data.length, 20); c.writeUInt32LE(raw.length, 24); c.writeUInt16LE(n.length, 28); c.writeUInt32LE(off, 42);
    locals.push(l, n, data); central.push(c, n);
    off += 30 + n.length + data.length;
  }
  const cd = Buffer.concat(central), end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(list.length, 8); end.writeUInt16LE(list.length, 10);
  end.writeUInt32LE(cd.length, 12); end.writeUInt32LE(off, 16);
  return new Uint8Array(Buffer.concat([...locals, cd, end]));
}
const book = `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="A" sheetId="1" r:id="rId7"/></sheets></workbook>`;
const rels = `<Relationships><Relationship Id="rId7" Type="x/worksheet" Target="worksheets/data.xml"/></Relationships>`;
const files = (sheet, extra = {}) => ({ "xl/workbook.xml": book, "xl/_rels/workbook.xml.rels": rels, "xl/worksheets/data.xml": sheet, ...extra });

test("xlsxRows reads shared strings, inline strings, numbers and skipped cells", async () => {
  const sheet = `<worksheet><sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" t="inlineStr"><is><t>Description</t></is></c></row>
    <row r="2"><c r="A2" t="s"><v>1</v></c><c r="B2"><v>42</v></c><c r="C2" t="str"><v>Made &amp; sold</v></c></row>
  </sheetData></worksheet>`;
  const sst = `<sst><si><t>Product</t></si><si><r><t>Heat </t></r><r><t>gun</t></r></si></sst>`;
  for (const store of [false, true]) {
    const rows = await xlsxRows(zip(files(sheet, { "xl/sharedStrings.xml": sst }), { store }));
    assert.deepEqual(rows.map((r) => r.cells), [["Product", "", "Description"], ["Heat gun", "42", "Made & sold"]]);
  }
});

test("an xlsx with only a header row is reported as having no products", async () => {
  const rows = await xlsxRows(zip(files(`<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row></sheetData></worksheet>`)));
  assert.deepEqual(inspectRows(rows), { error: "Add one row per product below a header row" });
});

test("xlsxRows reads the real sample workbook's first sheet", async () => {
  const { readFile } = await import("node:fs/promises");
  const rows = await xlsxRows(new Uint8Array(await readFile(new URL("../public/samples/heatgun-bom.xlsx", import.meta.url))));
  assert.deepEqual(rows[0].cells.slice(0, 4), ["Line", "Part no.", "Type", "Name"]);
  assert.ok(rows.length > 5);
});

test("a file that is not a workbook is rejected with a plain message", async () => {
  for (const bytes of [new Uint8Array(0), new TextEncoder().encode("not a zip at all"), zip({ "a.txt": "x" })]) {
    await assert.rejects(xlsxRows(bytes), (e) => e.message === "We could not read this Excel file. Save it again as .xlsx and try once more");
  }
});

const FAIL = "We could not read this Excel file. Save it again as .xlsx and try once more";
const sheetOf = `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c></row></sheetData></worksheet>`;

test("a zip that inflates past its stated size is refused (zip bomb)", async () => {
  const bytes = zip(files(sheetOf + " ".repeat(1 << 20)));
  const v = new DataView(bytes.buffer);
  // Lie in the central directory: say the sheet is 100 bytes when inflated.
  for (let i = 0; i < bytes.length - 4; i++) {
    if (v.getUint32(i, true) === 0x02014b50 && new TextDecoder().decode(bytes.subarray(i + 46, i + 46 + 22)) === "xl/worksheets/data.xml") v.setUint32(i + 24, 100, true);
  }
  await assert.rejects(xlsxRows(bytes), (e) => e.message === FAIL);
});

test("a part claiming a huge size or an offset outside the file is refused", async () => {
  for (const [field, value] of [[24, 0x7fffffff], [42, 0x00ffffff], [20, 0x00ffffff]]) {
    const bytes = zip(files(sheetOf));
    const v = new DataView(bytes.buffer);
    for (let i = 0; i < bytes.length - 4; i++) if (v.getUint32(i, true) === 0x02014b50) v.setUint32(i + field, value, true);
    await assert.rejects(xlsxRows(bytes), (e) => e.message === FAIL, `field ${field}`);
  }
});

test("a zip with a repeated part name is refused", async () => {
  const bytes = zip([...Object.entries(files(sheetOf)), ["xl/worksheets/data.xml", sheetOf]]);
  await assert.rejects(xlsxRows(bytes), (e) => e.message === FAIL);
});

test("a file over the size cap is refused", async () => {
  await assert.rejects(xlsxRows(new Uint8Array(6 << 20)), (e) => e.message === FAIL);
});

test("only a masked 400 invalid_input is reworded; privacy refusals keep their own text", () => {
  const masked = "the request could not be completed safely";
  assert.match(serverUnreadable({ status: 400, code: "invalid_input", message: masked }), /header row, a description column/);
  assert.equal(serverUnreadable({ status: 422, code: "privacy_blocked", message: masked }), null);
  assert.equal(serverUnreadable({ status: 503, code: "privacy_unavailable", message: masked }), null);
  assert.equal(serverUnreadable({ status: 400, code: "invalid_input", message: "give 1 to 20 products (got 30)" }), null);
});

// Review blockers on #1206.
const cell = (r, t) => `<c r="${r}" t="inlineStr"><is><t>${t}</t></is></c>`;
const book2 = (sheets) => `<workbook xmlns:r="x"><sheets>${sheets}</sheets></workbook>`;

test("the first visible sheet is read, as the server does; hidden and veryHidden are skipped", async () => {
  const wb = book2(`<sheet name="H" sheetId="1" state="hidden" r:id="rId1"/><sheet name="V" sheetId="2" state="veryHidden" r:id="rId2"/><sheet name="S" sheetId="3" r:id="rId3"/>`);
  const rl = `<Relationships>${[1, 2, 3].map((i) => `<Relationship Id="rId${i}" Target="worksheets/s${i}.xml"/>`).join("")}</Relationships>`;
  const sh = (t) => `<worksheet><sheetData><row r="1">${cell("A1", t)}</row></sheetData></worksheet>`;
  const rows = await xlsxRows(zip({ "xl/workbook.xml": wb, "xl/_rels/workbook.xml.rels": rl, "xl/worksheets/s1.xml": sh("hidden"), "xl/worksheets/s2.xml": sh("very"), "xl/worksheets/s3.xml": sh("shown") }));
  assert.deepEqual(rows.map((r) => r.cells), [["shown"]]);
});

test("a workbook with no visible sheet is refused", async () => {
  const wb = book2(`<sheet name="H" sheetId="1" state="hidden" r:id="rId7"/>`);
  await assert.rejects(xlsxRows(zip({ "xl/workbook.xml": wb, "xl/_rels/workbook.xml.rels": rels, "xl/worksheets/data.xml": sheetOf })), (e) => e.message === FAIL);
});

test("hidden rows and hidden columns are dropped, columns close up", async () => {
  const sheet = `<worksheet><cols><col min="2" max="2" hidden="1"/></cols><sheetData>
    <row r="1">${cell("A1", "name")}${cell("B1", "secret")}${cell("C1", "description")}</row>
    <row r="2" hidden="1">${cell("A2", "gone")}${cell("C2", "gone")}</row>
    <row r="3">${cell("A3", "Kettle")}${cell("B3", "x")}${cell("C3", "Made in Thailand")}</row></sheetData></worksheet>`;
  assert.deepEqual((await xlsxRows(zip(files(sheet)))).map((r) => r.cells), [["name", "description"], ["Kettle", "Made in Thailand"]]);
});

test("more rows or columns than the server reads are refused", async () => {
  const many = `<worksheet><sheetData>${Array.from({ length: 1002 }, (_, i) => `<row r="${i + 1}">${cell("A" + (i + 1), "x")}</row>`).join("")}</sheetData></worksheet>`;
  await assert.rejects(xlsxRows(zip(files(many))), (e) => e.message === FAIL);
  const wide = `<worksheet><sheetData><row r="1">${cell("A1", "name")}${cell("BN1", "far")}</row></sheetData></worksheet>`;
  await assert.rejects(xlsxRows(zip(files(wide))), (e) => e.message === FAIL);
});

test("an empty shared string still takes its index, and phonetic text is left out", async () => {
  const sst = `<sst><si/><si><t>Real</t><rPh sb="0" eb="1"><t>ふりがな</t></rPh></si><si><t/></si></sst>`;
  const sheet = `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>1</v></c><c r="B1" t="s"><v>0</v></c><c r="C1" t="s"><v>2</v></c></row></sheetData></worksheet>`;
  assert.deepEqual((await xlsxRows(zip(files(sheet, { "xl/sharedStrings.xml": sst })))).map((r) => r.cells), [["Real", "", ""]]);
  const sheet2 = `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>3</v></c></row></sheetData></worksheet>`;
  assert.deepEqual((await xlsxRows(zip(files(sheet2, { "xl/sharedStrings.xml": `<sst><si/><si/><si/><si><t>Fourth</t></si></sst>` })))).map((r) => r.cells), [["", "Fourth"]]);
});

test("hostile unclosed markup is read in linear time", async () => {
  const sheet = `<worksheet><sheetData>${"<row ".repeat(200000)}`;
  const t = Date.now();
  await xlsxRows(zip(files(sheet))).catch(() => {});
  assert.ok(Date.now() - t < 3000);
});

test("a spreadsheet whose descriptions are all blank says to add them, not 'Check 0'", () => {
  const r = inspectXlsxRows([["name", "description"], ["A", ""], ["B", "  "]]);
  assert.deepEqual(r, { error: 'Add a description to each product row' });
  assert.deepEqual(inspectXlsxRows([["name", "description"], ["A", ""], ["B", "x"]]).rows.map((x) => x.name), ["B"]);
});

test("a CSV with a quote that never closes is refused before sending", () => {
  assert.match(inspectCsv('name,description\n"Widget,Made in Thailand\nB,c').error, /quote/i);
  assert.ok(inspectCsv('name,description\n"Wid,get",ok').rows);
});

test("the file kind follows the extension, then the MIME type", () => {
  const x = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
  assert.equal(fileKind({ name: "a.xlsx", type: "" }), "xlsx");
  assert.equal(fileKind({ name: "a.csv", type: x }), "csv");
  assert.equal(fileKind({ name: "download", type: x }), "xlsx");
  assert.equal(fileKind({ name: "download", type: "text/csv" }), "csv");
  assert.equal(fileKind({ name: "x.png", type: "image/png" }), null);
});

test("a browser that cannot inflate says so instead of sending the file unchecked", async () => {
  const real = globalThis.DecompressionStream;
  try {
    globalThis.DecompressionStream = function () { throw new TypeError("unsupported format"); };
    await assert.rejects(xlsxRows(zip(files(sheetOf))), (e) => /can't check Excel files/.test(e.message) && /\.csv/.test(e.message));
    delete globalThis.DecompressionStream;
    await assert.rejects(xlsxRows(zip(files(sheetOf))), (e) => /can't check Excel files/.test(e.message));
  } finally {
    globalThis.DecompressionStream = real;
  }
});


test("worksheet row metadata survives leading gaps, hidden rows and blank rows", async () => {
  const sheet = `<worksheet><sheetData>
    <row r="4">${cell("A4", "name")}${cell("B4", "description")}${cell("C4", "market")}</row>
    <row r="5" hidden="1">${cell("A5", "hidden")}${cell("B5", "x")}</row>
    <row r="8">${cell("A8", "blank description")}</row>
    <row r="9"/>
    <row r="12">${cell("A12", "Widget")}${cell("B12", "steel")}${cell("C12", "canda")}</row>
    </sheetData></worksheet>`;
  const result = inspectXlsxRows(await xlsxRows(zip(files(sheet))));
  assert.deepEqual(result.rows.map((r) => r.row), [12]);
  assert.match(result.rows[0].marketError, /canda/);
});

test("CSV row numbers are records, not physical lines in quoted descriptions", async () => {
  const { preview, marketProblems } = await import("../src/lib/triage-csv.ts");
  const rows = preview('name,description,market\nA,"two\nlines",ca\n\n,,\nB,steel,canda');
  assert.deepEqual(rows.map((r) => r.row), [2, 5]);
  assert.deepEqual(marketProblems(rows).map((r) => r.row), [5]);
});

test("a CSV whose descriptions are all blank is refused before sending", () => {
  assert.match(inspectCsv("name,description\nA,\nB,  ").error, /description/);
});

test("CSV malformed quotes are refused", () => {
  for (const s of ['name,description\nA,st"eel', 'name,description\nA,"steel"junk']) {
    assert.ok(inspectCsv(s).error, s);
  }
});

test("page invalidates older file reads and still sends Excel as the original file", async () => {
  const { readFileSync } = await import("node:fs");
  const src = readFileSync(new URL("../src/components/op/screens/triage-page.tsx", import.meta.url), "utf8");
  assert.match(src, /const mine = \+\+picked.current/);
  assert.match(src, /if \(mine !== picked.current\) return/);
  assert.match(src, /picked.current\+\+/);
  assert.match(src, /rows && !asFile/);
  assert.match(src, /api.batch\(file,/);
  assert.match(src, /!rows/);
  assert.match(src, /Row \$\{r.row\}/);
});


test("failed preview replaces reading status and each product exposes its market", async () => {
  const { readFileSync } = await import("node:fs");
  const src = readFileSync(new URL("../src/components/op/screens/triage-page.tsx", import.meta.url), "utf8");
  assert.match(src, /fileProblem \? \([\s\S]*?role="alert"[\s\S]*?fileProblem[\s\S]*?\) : rows \?/);
  assert.match(src, /Market: \{marketOf\(r.market\).name\}/);
  assert.match(src, /r.marketError/);
});


test("CSV accepts Go reader ragged records and leading whitespace before quotes", () => {
  for (const body of ['A,steel,extra', 'A,steel,', 'A,  "steel"', 'A,\t"steel"', 'A,\u2003"steel"']) {
    const result = inspectCsv(`name,description\n${body}`);
    assert.equal(result.error, undefined, body);
    assert.equal(result.rows[0].facts, "steel");
  }
  const result = inspectCsv("name,description,date\nA,steel\nB");
  assert.equal(result.error, undefined);
  assert.equal(result.rows[1].facts, "");
});

test("sample fetch owns a generation before awaiting and cannot replace a newer pick", async () => {
  const { readFileSync } = await import("node:fs");
  const src = readFileSync(new URL("../src/components/op/screens/triage-page.tsx", import.meta.url), "utf8");
  const load = src.slice(src.indexOf("const loadSample"), src.indexOf("const run"));
  assert.ok(load.indexOf("++picked.current") < load.indexOf("await fetch") && load.includes("++picked.current"));
  assert.match(load, /mine !== picked.current/);
  assert.ok(load.indexOf("mine !== picked.current") > load.indexOf("await r.blob"));
});
