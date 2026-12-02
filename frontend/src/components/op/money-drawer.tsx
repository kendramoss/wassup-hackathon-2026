"use client";

import { useId, useState } from "react";
import { DutyBreakdown, DutySources } from "./duty-breakdown";
import { EstimateCosts, cellKey, type EstimatedCells } from "./money-prefill";
import type { Economics, Product } from "@/lib/api/client";
import { copy } from "@/lib/copy";
import { dutyConflictNote, dutyRateConflict, dutyRateFor, setDutyRate } from "@/lib/duty-rates";
import { money } from "@/lib/format";
import { opsActive } from "@/lib/ops";
import { OPS_UNREADABLE, OperationalFields, useOpsValidity } from "./operational-fields";
import { Button, Country, Drawer, Flag, cx } from "./ui";
import { useGroupName } from "./grouping";
import { useFadeOnChange } from "./motion";

// Money inputs (DESIGN.md step 1, locked 16 Oct, option C of c-money.html;
// frames p-money-quick, p-money-each): imports a year, a duty rate per
// country, then cost per group a year, either as a quick estimate or group
// by group. Everything is illustrative and editable.

// Rough share of a product's cost per group, for the quick estimate only
// (heat-gun proportions; unknown groups weigh like an average one).
const weight: Record<string, number> = {
  motor_fan_assembly: 300,
  pcba: 150,
  heating_element: 75,
  housing_moulding: 75,
  switch_cord_minor_parts: 40,
  cord_knobs_covers: 30,
};

const num = (s: string) => {
  const n = Number(s.replace(/[$,%\s]/g, ""));
  return s.trim() === "" || Number.isNaN(n) ? undefined : n;
};
const usd = (n: number | undefined) => (n === undefined ? "" : `$${Math.round(n).toLocaleString("en-US")}`);

export function productGroups(product?: Product): string[] {
  return [...new Set([...(product?.components ?? []), ...(product?.operations ?? [])].map((x) => x.group).filter((g): g is string => Boolean(g)))].filter(
    (g) => g !== "final_assembly",
  );
}

export function hasMoney(e: Economics | undefined): boolean {
  return Boolean(e?.annual_import_value_usd && Object.keys(e.duty_rates ?? {}).length && Object.keys(e.group_costs ?? {}).length);
}

// Something to edit, even when a duty rate or a cost is still blank. The
// money tier stays incomplete until hasMoney; this only decides whether the
// saved numbers go with the case.
export function hasAnyMoney(e: Economics | undefined): boolean {
  return Boolean(e?.annual_import_value_usd || Object.keys(e?.duty_rates ?? {}).length || Object.keys(e?.group_costs ?? {}).length || opsActive(e?.operations));
}

// "$2.0M imports a year · China 41.7%, Thailand 16.7% · 5 groups costed"
export function moneySummary(e: Economics | undefined): string {
  if (!e) return "";
  const parts = [];
  if (e.annual_import_value_usd) parts.push(`${money(e.annual_import_value_usd)} imports a year`);
  const rates = Object.entries(e.duty_rates ?? {});
  if (rates.length) parts.push(rates.map(([c, r]) => `${c} ${Math.round(r * 1000) / 10}%`).join(", "));
  const n = Object.keys(e.group_costs ?? {}).length;
  if (n) parts.push(`${n} group${n === 1 ? "" : "s"} costed`);
  if (opsActive(e.operations)) parts.push("operating costs entered");
  return parts.join(" · ");
}

export function MoneyDrawer({
  value,
  product,
  countries,
  onSave,
  onClose,
  priced,
  readOnly,
  serverError,
}: {
  value: Economics | undefined;
  product?: Product;
  countries: string[];
  // The case's economics_priced, for the Section 301 breakdown (D90).
  priced?: Economics | null;
  onSave: (e: Economics) => void;
  onClose: () => void;
  // Viewers read the inputs (can_write false); the server's 400 text for the
  // last save shows beside the operating-cost fields it names.
  readOnly?: boolean;
  serverError?: string;
}) {
  const groupLabel = useGroupName();
  const id = useId();
  const costModes = ["quick", "each"] as const;
  const plants = product?.plants ?? [];
  const groups = productGroups(product);
  // The plant most parts come from is the base; the others cost more.
  const counts = new Map<string, number>();
  for (const c of product?.components ?? []) if (c.plant) counts.set(c.plant, (counts.get(c.plant) ?? 0) + 1);
  const base = [...plants].sort((a, b) => (counts.get(b.id) ?? 0) - (counts.get(a.id) ?? 0))[0];
  const others = plants.filter((p) => p.id !== base?.id);

  const [e, setE] = useState<Economics>(() => ({ illustrative: true, ...(value ?? {}) }));
  const [mode, setMode] = useState<"quick" | "each">(Object.keys(value?.group_costs ?? {}).length ? "each" : "quick");
  useFadeOnChange(`${id}-cost-panel`, mode);
  const start = base ? groups.reduce((s, g) => s + (value?.group_costs?.[g]?.[base.id] ?? 0), 0) : 0;
  const [total, setTotal] = useState<number | undefined>(start || undefined);
  const [more, setMore] = useState(40);
  // Cells the AI filled: dashed until the user edits them.
  const [est, setEst] = useState<EstimatedCells>({});

  const w = (g: string) => weight[g] ?? 100;
  const sumW = groups.reduce((s, g) => s + w(g), 0) || 1;
  const quick = (t: number | undefined, pctMore: number): Economics["group_costs"] => {
    if (!t || !base) return {};
    return Object.fromEntries(
      groups.map((g) => {
        const share = (t * w(g)) / sumW;
        return [g, { [base.id]: Math.round(share), ...Object.fromEntries(others.map((p) => [p.id, Math.round(share * (1 + pctMore / 100))])) }];
      }),
    );
  };
  const costs = mode === "quick" ? quick(total, more) : (e.group_costs ?? {});
  const rates = e.duty_rates ?? {};
  const field = "h-10 w-36 rounded-[2px] border border-edge bg-white px-3 text-right text-sm tabular-nums focus:border-ok";

  // An operating-cost entry that cannot be read blocks the save: leaving it out
  // would replace the saved operating costs with a block that lacks it.
  const validity = useOpsValidity();
  const [blocked, setBlocked] = useState(false);
  const save = () => {
    if (validity.get()) {
      setBlocked(true);
      return;
    }
    setBlocked(false);
    const out: Economics = { ...e, group_costs: costs };
    if (!Object.keys(out.group_costs ?? {}).length) delete out.group_costs;
    onSave(out);
  };

  return (
    <Drawer
      label="Money inputs"
      width={600}
      onClose={onClose}
      header={
        <>
          <b className="font-medium text-ink">Money inputs</b>
          <span className="ml-3 border border-line px-1.5 py-0.5 text-[11px] text-dim">{copy.plan.illustrative}</span>
        </>
      }
      footer={
        <div className="flex items-center gap-3 border-t border-line px-6 py-3.5">
          <p className="duo mr-auto min-w-0 text-xs text-dim">A rough number is enough to rank moves.</p>
          <Button variant="ghost" className="shrink-0 whitespace-nowrap" onClick={onClose}>
            Cancel
          </Button>
          <Button className="shrink-0 whitespace-nowrap" onClick={save}>
            Save money inputs
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-7 px-6 py-5 text-[13px]">
        <section>
          <h3 className="eyebrow mb-2.5">Imports a year</h3>
          <label className="flex items-center justify-between gap-4">
            <span>Value imported (USD)</span>
            <input
              className={field}
              inputMode="numeric"
              placeholder="$2,000,000"
              value={usd(e.annual_import_value_usd)}
              onChange={(ev) => setE({ ...e, annual_import_value_usd: num(ev.target.value) })}
            />
          </label>
        </section>

        <section>
          <h3 className="eyebrow mb-2.5">Duty rate by origin</h3>
          {countries.length === 0 && <p className="duo text-dim">Add plants with countries first; each country gets a rate.</p>}
          <div className="flex flex-col gap-2">
            {countries.map((c) => (
              <label key={c} className="flex items-center justify-between gap-4">
                <Country name={c} />
                <span className="relative">
                  <input
                    className={cx(field, "pr-7")}
                    inputMode="decimal"
                    aria-label={`Duty rate for ${c}, percent`}
                    placeholder="0"
                    value={dutyRateFor(rates, c) === undefined ? "" : String(Math.round(dutyRateFor(rates, c)! * 1000) / 10)}
                    onChange={(ev) => {
                      const n = num(ev.target.value);
                      setE(setDutyRate(e, c, n === undefined ? undefined : n / 100));
                    }}
                  />
                  <span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-dim">%</span>
                </span>
                {dutyRateConflict(rates, c) && <span className="duo max-w-[26rem] text-right text-xs text-ask">{dutyConflictNote(dutyRateConflict(rates, c)!)}</span>}
              </label>
            ))}
          </div>
          <DutyBreakdown e={priced ?? e} className="mt-2" />
          <DutySources note={e.duty_rates_note ?? priced?.duty_rates_note} className="mt-2" />
        </section>

        <section>
          <h3 className="eyebrow mb-2.5">Cost per group a year</h3>
          {groups.length === 0 || !base ? (
            <p className="duo text-dim">Add plants, and parts with a group, to cost each move.</p>
          ) : (
            <>
              <EstimateCosts
                product={product}
                economics={{ ...e, group_costs: costs }}
                onFill={(next, cells) => {
                  setE(next);
                  setEst((prev) => ({ ...prev, ...cells }));
                  setMode("each");
                }}
                className="mb-4"
              />
              {/* #557: one Tab stop and arrow keys move between tabs, as in the step-1 tabs (#99). */}
              <div role="tablist" aria-label="How to enter costs" className="mb-4 inline-flex border border-edge">
                {costModes.map((m, i) => (
                  <button
                    key={m}
                    id={`${id}-tab-${m}`}
                    role="tab"
                    type="button"
                    aria-selected={mode === m}
                    aria-controls={`${id}-cost-panel`}
                    tabIndex={mode === m ? 0 : -1}
                    onClick={() => {
                      if (m === "each" && mode === "quick") setE({ ...e, group_costs: quick(total, more) });
                      setMode(m);
                    }}
                    onKeyDown={(ev) => {
                      const next =
                        ev.key === "ArrowRight" ? costModes[(i + 1) % costModes.length]
                        : ev.key === "ArrowLeft" ? costModes[(i + costModes.length - 1) % costModes.length]
                        : ev.key === "Home" ? costModes[0]
                        : ev.key === "End" ? costModes[costModes.length - 1]
                        : null;
                      if (!next) return;
                      ev.preventDefault();
                      if (next === "each" && mode === "quick") setE({ ...e, group_costs: quick(total, more) });
                      setMode(next);
                      document.getElementById(`${id}-tab-${next}`)?.focus();
                    }}
                    className={cx("px-3 py-1.5 text-[12.5px]", mode === m ? "bg-ink text-paper" : "bg-sheet text-body hover:bg-wash")}
                  >
                    {m === "quick" ? "Quick estimate" : "Each group"}
                  </button>
                ))}
              </div>
              <div role="tabpanel" id={`${id}-cost-panel`} aria-labelledby={`${id}-tab-${mode}`}>
              {mode === "quick" ? (
                <div className="flex flex-col gap-3">
                  <label className="flex items-center justify-between gap-4">
                    <span>
                      <Flag country={base.country} className="mr-1" />
                      {base.name || "Base plant"} costs, all groups <span className="text-dim">(USD)</span>
                    </span>
                    <input className={field} inputMode="numeric" placeholder="$670,000" value={usd(total)} onChange={(ev) => setTotal(num(ev.target.value))} />
                  </label>
                  {others.length > 0 && (
                    <>
                      <label htmlFor={`${id}-more`} className="flex items-center justify-between gap-4">
                        <span>{others.map((p) => p.name || p.country).join(", ")} costs more by</span>
                        <span className="relative">
                          <input
                            id={`${id}-more`}
                            className={cx(field, "pr-7")}
                            inputMode="numeric"
                            value={more}
                            onChange={(ev) => setMore(Math.max(0, Math.min(100, num(ev.target.value) ?? 0)))}
                          />
                          <span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-dim">%</span>
                        </span>
                      </label>
                      <input
                        type="range"
                        min={0}
                        max={100}
                        step={5}
                        value={more}
                        aria-label="How much more the other plants cost, percent"
                        onChange={(ev) => setMore(Number(ev.target.value))}
                        className="w-full accent-[var(--ok)]"
                      />
                      <div className="-mt-1 flex justify-between text-[11px] text-dimension">
                        {["0%", "+25%", "+50%", "+75%", "+100%"].map((t) => (
                          <span key={t}>{t}</span>
                        ))}
                      </div>
                    </>
                  )}
                  {total ? (
                    <p className="duo text-xs text-dim">
                      Fills every group in proportion:{" "}
                      {groups
                        .map((g) => {
                          const row = costs?.[g] ?? {};
                          const o = others[0];
                          return `${groupLabel(g, product?.family, product).toLowerCase()} ${money(row[base.id])}${o ? ` → ${money(row[o.id])}` : ""}`;
                        })
                        .join(", ")}
                      . Rough; switch to &ldquo;Each group&rdquo; to set them one by one.
                    </p>
                  ) : null}
                </div>
              ) : (
                // Columns share the drawer's width: no sideways scroll (18 Oct).
                <div>
                  <table className="w-full table-fixed border-collapse">
                    <thead>
                      <tr>
                        <th scope="col" className="w-[24%] pb-2 text-left text-[11px] font-medium uppercase tracking-[0.08em] text-dim">
                          Group
                        </th>
                        {plants.map((p) => (
                          <th key={p.id} scope="col" className="break-words pb-2 pl-2 text-right align-bottom text-[11px] font-medium uppercase tracking-[0.04em] text-dim">
                            {/* The flag says which country the plant's costs are in (18 Oct). */}
                            <Flag country={p.country} className="mr-1" />
                            {p.name || p.country}
                          </th>
                        ))}
                        {others.length > 0 && (
                          <th scope="col" className="w-[16%] pb-2 pl-3 text-right align-bottom text-[11px] font-medium uppercase tracking-[0.04em] text-dim">
                            Moving adds
                          </th>
                        )}
                      </tr>
                    </thead>
                    <tbody>
                      {groups.map((g) => {
                        const row = costs?.[g] ?? {};
                        const extra = others[0] && row[others[0].id] !== undefined && row[base.id] !== undefined ? row[others[0].id] - row[base.id] : undefined;
                        return (
                          <tr key={g} className="border-t border-line">
                            <th scope="row" className="py-1.5 pr-2 text-left font-normal">
                              {groupLabel(g, product?.family, product)}
                            </th>
                            {plants.map((p) => (
                              <td key={p.id} className="py-1.5 pl-2 text-right">
                                <input
                                  aria-label={`${groupLabel(g, product?.family, product)} at ${p.name || p.id}, USD a year`}
                                  inputMode="numeric"
                                  className={cx(
                                    "h-9 w-full min-w-0 rounded-[2px] border bg-white px-2 text-right text-[13px] tabular-nums focus:border-ok",
                                    est[cellKey(g, p.id)] ? "border-dashed border-ask text-ask" : "border-edge",
                                  )}
                                  title={
                                    est[cellKey(g, p.id)]
                                      ? `AI estimate ${usd(est[cellKey(g, p.id)].low)}–${usd(est[cellKey(g, p.id)].high)}: ${est[cellKey(g, p.id)].reason}`
                                      : undefined
                                  }
                                  value={usd(row[p.id])}
                                  onChange={(ev) => {
                                    const n = num(ev.target.value);
                                    const next = { ...row };
                                    if (n === undefined) delete next[p.id];
                                    else next[p.id] = n;
                                    setE({ ...e, group_costs: { ...(e.group_costs ?? {}), [g]: next } });
                                    if (est[cellKey(g, p.id)]) {
                                      const rest = { ...est };
                                      delete rest[cellKey(g, p.id)];
                                      setEst(rest);
                                    }
                                  }}
                                />
                              </td>
                            ))}
                            {others.length > 0 && <td className="py-1.5 pl-3 text-right text-dim">{extra === undefined ? "—" : `${extra >= 0 ? "+" : ""}${money(extra)}`}</td>}
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
              </div>
            </>
          )}
        </section>

        <OperationalFields value={e} onChange={setE} product={product} readOnly={readOnly} serverError={serverError} validity={validity} />
        {blocked && validity.invalid && (
          <p role="alert" className="text-[12.5px] text-fail">
            {OPS_UNREADABLE}
          </p>
        )}
      </div>
    </Drawer>
  );
}
