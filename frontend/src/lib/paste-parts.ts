// Pasting several lines into the business parts table (#1205). A text input
// drops line breaks, so a column copied from a spreadsheet used to run
// together ("Motorwith fan"). This turns the pasted text into rows.
//
// The rules, in order:
//  - CRLF, CR and LF are one break; blank lines and a trailing break are
//    ignored.
//  - A cell quoted the way spreadsheets quote a multi-line cell is one cell;
//    its inner breaks become a space.
//  - In the part name only: exactly two lines, no trailing break, one cell
//    each, and the second starts with a connecting word (with, of, and, for ...)
//    ("Motor" / "with fan"): one wrapped name, joined with a space. Anything
//    else, including "screws" / "bolts" and every country list, is one row per
//    line.
//  - A tab splits cells. Pasted in the part name, they are name, country and
//    tariff code (the last only where the form asks for it). In the country
//    column only the first cell is used.
//  - The first line goes in at the cursor, replacing the selection. Later lines
//    fill the rows below that are empty in the fields being set; a row with
//    something in it is never overwritten, a new row is inserted before it.
//  - Rows stop at the limit; the lines that did not fit are named in the note.

export type PasteField = "name" | "country";
export type PartRow = { name: string; country: string; hs?: string };
export type PasteLine = { name?: string; country?: string; hs?: string };
export type PasteOptions = { max: number; nameMax: number; hs: boolean };
export type PasteResult = { parts: PartRow[]; focus: { row: number; field: PasteField }; note: string | null; changed: boolean };

const CONNECTIVES = new Set(["with", "w/", "of", "and", "&", "for", "to", "in", "on", "without", "or", "plus", "incl.", "including", "from", "by", "at"]);

const HS_MAX = 13;
const KEYS = ["name", "country", "hs"] as const;

function cells(text: string): { rows: { cells: string[]; quoted: boolean }[]; trailing: boolean } {
  const s = text.replace(/\r\n?/g, "\n");
  const rows: { cells: string[]; quoted: boolean }[] = [];
  let row: string[] = [];
  let quoted = false;
  let i = 0;
  let trailing = false;
  const endRow = () => {
    rows.push({ cells: row, quoted });
    row = [];
    quoted = false;
  };
  while (i <= s.length) {
    let cell = "";
    if (s[i] === '"') {
      let j = i + 1;
      let out = "";
      let closed = false;
      while (j < s.length) {
        if (s[j] === '"') {
          if (s[j + 1] === '"') {
            out += '"';
            j += 2;
            continue;
          }
          closed = true;
          j++;
          break;
        }
        out += s[j++];
      }
      if (closed && (j === s.length || s[j] === "\t" || s[j] === "\n")) {
        cell = out.replace(/\s*\n\s*/g, " ");
        quoted = true;
        i = j;
      } else {
        const stop = s.slice(i).search(/[\t\n]/);
        const end = stop < 0 ? s.length : i + stop;
        cell = s.slice(i, end);
        i = end;
      }
    } else {
      const stop = s.slice(i).search(/[\t\n]/);
      const end = stop < 0 ? s.length : i + stop;
      cell = s.slice(i, end);
      i = end;
    }
    row.push(cell.trim());
    if (i >= s.length) {
      endRow();
      break;
    }
    if (s[i] === "\t") i++;
    else {
      i++;
      trailing = i >= s.length;
      endRow();
      if (trailing) break;
    }
  }
  return { rows, trailing };
}

// The pasted text as records, or [] when there is nothing to paste.
export function pasteLines(text: string, field: PasteField = "name"): PasteLine[] {
  return parse(text, field, true).lines;
}

function parse(text: string, field: PasteField, hs: boolean): { lines: PasteLine[]; ignored: number } {
  const { rows, trailing } = cells(text);
  const real = rows.filter((r) => r.cells.some(Boolean));
  const wrapped =
    field === "name" && rows.length === 2 && !trailing && real.length === 2 && !real.some((r) => r.quoted || r.cells.length > 1) && CONNECTIVES.has(real[1].cells[0].split(/\s+/)[0].toLowerCase());
  if (wrapped) return { lines: [{ name: `${real[0].cells[0]} ${real[1].cells[0]}` }], ignored: 0 };
  const keys = field === "name" ? (hs ? KEYS : (["name", "country"] as const)) : (["country"] as const);
  let ignored = 0;
  const lines = real.map((r) => {
    const out: PasteLine = {};
    keys.forEach((k, n) => {
      if (r.cells[n]) out[k] = r.cells[n];
    });
    ignored += r.cells.slice(keys.length).filter(Boolean).length;
    return out;
  });
  return { lines, ignored };
}

const empty = (v: string | undefined) => !v?.trim();

// Null when the paste is plain single-line text the browser handles itself.
export function pasteIntoParts(parts: PartRow[], row: number, field: PasteField, text: string, sel: [number, number], o: PasteOptions): PasteResult | null {
  if (!/[\n\r\t]/.test(text.trim())) return null;
  const parsed = parse(text, field, o.hs);
  const notes: string[] = [];
  let cut = false;
  const lines = parsed.lines.map((l) => {
    const out: PasteLine = {};
    for (const k of KEYS) {
      const v = l[k];
      if (!v) continue;
      const m = k === "hs" ? HS_MAX : o.nameMax;
      if (v.length > m) cut = true;
      out[k] = v.slice(0, m);
    }
    return out;
  });
  if (!lines.length) return null;
  if (parsed.ignored) notes.push(`${parsed.ignored} extra ${parsed.ignored === 1 ? "cell was" : "cells were"} not used.`);
  if (cut) notes.push("A pasted value was cut to fit.");

  const out = parts.map((p) => ({ ...p }));
  const fits = (r: PartRow | undefined, l: PasteLine, skip?: PasteField) => KEYS.every((k) => !l[k] || k === skip || empty(r?.[k]));
  let at = -1;
  let next = row + 1;
  let placed = 0;
  const first = lines[0];
  const cur = out[row];
  let rest = lines;
  if (cur && fits(cur, first, field)) {
    const v = cur[field];
    const s = Math.min(sel[0], v.length);
    const e = Math.min(Math.max(sel[1], s), v.length);
    if (first[field] !== undefined) {
      const room = Math.max(o.nameMax - (v.length - (e - s)), 0);
      const add = first[field]!.slice(0, room);
      if (add.length < first[field]!.length) notes.push("A pasted value was cut to fit.");
      cur[field] = v.slice(0, s) + add + v.slice(e);
    }
    for (const k of KEYS) if (k !== field && first[k]) cur[k] = first[k]!;
    at = row;
    placed = 1;
    rest = lines.slice(1);
  }
  for (const l of rest) {
    const target = out[next];
    if (target && fits(target, l)) {
      for (const k of KEYS) if (l[k]) target[k] = l[k]!;
    } else if (out.length < o.max) {
      const fresh: PartRow = { name: "", country: "" };
      for (const k of KEYS) if (l[k]) fresh[k] = l[k]!;
      out.splice(next, 0, fresh);
    } else break;
    at = next++;
    placed++;
  }
  const left = lines.length - placed;
  const names = lines.slice(placed).map((l) => l.name ?? l.country ?? l.hs ?? "");
  if (left > 0)
    notes.push(
      `Added ${placed} of ${lines.length} pasted lines. A list holds up to ${o.max} parts, so ${left === 1 ? "this line was" : "these lines were"} not added: ${names.slice(0, 3).join(", ")}${left > 3 ? ", and more" : ""}.`,
    );
  const note = [...new Set(notes)].join(" ") || null;
  return { parts: left === lines.length ? parts : out, focus: { row: Math.max(at, row), field }, note, changed: placed > 0 };
}
