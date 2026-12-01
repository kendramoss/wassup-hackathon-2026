// The ruling-request letter as a PDF, made in the browser (1 Dec): "Preview
// what your broker sees" opens it in a new tab. No library: a small PDF 1.4
// writer with the standard Times fonts every PDF reader has, so nothing is
// embedded and nothing is sent anywhere.

type Run = { text: string; bold?: boolean; size?: number; indent?: number; center?: boolean; gapBefore?: number; grey?: boolean };

const PAGE_W = 612; // US Letter, points
const PAGE_H = 792;
const MARGIN = 72;
const BODY = 11;

// Times-Roman advance widths (AFM, 1/1000 em) for the characters a letter
// uses; anything else counts as a wide 556. Bold is a little wider.
const W: Record<string, number> = {
  " ": 250, a: 444, b: 500, c: 444, d: 500, e: 444, f: 333, g: 500, h: 500, i: 278, j: 278, k: 500, l: 278, m: 778, n: 500, o: 500, p: 500, q: 500, r: 333, s: 389, t: 278, u: 500, v: 500, w: 722, x: 500, y: 500, z: 444,
  A: 722, B: 667, C: 667, D: 722, E: 611, F: 556, G: 722, H: 722, I: 333, J: 389, K: 722, L: 611, M: 889, N: 722, O: 722, P: 556, Q: 722, R: 667, S: 556, T: 611, U: 722, V: 722, W: 944, X: 722, Y: 722, Z: 611,
  "0": 500, "1": 500, "2": 500, "3": 500, "4": 500, "5": 500, "6": 500, "7": 500, "8": 500, "9": 500,
  ".": 250, ",": 250, ":": 278, ";": 278, "(": 333, ")": 333, "[": 333, "]": 333, "-": 333, "/": 278, "'": 333, '"': 408, "&": 778, "%": 833, "$": 500, "@": 921, "?": 444, "!": 333, "§": 500, "—": 1000, "–": 500, "’": 333, "‘": 333, "“": 444, "”": 444, "•": 350, "…": 1000, "#": 500, "+": 564, "=": 564, "*": 500, "_": 500,
};

export function textWidth(s: string, size: number, bold = false): number {
  let w = 0;
  for (const ch of s) w += W[ch] ?? 556;
  return (w / 1000) * size * (bold ? 1.06 : 1);
}

// WinAnsi bytes for the standard fonts; characters outside it get a plain stand-in.
const WIN: Record<string, number> = { "—": 0x97, "–": 0x96, "‘": 0x91, "’": 0x92, "“": 0x93, "”": 0x94, "•": 0x95, "…": 0x85, "€": 0x80 };
const PLAIN: Record<string, string> = { "≈": "~", "→": "->", "←": "<-", "≥": ">=", "≤": "<=", "✓": "v", "×": "x", "−": "-", " ": " " };
function encode(s: string): string {
  let out = "";
  for (const ch of s) {
    const code = ch.codePointAt(0) ?? 63;
    const b = WIN[ch] ?? (code >= 32 && code <= 126 ? code : code >= 0xa0 && code <= 0xff ? code : -1);
    const c = b >= 0 ? String.fromCharCode(b) : PLAIN[ch] ?? "?";
    out += c === "(" || c === ")" || c === "\\" ? "\\" + c : c;
  }
  return out;
}

function wrap(text: string, width: number, size: number, bold: boolean): string[] {
  const words = text.split(/ +/);
  const lines: string[] = [];
  let cur = "";
  for (const w of words) {
    const next = cur ? `${cur} ${w}` : w;
    if (cur && textWidth(next, size, bold) > width) {
      lines.push(cur);
      cur = w;
    } else cur = next;
  }
  if (cur || !lines.length) lines.push(cur);
  return lines;
}

// Inline Markdown to plain text: links keep their address, emphasis and code marks go.
function inline(s: string): string {
  return s
    .replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_, t, u) => (t === u ? t : `${t} (${u})`))
    .replace(/\*\*([^*]+)\*\*/g, "$1")
    .replace(/(^|\W)\*([^*]+)\*(?=\W|$)/g, "$1$2")
    .replace(/`([^`]+)`/g, "$1");
}

// The letter's Markdown as runs: headings bold, list items indented with a
// bullet, paragraphs joined, hard line breaks ("  " at a line end) kept.
export function letterRuns(md: string): Run[] {
  const runs: Run[] = [];
  let para: string[] = [];
  let gap = 0;
  const flush = () => {
    if (!para.length) return;
    const lines: string[] = [];
    let cur = "";
    for (const l of para) {
      const hard = / {2,}$/.test(l);
      cur = cur ? `${cur} ${l.trim()}` : l.trim();
      if (hard) {
        lines.push(cur);
        cur = "";
      }
    }
    if (cur) lines.push(cur);
    lines.forEach((l, i) => {
      const whole = /^\*\*[^*]+\*\*$/.test(l);
      runs.push({ text: inline(l), bold: whole, gapBefore: i === 0 ? gap : 0 });
    });
    para = [];
    gap = 9;
  };
  for (const raw of md.replace(/\r/g, "").split("\n")) {
    const line = raw.replace(/\t/g, "    ");
    if (!line.trim()) {
      flush();
      continue;
    }
    const h = /^(#{1,3})\s+(.*)$/.exec(line);
    if (h) {
      flush();
      runs.push({ text: inline(h[2]), bold: true, size: h[1].length === 1 ? 13 : BODY + 0.5, center: h[1].length === 1, gapBefore: 16 });
      gap = 6;
      continue;
    }
    const li = /^(\s*)([-*]|\d+\.)\s+(.*)$/.exec(line);
    if (li) {
      flush();
      const depth = Math.floor(li[1].length / 2);
      runs.push({ text: `${/\d/.test(li[2]) ? li[2] : "•"}  ${inline(li[3])}`, indent: 14 + depth * 14, gapBefore: gap ? 4 : 0 });
      gap = 4;
      continue;
    }
    para.push(line);
  }
  flush();
  return runs;
}

// Builds the PDF bytes: an optional heading block, then the letter, with
// "Page n of N" and the review line on every page.
export function letterPdf({ title, note, date, letter }: { title: string; note: string; date?: string; letter: string }): Uint8Array {
  const runs: Run[] = [
    { text: title, bold: true, size: 9, grey: true },
    { text: note, size: 9, grey: true, gapBefore: 2 },
    ...(date ? [{ text: date, gapBefore: 26 } as Run] : []),
    ...letterRuns(letter).map((r, i) => (i === 0 ? { ...r, gapBefore: date ? 18 : 26 } : r)),
  ];

  type Line = { x: number; y: number; text: string; bold: boolean; size: number; grey: boolean };
  const pages: Line[][] = [[]];
  let y = PAGE_H - MARGIN;
  for (const r of runs) {
    const size = r.size ?? BODY;
    const lead = size * 1.42;
    const indent = r.indent ?? 0;
    const width = (PAGE_W - 2 * MARGIN - indent) * 0.98;
    const wrapped = wrap(r.text, width, size, Boolean(r.bold));
    y -= r.gapBefore ?? 0;
    wrapped.forEach((t, i) => {
      if (y - lead < MARGIN + 18) {
        pages.push([]);
        y = PAGE_H - MARGIN;
      }
      y -= lead;
      // A list item's later lines sit under its text, not its bullet.
      const hang = i > 0 && r.indent ? 12 : 0;
      const x = r.center ? (PAGE_W - textWidth(t, size, Boolean(r.bold))) / 2 : MARGIN + indent + hang;
      pages[pages.length - 1].push({ x, y, text: t, bold: Boolean(r.bold), size, grey: Boolean(r.grey) });
    });
  }

  const objs: string[] = [];
  const add = (s: string) => objs.push(s); // the object number
  const catalog = add(""); // filled once the page tree exists
  const tree = add("");
  const roman = add("<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding /WinAnsiEncoding >>");
  const bold = add("<< /Type /Font /Subtype /Type1 /BaseFont /Times-Bold /Encoding /WinAnsiEncoding >>");
  const kids: number[] = [];
  pages.forEach((lines, n) => {
    const foot = `Page ${n + 1} of ${pages.length}  ·  Draft for review by a licensed customs broker. Not a ruling.`;
    const body = [
      ...lines.map((l) => `${l.grey ? "0.4 0.45 0.52 rg" : "0.075 0.13 0.23 rg"} BT /${l.bold ? "F2" : "F1"} ${l.size} Tf 1 0 0 1 ${l.x.toFixed(2)} ${l.y.toFixed(2)} Tm (${encode(l.text)}) Tj ET`),
      `0.4 0.45 0.52 rg BT /F1 8 Tf 1 0 0 1 ${MARGIN} ${MARGIN - 30} Tm (${encode(foot)}) Tj ET`,
    ].join("\n");
    const content = add(`<< /Length ${body.length} >>\nstream\n${body}\nendstream`);
    kids.push(add(`<< /Type /Page /Parent ${tree} 0 R /MediaBox [0 0 ${PAGE_W} ${PAGE_H}] /Resources << /Font << /F1 ${roman} 0 R /F2 ${bold} 0 R >> >> /Contents ${content} 0 R >>`));
  });
  objs[tree - 1] = `<< /Type /Pages /Kids [${kids.map((k) => `${k} 0 R`).join(" ")}] /Count ${kids.length} >>`;
  objs[catalog - 1] = `<< /Type /Catalog /Pages ${tree} 0 R >>`;

  let out = "%PDF-1.4\n%âãÏÓ\n";
  const offsets: number[] = [];
  objs.forEach((o, i) => {
    offsets.push(out.length);
    out += `${i + 1} 0 obj\n${o}\nendobj\n`;
  });
  const xref = out.length;
  out += `xref\n0 ${objs.length + 1}\n0000000000 65535 f \n${offsets.map((o) => `${String(o).padStart(10, "0")} 00000 n \n`).join("")}`;
  out += `trailer\n<< /Size ${objs.length + 1} /Root ${catalog} 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
  // Every character is one byte (encode() keeps them under 256).
  const bytes = new Uint8Array(out.length);
  for (let i = 0; i < out.length; i++) bytes[i] = out.charCodeAt(i) & 0xff;
  return bytes;
}
