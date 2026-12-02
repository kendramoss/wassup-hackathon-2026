import type { SourceRow } from "./xlsx-rows";

// Pure CSV helpers for portfolio triage, kept free of React/Next imports so
// they can be exercised with `node --test` without a browser or dev server.

export type Preview = { row: number; name: string; facts: string; date: string; market: string; marketError?: string }[];

// The market codes the server takes, and the names people write for them.
export const MARKET_CODES = ["us", "eu", "uk", "ca", "jp", "kr", "au", "mx"] as const;
const MARKET_NAMES: Record<string, (typeof MARKET_CODES)[number]> = {
  "united states": "us",
  "united states of america": "us",
  usa: "us",
  america: "us",
  "european union": "eu",
  europe: "eu",
  "united kingdom": "uk",
  "great britain": "uk",
  britain: "uk",
  england: "uk",
  gb: "uk",
  canada: "ca",
  japan: "jp",
  "south korea": "kr",
  "republic of korea": "kr",
  korea: "kr",
  australia: "au",
  mexico: "mx",
};

// Known names become codes; unknown values remain available for the error.
export function marketCode(raw: string): string {
  const v = raw.trim().toLowerCase().replace(/\./g, "").replace(/\s+/g, " ");
  return MARKET_NAMES[v] ?? v;
}
export const isMarket = (code: string) => (MARKET_CODES as readonly string[]).includes(code);

const marketHelp = (raw: string) => `"${raw}" is not a market we cover. Use one of: ${MARKET_CODES.join(", ")}.`;

// Rows that cannot be sent because the market is not one we know (1-based).
export function marketProblems(rows: Preview): { row: number; message: string }[] {
  return rows.flatMap((r) => (r.marketError ? [{ row: r.row, message: r.marketError }] : []));
}

// Enough CSV to preview the file before sending it: quoted fields may hold
// commas, quotes ("") and line breaks. The backend parses it for real.
export function parseCsv(text: string): string[][] {
  return scanCsv(text).rows.map((r) => r.cells);
}

function scanCsv(text: string): { rows: SourceRow[]; error?: string } {
  const rows: SourceRow[] = [];
  let record = 1;
  let cells: string[] = [];
  let cell = "";
  let quoted = false;
  let closed = false;
  let malformed = false;
  const finish = () => {
    cells.push(cell);
    if (cells.some((c) => c.trim())) rows.push({ row: record, cells });
    record++;
    cells = [];
    cell = "";
    closed = false;
  };
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (quoted) {
      if (ch === '"' && text[i + 1] === '"') { cell += '"'; i++; }
      else if (ch === '"') { quoted = false; closed = true; }
      else cell += ch;
    } else if (ch === ",") {
      cells.push(cell);
      cell = "";
      closed = false;
    } else if (ch === "\n" || ch === "\r") {
      if (ch === "\r" && text[i + 1] === "\n") i++;
      finish();
    } else if (ch === '"' && !cell.trim() && !closed) {
      cell = "";
      quoted = true;
    } else {
      if (closed || ch === '"') malformed = true;
      cell += ch;
    }
  }
  finish();
  if (quoted) return { rows, error: OPEN_QUOTE };
  if (malformed) {
    return { rows, error: "This CSV has malformed quotes. Close or remove them, then try again" };
  }
  return { rows };
}

export function preview(text: string): Preview {
  return previewRows(scanCsv(text).rows);
}

function previewRows(all: SourceRow[]): Preview {
  const [headRow, ...body] = all;
  if (!headRow) return [];
  const h = headRow.cells.map((c) => c.trim().toLowerCase());
  // Keep these in step with the authoritative parser in httpapi/batch.go so a
  // supported CSV isn't rejected by the preview (#310).
  const nameAliases = ["name", "product", "product name", "sku"];
  const factsAliases = ["facts", "description", "product description"];
  const dateAliases = ["date", "case date"];
  const marketAliases = ["jurisdiction", "market"];
  const ni = h.findIndex((c) => nameAliases.includes(c));
  const fi = h.findIndex((c) => factsAliases.includes(c));
  const di = h.findIndex((c) => dateAliases.includes(c));
  const mi = h.findIndex((c) => marketAliases.includes(c));
  if (fi < 0) return [];
  return body.map(({ row, cells: r }) => {
    const raw = (mi >= 0 ? r[mi] : "")?.trim() ?? "";
    // The market column the server reads from a file; sent with the row so a
    // CSV keeps it too. Names become codes, an empty cell, or no column, is the
    // United States, never read from the facts, anything else is flagged (#1207).
    const code = raw ? marketCode(raw) : "us";
    return {
      row,
      name: (ni >= 0 ? r[ni] : "")?.trim() ?? "",
      facts: r[fi]?.trim() ?? "",
      date: (di >= 0 ? r[di] : "")?.trim() ?? "",
      market: code,
      ...(!isMarket(code) ? { marketError: marketHelp(raw) } : {}),
    };
  });
}

export const NOT_A_LIST = "Save your product list as .csv or .xlsx";
export const NO_ROWS = "Add one row per product below a header row";
export const UNREADABLE_XLSX = "We could not read this Excel file. Save it again as .xlsx and try once more";

export const UNREADABLE_BY_SERVER = "This file could not be read. Check it has a header row, a description column and one row per product";

// The privacy layer masks the server's text, keeping its status and code. Only
// a 400 invalid_input is a file the server could not parse; a privacy_blocked
// or privacy_unavailable refusal keeps its own wording.
export function serverUnreadable(e: { status: number; code: string; message: string }): string | null {
  return e.status === 400 && e.code === "invalid_input" && /completed safely/i.test(e.message) ? UNREADABLE_BY_SERVER : null;
}

export const NO_DESCRIPTIONS = "Add a description to each product row";
export const OPEN_QUOTE = "A quote in this file is never closed. Close it or remove it, then try again";

// The extension decides; a file with no usable extension is judged by its
// MIME type, so a download named "export" still routes the same way.
export function fileKind(f: { name: string; type: string }): "csv" | "xlsx" | null {
  if (/\.csv$/i.test(f.name)) return "csv";
  if (/\.xlsx$/i.test(f.name)) return "xlsx";
  if (f.type === "text/csv") return "csv";
  if (f.type === "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet") return "xlsx";
  return null;
}

export function fileProblem(f: { name: string; type: string }): string | null {
  return fileKind(f) ? null : NOT_A_LIST;
}

// Excel's file route drops blank descriptions; CSV keeps individual failed rows.
export function inspectXlsxRows(all: SourceRow[] | string[][]): { rows: Preview } | { error: string } {
  const r = inspectRows(all);
  if ("error" in r) return r;
  const rows = r.rows.filter((x) => x.facts);
  return rows.length ? { rows } : { error: NO_DESCRIPTIONS };
}

export function inspectRows(all: SourceRow[] | string[][]): { rows: Preview } | { error: string } {
  const source = all.map((r, i) => Array.isArray(r) ? { row: i + 1, cells: r } : r);
  if (source.length < 2) return { error: NO_ROWS };
  const rows = previewRows(source);
  if (rows.length) return rows.some((r) => r.facts) ? { rows } : { error: NO_DESCRIPTIONS };
  const cols = source[0].cells.map((c) => c.trim()).filter(Boolean);
  const shown = cols.slice(0, 8).join(", ") + (cols.length > 8 ? ` and ${cols.length - 8} more` : "");
  return { error: `Add a "description" column. Your file has: ${shown || "no column names"}` };
}

export function inspectCsv(text: string): { rows: Preview } | { error: string } {
  const { rows, error } = scanCsv(text);
  return error ? { error } : inspectRows(rows);
}

export function previewProblem(text: string): string | null {
  const [head, ...body] = parseCsv(text);
  if (!head) return "This file is empty. Add one row per product below a header row.";
  const h = head.map((c) => c.trim().toLowerCase());
  if (!h.some((c) => ["facts", "description", "product description"].includes(c))) {
    const has = head.map((c) => c.trim()).filter(Boolean).slice(0, 6).join(", ");
    return `No description column. The first row needs a column named "description" (what the product is and what it is made of)${has ? `. This file has: ${has}` : ""}. See the column format below, or download the template.`;
  }
  if (body.length === 0) return "No products below the header row. Add one row per product.";
  return null;
}

// Uploaded names and reasons are untrusted: a value starting with a formula
// prefix would execute when the downloaded CSV is opened in a spreadsheet.
// A leading apostrophe makes it literal text; numeric columns stay numeric.
// Control characters (including spaces) before the prefix are covered too.
const FORMULA_START = /^[\u0000-\u0020]*[=+\-@]/;

export function csvText(v: unknown): string {
  const raw = v == null ? "" : String(v);
  const s = FORMULA_START.test(raw) ? `'${raw}` : raw;
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export function csvNumber(v: unknown): string {
  return typeof v === "number" && Number.isFinite(v) ? String(v) : csvText(v);
}

// The short line under a result row (#1290): the error, or why a product is
// not covered. The status column already says whether it needs a look; the
// scoring behind it stays in the downloaded CSV.
export function rowNote(r: { error?: string | null; out_of_scope?: boolean | null; reason?: string | null }): string {
  if (r.error) return r.error;
  if (r.out_of_scope && r.reason) return r.reason.replace(/^out of scope:\s*/i, "");
  return "";
}
