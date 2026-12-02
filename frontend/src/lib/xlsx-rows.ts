// Reads the first visible sheet of an .xlsx into rows of text, so the triage
// page can check the header before sending (#1206). It follows what the
// server reads (backend/internal/bom): hidden sheets, rows and columns are
// skipped, and the same row and column caps apply. An .xlsx is a zip of XML
// parts; the browser's DecompressionStream inflates them, so no library is
// needed. The server still parses the file for real.

const FAIL = "We could not read this Excel file. Save it again as .xlsx and try once more";
export const NO_INFLATE = "This browser can't check Excel files. Save your list as .csv instead";

// Bounds against hostile files: a small zip can inflate to gigabytes, or claim
// sizes and offsets outside itself.
const MAX_FILE = 5 << 20;
const MAX_ENTRIES = 200;
const MAX_PART = 16 << 20;
const MAX_TOTAL = 32 << 20;
const MAX_ROWS = 1000;
const MAX_COLS = 64;

type Entry = { method: number; size: number; offset: number; outSize: number };

// Older Safari and Firefox lack "deflate-raw"; say so rather than guess.
function inflater(): TransformStream<Uint8Array, Uint8Array> {
  try {
    return new DecompressionStream("deflate-raw") as unknown as TransformStream<Uint8Array, Uint8Array>;
  } catch {
    throw new Error(NO_INFLATE);
  }
}

// Inflates at most `limit` bytes; more means the file is hostile or broken.
async function inflate(data: Uint8Array, limit: number): Promise<Uint8Array> {
  const reader = new Blob([data as BlobPart]).stream().pipeThrough(inflater()).getReader();
  const chunks: Uint8Array[] = [];
  let n = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    n += value.length;
    if (n > limit) {
      await reader.cancel();
      throw new Error(FAIL);
    }
    chunks.push(value);
  }
  const out = new Uint8Array(n);
  let at = 0;
  for (const c of chunks) {
    out.set(c, at);
    at += c.length;
  }
  return out;
}

function entries(b: Uint8Array): Map<string, Entry> {
  const v = new DataView(b.buffer, b.byteOffset, b.byteLength);
  let end = -1;
  for (let i = b.length - 22; i >= Math.max(0, b.length - 22 - 65535); i--) {
    if (v.getUint32(i, true) === 0x06054b50) {
      end = i;
      break;
    }
  }
  if (end < 0) throw new Error(FAIL);
  const count = v.getUint16(end + 10, true);
  if (count > MAX_ENTRIES) throw new Error(FAIL);
  const map = new Map<string, Entry>();
  let p = v.getUint32(end + 16, true);
  for (let i = 0; i < count; i++) {
    if (p + 46 > b.length || v.getUint32(p, true) !== 0x02014b50) throw new Error(FAIL);
    const n = v.getUint16(p + 28, true);
    const name = new TextDecoder().decode(b.subarray(p + 46, p + 46 + n));
    // A repeated name could show the checker one part and the server another.
    if (map.has(name)) throw new Error(FAIL);
    const e = { method: v.getUint16(p + 10, true), size: v.getUint32(p + 20, true), offset: v.getUint32(p + 42, true), outSize: v.getUint32(p + 24, true) };
    if (e.size === 0xffffffff || e.outSize === 0xffffffff || e.offset === 0xffffffff || e.outSize > MAX_PART) throw new Error(FAIL);
    map.set(name, e);
    p += 46 + n + v.getUint16(p + 30, true) + v.getUint16(p + 32, true);
  }
  return map;
}

async function part(b: Uint8Array, map: Map<string, Entry>, name: string, budget: { left: number }): Promise<string | null> {
  const e = map.get(name);
  if (!e) return null;
  budget.left -= e.outSize;
  if (budget.left < 0) throw new Error(FAIL);
  const v = new DataView(b.buffer, b.byteOffset, b.byteLength);
  if (e.offset + 30 > b.length || v.getUint32(e.offset, true) !== 0x04034b50) throw new Error(FAIL);
  const start = e.offset + 30 + v.getUint16(e.offset + 26, true) + v.getUint16(e.offset + 28, true);
  if (start + e.size > b.length) throw new Error(FAIL);
  const data = b.subarray(start, start + e.size);
  const raw = e.method === 0 ? data : e.method === 8 ? await inflate(data, e.outSize) : null;
  if (!raw || raw.length !== e.outSize || raw.length > MAX_PART) throw new Error(FAIL);
  return new TextDecoder().decode(raw);
}

const unescape = (s: string) =>
  s.replace(/&(#x[0-9a-f]+|#\d+|amp|lt|gt|quot|apos);/gi, (_, e: string) => {
    if (e[0] !== "#") return { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'" }[e.toLowerCase()] ?? "";
    const n = e[1].toLowerCase() === "x" ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10);
    return Number.isFinite(n) && n >= 0 && n <= 0x10ffff ? String.fromCodePoint(n) : "";
  });

type El = { attrs: string; body: string };

// Each <name ...> element in order, found with indexOf so a hostile file with
// unclosed or repeated markup is read in one linear pass (no regex backtracking).
function* elements(xml: string, name: string): Generator<El> {
  const open = `<${name}`;
  const close = `</${name}>`;
  let at = 0;
  for (;;) {
    const i = xml.indexOf(open, at);
    if (i < 0) return;
    const after = xml[i + open.length];
    if (after !== " " && after !== ">" && after !== "/" && after !== "\n" && after !== "\t" && after !== "\r") {
      at = i + open.length;
      continue;
    }
    const gt = xml.indexOf(">", i);
    if (gt < 0) return;
    const attrs = xml.slice(i + open.length, gt);
    if (xml[gt - 1] === "/") {
      yield { attrs, body: "" };
      at = gt + 1;
      continue;
    }
    const end = xml.indexOf(close, gt);
    if (end < 0) return;
    yield { attrs, body: xml.slice(gt + 1, end) };
    at = end + close.length;
  }
}

// The text of every <t> in a fragment, joined (rich text splits a string
// across runs). Phonetic guides (<rPh>) are not part of the cell's text.
function text(xml: string): string {
  let clean = "";
  let at = 0;
  for (;;) {
    const i = xml.indexOf("<rPh", at);
    const j = i < 0 ? -1 : xml.indexOf("</rPh>", i);
    if (i < 0 || j < 0) {
      clean += xml.slice(at);
      break;
    }
    clean += xml.slice(at, i);
    at = j + 6;
  }
  let out = "";
  for (const t of elements(clean, "t")) out += unescape(t.body);
  return out;
}

const attr = (attrs: string, name: string) => new RegExp(`\\s${name}="([^"]*)"`).exec(attrs)?.[1];
const yes = (v: string | undefined) => v === "1" || v === "true";

function column(ref: string): number {
  let n = 0;
  for (const ch of ref.replace(/[^A-Za-z]/g, "").toUpperCase()) n = n * 26 + ch.charCodeAt(0) - 64;
  return n - 1;
}

const compact = (cells: string[], hidden: Set<number>) => cells.filter((_, i) => !hidden.has(i));

export type SourceRow = { row: number; cells: string[] };

export async function xlsxRows(bytes: Uint8Array): Promise<SourceRow[]> {
  try {
    if (bytes.length > MAX_FILE) throw new Error(FAIL);
    const map = entries(bytes);
    const budget = { left: MAX_TOTAL };
    const book = await part(bytes, map, "xl/workbook.xml", budget);
    if (book === null) throw new Error(FAIL);
    // The first sheet that is not hidden or very hidden.
    let rid: string | undefined;
    for (const s of elements(book, "sheet")) {
      const state = attr(s.attrs, "state");
      if (state === undefined || state === "visible") {
        rid = attr(s.attrs, "r:id");
        break;
      }
    }
    if (!rid) throw new Error(FAIL);
    const rels = (await part(bytes, map, "xl/_rels/workbook.xml.rels", budget)) ?? "";
    let target = "";
    for (const r of elements(rels, "Relationship")) {
      if (attr(r.attrs, "Id") === rid) {
        const t = attr(r.attrs, "Target") ?? "";
        target = t.startsWith("/") ? t.slice(1) : `xl/${t}`;
      }
    }
    const sheet = target ? await part(bytes, map, target, budget) : null;
    if (sheet === null) throw new Error(FAIL);
    const sst = await part(bytes, map, "xl/sharedStrings.xml", budget);
    const shared: string[] = [];
    if (sst) for (const si of elements(sst, "si")) shared.push(text(si.body));
    const hiddenCol = new Set<number>();
    for (const c of elements(sheet, "col")) {
      if (!yes(attr(c.attrs, "hidden"))) continue;
      const lo = Number(attr(c.attrs, "min")), hi = Number(attr(c.attrs, "max"));
      for (let i = lo; i <= Math.min(hi, MAX_COLS + 1); i++) hiddenCol.add(i - 1);
    }
    const rows: SourceRow[] = [];
    let previous = 0;
    for (const r of elements(sheet, "row")) {
      const rowNumber = Number(attr(r.attrs, "r") ?? previous + 1);
      if (!Number.isSafeInteger(rowNumber) || rowNumber <= previous || rowNumber > 1048576) throw new Error(FAIL);
      previous = rowNumber;
      if (yes(attr(r.attrs, "hidden"))) continue;
      const cells: string[] = [];
      let next = 0;
      for (const c of elements(r.body, "c")) {
        const ref = attr(c.attrs, "r");
        const i = ref ? column(ref) : next;
        next = i + 1;
        const type = attr(c.attrs, "t");
        let cell = "";
        if (type === "inlineStr") cell = text(c.body);
        else {
          const v = elements(c.body, "v").next().value;
          if (v) cell = type === "s" ? (shared[Number(v.body)] ?? "") : unescape(v.body);
        }
        if (i >= MAX_COLS) {
          if (cell.trim() && !hiddenCol.has(i)) throw new Error(FAIL);
          continue;
        }
        while (cells.length < i) cells.push("");
        cells[i] = cell;
      }
      // Hidden columns close up: rebuild without them.
      const row = hiddenCol.size ? compact(cells, hiddenCol) : cells;
      if (row.some((x) => x.trim())) rows.push({ row: rowNumber, cells: row });
      if (rows.length > MAX_ROWS) throw new Error(FAIL);
    }
    return rows;
  } catch (e) {
    throw new Error(e instanceof Error && e.message === NO_INFLATE ? NO_INFLATE : FAIL);
  }
}
