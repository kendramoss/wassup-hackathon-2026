"use client";

import type { SourceDraft } from "@/lib/api/client";

type Facts = NonNullable<SourceDraft["sheet_facts"]>;
type Part = NonNullable<Facts["parts"]>[number];

const has = (p: Part) => Boolean(p.qty || p.unit || p.unit_cost || p.hts || p.hts_edition || p.missing?.length);

// What the spreadsheet states per part, as written, with its row. The
// prediction carries the same facts while the parts are unchanged. A cell that
// was empty or not a plain value says so instead of being left blank.
export function SheetFactsPanel({ facts }: { facts: Facts }) {
  const parts = (facts.parts ?? []).filter(has);
  if (!parts.length) return null;
  const label = (k: string, fallback: string) => facts.labels?.[k] || fallback;
  const cell = (p: Part, key: keyof Part, mapKey: string) => {
    const v = p[key];
    if (!v) return p.missing?.includes(mapKey) ? <span className="text-dim">not given</span> : null;
    return p.unclear?.includes(mapKey) ? <span className="text-ask" title="Check this value in your file">{String(v)} ?</span> : String(v);
  };
  return (
    <details className="mt-3 border border-line bg-sheet px-4 py-3 text-[12.5px]">
      <summary className="cursor-pointer font-medium text-ink">From your file · {parts.length} parts with quantities, values or codes</summary>
      <div className="mt-2 max-h-72 overflow-auto">
        <table className="w-full text-left">
          <thead className="text-dim">
            <tr>
              <th className="pr-3 font-normal">Row</th>
              <th className="pr-3 font-normal">Part</th>
              <th className="pr-3 font-normal">{label("qty", "Qty")}</th>
              <th className="pr-3 font-normal">{label("unit", "Unit")}</th>
              <th className="pr-3 font-normal">{label("unit_cost", "Unit cost")}</th>
              <th className="pr-3 font-normal">{label("hts", "HTS")}</th>
              <th className="pr-3 font-normal">{label("edition", "Edition")}</th>
              <th className="font-normal">Group cost</th>
            </tr>
          </thead>
          <tbody>
            {parts.map((p) => (
              <tr key={`${p.file}-${p.sheet}-${p.row}`} className="border-t border-line">
                <td className="pr-3">{p.row}</td>
                <td className="pr-3">{p.name}</td>
                <td className="pr-3">{cell(p, "qty", "qty")}</td>
                <td className="pr-3">{cell(p, "unit", "unit")}</td>
                <td className="pr-3">{cell(p, "unit_cost", "unit_cost")}</td>
                <td className="pr-3">{cell(p, "hts", "hts")}</td>
                <td className="pr-3">{cell(p, "hts_edition", "edition")}</td>
                <td>{p.costed ? [p.cost_group, p.cost_country].filter(Boolean).join(" · ") || "zero" : ""}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {(facts.cost_unclear ?? []).length > 0 && (
        <ul className="mt-2 text-dim">
          {(facts.cost_unclear ?? []).map((c) => (
            <li key={`${c.file}-${c.sheet}-${c.row}`}>Row {c.row}: not in group costs, {c.reason}.</li>
          ))}
        </ul>
      )}
      {facts.truncated && <p className="mt-1 text-dim">Only the first rows are shown.</p>}
    </details>
  );
}
