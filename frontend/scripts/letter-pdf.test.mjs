import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const { letterPdf, letterRuns, textWidth } = await import("../src/lib/letter-pdf.ts");

const letter = `[FILL IN: date]

Director, National Commodity Specialist Division  
U.S. Customs and Border Protection

**RE: Request for a binding ruling under 19 C.F.R. Part 177 — country of origin**

## 1. Interested parties

- Requester: [FILL IN: legal name]. ${"A long line that has to wrap across the page. ".repeat(6)}
- Importer of record: the requester.

Dear Director:

${"Pursuant to 19 C.F.R. §§ 177.1 and 177.2, the requester asks for a binding ruling. ".repeat(40)}`;

const latin = (b) => Array.from(b, (c) => String.fromCharCode(c)).join("");

test("letter PDF: a valid file whose cross-references point at their objects", () => {
  const b = letterPdf({ title: "Draft ruling request", note: "A draft, not a ruling.", letter });
  const s = latin(b);
  assert.ok(s.startsWith("%PDF-1.4"));
  const sx = Number(/startxref\n(\d+)/.exec(s)[1]);
  assert.equal(s.slice(sx, sx + 4), "xref");
  const offs = [...s.slice(sx).matchAll(/(\d{10}) 00000 n/g)].map((m) => Number(m[1]));
  offs.forEach((o, i) => assert.ok(s.startsWith(`${i + 1} 0 obj`, o), `object ${i + 1}`));
  for (const m of s.matchAll(/<< \/Length (\d+) >>\nstream\n/g)) assert.equal(s.slice(m.index + m[0].length + Number(m[1]), m.index + m[0].length + Number(m[1]) + 10), "\nendstream");
  assert.match(s, /Page 1 of \d/);
  assert.ok((s.match(/\/Type \/Page /g) ?? []).length >= 2, "a long letter runs onto more pages");
});

test("letter PDF: headings bold, bullets, hard breaks kept, no Markdown marks left", () => {
  const runs = letterRuns(letter);
  assert.ok(runs.some((r) => r.bold && /^1\. Interested parties/.test(r.text)));
  assert.ok(runs.some((r) => r.bold && /^RE: Request/.test(r.text)), "a whole-bold paragraph is bold");
  assert.ok(runs.some((r) => /^•  Requester/.test(r.text)));
  assert.ok(runs.some((r) => r.text === "Director, National Commodity Specialist Division"), "the address keeps its line breaks");
  assert.ok(!runs.some((r) => /\*\*|^#/.test(r.text)));
});

test("letter PDF: no line is wider than the text column", () => {
  const s = latin(letterPdf({ title: "t", note: "n", letter }));
  for (const m of s.matchAll(/\/F(\d) ([\d.]+) Tf 1 0 0 1 ([\d.]+) [\d.]+ Tm \(((?:\\.|[^\\)])*)\) Tj/g)) {
    const text = m[4].replace(/\\(.)/g, "$1");
    if (/^Page \d/.test(text)) continue;
    assert.ok(Number(m[3]) + textWidth(text, Number(m[2]), m[1] === "2") <= 612 - 72 + 1, text.slice(0, 40));
  }
});

test("letter PDF: dashes, quotes and section signs use the font's own characters", () => {
  const s = latin(letterPdf({ title: "t", note: "n", letter: "A — B ‘c’ “d” § e ≈ f" }));
  assert.match(s, /A \x97 B \x91c\x92 \x93d\x94 \xa7 e ~ f/);
});
