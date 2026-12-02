"use client";

import { watchView } from "@/lib/watch-state";
import { badgeText } from "@/lib/ruling-alerts";
import { FOLLOW_UP_HOURS, followUpRows, reviewRowReading } from "@/lib/cases-follow-up";
import Link from "next/link";
import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { api, publicDemoRow, type CaseResponse, type CaseSummary, type DemoList, type ExampleSummary } from "@/lib/api/client";
import { VIEWER_REASON, caseReadOnly, isSigninRequired } from "@/lib/roles";
import { copy } from "@/lib/copy";
import { conf, formatDate, originConf, originConfCaption, stepIndex, stepNames } from "@/lib/format";
import { currentOrigin } from "../case-shell";
import { netText } from "../ops-view";
import { backtestMatch, backtestView, movePhrase, type ActualChangeExtras } from "../plan-bits";
import { ErrorBox, Main } from "../chrome";
import { Button, Chip, Country, ScrollX, StatusChip, cx } from "../ui";
import { WorkspacePanel } from "../workspace-panel";
import { CasesSkeleton } from "../skeletons";
import { has, load as cacheLoad, peek, put } from "@/lib/page-cache";

// #1189: the examples stay in memory for the tab. Going back to /examples
// shows them at once; the list refreshes quietly, the cards (pinned
// examples, which do not change) are not loaded again.
const LIST_KEY = "examples:list";
const DEMOS_KEY = "examples:demos";
const caseKey = (id: string) => `examples:case:${id}`;
const demoKey = (id: string) => `examples:demo:${id}`;
type CachedList = { cases: CaseSummary[]; signedOut: boolean };

const caseHref = (c: Pick<ExampleSummary, "id" | "step">) =>
  `/cases/${encodeURIComponent(c.id)}${c.step ? `/${["product", "product", "origin", "plan", "draft"][stepIndex[c.step] ?? 2]}` : ""}`;

// Examples (/examples), in the business look: a header, the count, every
// pinned example as a card (flag and country, status, the past official
// decision, the plan). Trimmed to the user's list (30 Nov): no section
// heading, filters, "Show all", note or sign-in card. A signed-in person's
// own checks still list below when they have some.
export function CasesHome() {
  const [kept] = useState(() => peek<CachedList>(LIST_KEY));
  const [cases, setCases] = useState<CaseSummary[] | null>(kept?.cases ?? null);
  const [demos, setDemos] = useState<DemoList["demos"]>(() => peek<DemoList["demos"]>(DEMOS_KEY) ?? []);
  const [error, setError] = useState<unknown>(null);
  // #1146: a failed examples list shows an error, not an empty page.
  const [demosError, setDemosError] = useState<unknown>(null);
  // Signed out on a site that requires sign-in (STRICT_AUTH): the examples
  // still show and open; only "Your cases" asks to sign in (#888).
  const [signedOut, setSignedOut] = useState(kept?.signedOut ?? false);

  const fetchCases = () =>
    api.listCases().then(
      (r) => {
        setSignedOut(false);
        setCases(put<CachedList>(LIST_KEY, { cases: r.cases, signedOut: false }).cases);
      },
      (e) => {
        if (!isSigninRequired(e)) return has(LIST_KEY) ? undefined : setError(e);
        setSignedOut(true);
        setCases(put<CachedList>(LIST_KEY, { cases: [], signedOut: true }).cases);
      },
    );
  const fetchDemos = () =>
    cacheLoad(DEMOS_KEY, () => api.demos().then((r) => r.demos ?? [])).then(
      (rows) => setDemos(rows),
      (e) => {
        if (has(DEMOS_KEY)) return;
        setDemos([]);
        setDemosError(e);
      },
    );
  const load = () => {
    setError(null);
    setDemosError(null);
    fetchCases();
    fetchDemos();
  };
  useEffect(() => {
    fetchCases();
    fetchDemos();
  }, []);

  const pinned = cases?.filter((c) => c.pinned) ?? [];
  const yours = cases?.filter((c) => !c.pinned) ?? [];
  const demoRows = demos ?? [];
  const pinnedOf = (d: NonNullable<DemoList["demos"]>[number]) => pinned.find((c) =>
    d.pinned_case_id ? c.id === d.pinned_case_id : c.demo_id ? c.demo_id === d.id : c.display_name === d.title,
  );
  const extraPinned = has(DEMOS_KEY) ? pinned.filter((c) => !demoRows.some((d) => pinnedOf(d)?.id === c.id)) : [];
  const total = demoRows.length + extraPinned.length;

  return (
    <div className="cases">
      <Main>
        <div className="cs-head">
          <div>
            <h1>{copy.cases.title}</h1>
            <p className="cs-sub">{copy.cases.intro}</p>
          </div>
          <span className="cs-actions">
            <Link href="/triage" className="cs-btn ghost">
              Check many products at once
            </Link>
          </span>
        </div>

        {error || demosError ? (
          <div className="mt-6">
            <ErrorBox error={error || demosError} onRetry={load} />
          </div>
        ) : null}
        {!has(DEMOS_KEY) && !demosError && <CasesSkeleton />}
        {total > 0 && (
          <section className="cs-sec" aria-labelledby="demos-h">
            <h2 id="demos-h" className="sr-only">{copy.cases.demos}</h2>
            <p className="cs-fine">{copy.cases.examplesNote(total)}</p>
            <div className="cs-grid">
              {demoRows.map((d, i) => {
                const c = pinnedOf(d);
                return d.pinned_case_id || c ? (
                  <DemoCard key={d.id} c={c ?? publicDemoRow(d)} demo={d} story={i === 0} />
                ) : <LoadDemoCard key={d.id} d={d} />;
              })}
              {extraPinned.map((c) => <DemoCard key={c.id} c={c} />)}
            </div>
          </section>
        )}
        {cases && !signedOut && yours.length > 0 && (
          <section className="cs-sec" aria-labelledby="yours-h">
            <div className="cs-sec-h">
              <h2 id="yours-h">Your checks · {yours.length}</h2>
            </div>
            <YourCases cases={yours} onChange={(next) => setCases(put<CachedList>(LIST_KEY, { cases: [...pinned, ...next], signedOut }).cases)} />
          </section>
        )}
        <WorkspacePanel />
      </Main>
    </div>
  );
}

// "Heat gun, 2022 setup (Kobalt 12.5-amp)": the name, and the line under it.
export function splitTitle(t: string | null | undefined): { name: string; what?: string } {
  const s = (t ?? "").trim();
  const i = s.indexOf(", ");
  if (i < 0) return { name: s };
  const what = s.slice(i + 2);
  return { name: s.slice(0, i), what: what.charAt(0).toUpperCase() + what.slice(1) };
}

// The answer's status in plain words (P2-Cases mock).
function RouteChip({ route }: { route: string | null | undefined }) {
  if (route === "auto") return <span className="cs-chip ok">Answered on its own</span>;
  if (route === "needs_review") return <span className="cs-chip warn">Needs a broker&apos;s review</span>;
  if (route === "needs_info") return <span className="cs-chip warn">Needs more facts</span>;
  return <span className="cs-chip grey">Draft</span>;
}

function PastDecision({ country, ruling }: { country: string; ruling?: string }) {
  return (
    <p className="cs-fine">
      Past official decision:{" "}
      <span className="m" style={{ color: "var(--ink)" }}>
        {country}
        {ruling ? ` · ${ruling}` : ""}
      </span>
    </p>
  );
}

// Per-family checks where Unde and CBP differ on the starting setup:
// D171 (23 checks, 7 differ) and D661 live checks (6, 1 differs).
const FAMILY_CHECKS = [{ n: 23, off: 7 }, { n: 6, off: 1 }];
export function Disagreement() {
  const total = FAMILY_CHECKS.reduce((a, b) => a + b.n, 0);
  const off = FAMILY_CHECKS.reduce((a, b) => a + b.off, 0);
  const tiles = FAMILY_CHECKS.flatMap(({ n, off: o }) => Array.from({ length: n }, (_, i) => i < o));
  return (
    <span className="mt-2 block">
      <span className="read block max-w-[90ch]">{copy.cases.recorded.disagreement}</span>
      <span
        role="img"
        aria-label={`${total} checks: ${total - off} agree with CBP, ${off} differ`}
        className="mt-1.5 grid max-w-[28rem] gap-[2px]"
        style={{ gridTemplateColumns: `repeat(${total}, minmax(0, 1fr))` }}
      >
        {tiles.map((differs, i) => (
          <i key={i} data-differs={differs} className={cx("h-3 rounded-[1px] border", differs ? "border-ink bg-ink" : "border-edge bg-wash")} />
        ))}
      </span>
      <span className="mt-1 block text-[11px]">{total - off} agree · {off} differ</span>
    </span>
  );
}

// An example not yet run here (no pinned case): the same card shape as
// DemoCard, with the past official decision as the headline.
export function LoadDemoCard({ d }: { d: NonNullable<DemoList["demos"]>[number] }) {
  const held = heldOf(d.cbp_held);
  const title = splitTitle(d.title);
  // Not one big link: the card holds its own link to the committed run, and
  // a link inside a link is invalid HTML. The title link covers the card
  // (cs-cover) so the whole card still opens the example; the run link sits
  // above it (relative z-10).
  return (
    <article className="cs-card">
      <div>
        <Link href={`/cases/new?demo=${encodeURIComponent(d.id ?? "")}`} className="cs-title cs-cover">
          {title.name}
        </Link>
        {title.what && <p className="cs-what">{title.what}</p>}
      </div>
      {held && (
        <span className="cs-country">
          <Country name={held.country} size={20} />
        </span>
      )}
      <span className="cs-chip grey whitespace-normal">{d.has_plan ? copy.cases.recorded.planRuns : copy.cases.recorded.unseeded}</span>
      {held && <PastDecision country={held.country} ruling={held.ruling} />}
      {d.recorded && <RecordedRun r={d.recorded} />}
      <div className="cs-foot">
        <span style={{ color: "var(--ok)" }}>Open example →</span>
      </div>
    </article>
  );
}

// A demo's recorded development run (D191): the engine's answer beside CBP's
// holding, shown whether or not it agreed, so a disagreement is visible
// before anyone runs the demo here.
function RecordedRun({ r }: { r: NonNullable<NonNullable<DemoList["demos"]>[number]["recorded"]> }) {
  const T = copy.cases.recorded;
  return (
    <div>
    {r.best_plan && <p className="cs-fine">Recorded plan: {r.best_plan_words ?? r.best_plan}</p>}
    <details className="relative z-10 border-t border-line pt-2 text-xs" title={`${r.run}. ${r.file}`}>
      <summary className="flex min-h-11 cursor-pointer list-none flex-wrap items-center gap-2 sm:min-h-6 [&::-webkit-details-marker]:hidden">
        <span aria-hidden="true" className="text-dim">
          ▸
        </span>
        <span className="eyebrow">{T.label}</span>
        <Country name={r.engine_origin} />
        <Chip tone={r.agrees_with_cbp ? "ok" : "fail"}>{r.agrees_with_cbp ? T.agrees : T.disagrees}</Chip>
      </summary>
      <span className="mt-1 flex flex-col gap-1">
      <span className="text-dim">{r.run}</span>
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span>
          {T.engine} <Country name={r.engine_origin} />
        </span>
        <span className="text-dim">{originConfCaption(originConf({ confidence: r.stated_confidence, calibrated_confidence: r.calibrated_confidence }))}</span>
      </span>
      {r.best_plan ? (
        <span className="text-dim">
          {T.plan(r.best_plan_words ? r.best_plan_words.replace(/^Move /, "move ") : r.best_plan, conf(r.plan_check), r.plan_ruling ?? "")}
          {r.best_plan_includes?.length ? <span className="mt-0.5 block">{T.includes(r.best_plan_includes)}</span> : null}
        </span>
      ) : null}
      {r.file && (
        <a
          href={`https://github.com/kendramoss/wassup-hackathon-2026/blob/main/${encodeURI(r.file)}`}
          target="_blank"
          rel="noreferrer"
          className="relative z-10 self-start text-ok underline underline-offset-2 max-sm:inline-flex max-sm:min-h-11 max-sm:items-center"
        >
          {T.recordLink}
        </a>
      )}
      </span>
    </details>
    </div>
  );
}

// The card's demo entry, when known, gives the past official decision for a
// demo whose case has no current origin recorded (the dryer latches, judge
// panel round 3). It reads "China (N328954)" or "Thailand (N359371, scenario I)".
const heldOf = (s?: string | null) => {
  const h = (s ?? "").trim();
  const cut = h.indexOf(" (");
  return h ? { country: cut < 0 ? h : h.slice(0, cut), ruling: cut < 0 ? undefined : h.slice(cut + 2).replace(/\)$/, "") } : undefined;
};

export function DemoCard({ c, demo, story = false }: {
  c: ExampleSummary;
  demo?: NonNullable<DemoList["demos"]>[number];
  story?: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const [full, setFull] = useState<CaseResponse | null>(() => peek<CaseResponse>(caseKey(c.id)) ?? null);
  const [change, setChange] = useState<ActualChangeExtras | null>(null);
  const [detailError, setDetailError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const loadDetails = async () => {
    if (busy || loaded) return;
    setBusy(true);
    setDetailError(null);
    try {
      const [f, d] = await Promise.all([
        has(caseKey(c.id)) ? Promise.resolve(peek<CaseResponse>(caseKey(c.id))!) : cacheLoad(caseKey(c.id), () => api.exampleCase(c.id)),
        demo?.id && demo.has_plan
          ? (has(demoKey(demo.id)) ? Promise.resolve(peek<Awaited<ReturnType<typeof api.demo>>>(demoKey(demo.id))!) : cacheLoad(demoKey(demo.id), () => api.demo(demo.id!)))
          : Promise.resolve(null),
      ]);
      setFull(f);
      setChange((d?.plan?.actual_change as ActualChangeExtras | undefined) ?? null);
      setLoaded(true);
    } catch (e) {
      setDetailError(e);
    } finally {
      setBusy(false);
    }
  };
  const held = heldOf(demo?.cbp_held);
  const title = splitTitle(demo?.title ?? c.display_name);
  return (
    <article className={cx("cs-card", story && "cs-feature")}>
      <div>
        <Link href={caseHref(c)} className="cs-title"><h3>{title.name}</h3></Link>
        {title.what && <p className="cs-what">{title.what}</p>}
      </div>
      {held && <PastDecision country={held.country} ruling={held.ruling} />}
      {demo?.recorded ? <RecordedRun r={demo.recorded} /> : <p className="cs-fine">Recorded result not available.</p>}
      {demo?.recorded && <p className="cs-fine">Committed development run, not the current saved check.</p>}
      <details onToggle={(e) => {
        setExpanded(e.currentTarget.open);
        if (e.currentTarget.open) void loadDetails();
      }}>
        <summary className="relative z-10 min-h-11 cursor-pointer py-3 text-sm text-ok">Saved check details</summary>
        {expanded && busy && <p role="status" className="cs-fine">Loading saved check…</p>}
        {expanded && detailError ? <div role="alert" className="cs-fine">Could not load saved check details. <button type="button" className="min-h-11 text-ok underline" onClick={() => void loadDetails()}>Try again</button></div> : null}
        {expanded && loaded && <DemoCardBody c={{
          ...c,
          predicted_origin: full?.prediction?.origin_country ?? c.predicted_origin,
          triage_route: full?.triage?.route ?? c.triage_route,
          confidence: full?.prediction?.confidence ?? c.confidence,
          calibrated_confidence: full?.prediction?.calibrated_confidence ?? c.calibrated_confidence,
        }} demo={demo} story={story} full={full} change={change} />}
      </details>
      <Link href={caseHref(c)} className="cs-foot text-ok">Open saved check →</Link>
    </article>
  );
}

// The finished card, drawn once its case (and plan record) are in.
export function DemoCardBody({ c, demo, story = false, full, change }: { c: ExampleSummary; demo?: NonNullable<DemoList["demos"]>[number]; story?: boolean; full: CaseResponse | null; change: ActualChangeExtras | null }) {
  const own = full ? currentOrigin(full) : undefined;
  const cur = own?.country ? own : heldOf(demo?.cbp_held);
  const best = full?.plan?.plans?.[0];
  const match = backtestMatch(full?.plan?.backtest, { change, product: full?.product, move: best?.move });
  const compared = (full as (CaseResponse & { targets?: { ranked?: unknown[] } }) | null)?.targets?.ranked?.length ?? 0;
  const differs = Boolean(cur?.country && c.predicted_origin && cur.country.toLowerCase() !== c.predicted_origin.toLowerCase());
  const title = splitTitle(c.display_name);
  const net = best ? netText(best) : "";
  // The one example with a later decision on record (CBP changed its answer
  // after the maker moved parts) is the full story: a wide card (canvas 01).
  const later = laterDecision(change);
  const v = later && full?.plan?.backtest ? backtestView(full.plan.backtest, { change, product: full.product, move: best?.move }) : undefined;
  if (story && later && cur?.country && later.country !== cur.country) {
    const year = (r?: string) => full?.precedents_detail?.find((x) => x.id === r)?.date?.slice(0, 4) || /(?:19|20)\d{2}/.exec(`${c.display_name ?? ""} ${title.what ?? ""} ${demo?.title ?? ""}`)?.[0];
    return (
      <Link href={caseHref(c)} className="cs-card cs-feature" title={originConfCaption(originConf(c))}>
        <div className="flex items-start justify-between gap-2">
          <div>
            <h3>{title.name}</h3>
            {title.what && <p className="cs-what">{title.what}</p>}
          </div>
          <span className="cs-chip ok">The full story</span>
        </div>
        <div className="cs-story" aria-label={`Customs said ${cur.country}, then ${later.country}`}>
          <span className="cs-fine">Customs:</span>
          <span className="cs-then">
            <Country name={cur.country} size={22} /> <span className="cs-fine">{year(cur.ruling) ?? ""}</span>
          </span>
          <span aria-hidden="true" className="text-ok">→</span>
          <span className="cs-then">
            <Country name={later.country} size={22} /> <span className="cs-fine">{later.year}</span>
          </span>
        </div>
        <p className="cs-fine" style={{ color: "var(--ink)" }}>
          {later.year}: Customs said {later.country} ({later.ruling}).
          {v && v.changed.length ? ` Our plan, run on the earlier setup, picks ${v.moved.length} of the ${v.changed.length} parts the maker moved.` : ""}
        </p>
        <div className="flex flex-wrap gap-2">
          {c.triage_route === "needs_review" ? <span className="cs-chip warn">{year(cur.ruling) ?? "Earlier"} answer: a broker should check</span> : <RouteChip route={c.triage_route} />}
          <span className="cs-chip ok">
            {later.year}: Customs said {later.country}
          </span>
        </div>
        <div className="cs-foot flex flex-wrap items-center justify-between gap-3">
          <span>
            {best ? (
              <>
                <b>Plan</b> · Move {movePhrase(best)} to {full?.plan?.target} · {/^[−$]/.test(net) ? `about ${net} a year` : net} <span className="d">(example figures)</span>
              </>
            ) : null}
          </span>
          <span className="cs-btn ink">Open the full story →</span>
        </div>
      </Link>
    );
  }
  return (
    <Link href={caseHref(c)} className="cs-card" title={originConfCaption(originConf(c))}>
      <div>
        <h3>{title.name}</h3>
        {title.what && <p className="cs-what">{title.what}</p>}
      </div>
      <AlertBadge n={c.ruling_alerts} />
      <span className="cs-country">
        <Country name={c.predicted_origin} size={20} />
      </span>
      <RouteChip route={c.triage_route} />
      {cur?.country && (
        <>
          <PastDecision country={cur.country} ruling={cur.ruling} />
          {differs && <p className="cs-fine">UndeLabs gives a different answer. Plans start from the official decision.</p>}
        </>
      )}
      <div className="cs-foot">
        {best ? (
          <>
            <b>Plan</b> · Move {movePhrase(best)} to {full?.plan?.target} ·{" "}
            {full?.plan_economics_stale ? (
              copy.stale.title.toLowerCase()
            ) : (
              <>
                {/^[−$]/.test(net) ? `about ${net}${best.operations ? "" : " a year"}` : net}
                {best.operations ? " · modelled terms only" : ""}
              </>
            )}
            {match.matches ? " · matches the real change" : ""} <span className="d">(example figures)</span>
          </>
        ) : full?.plan ? (
          <span className="d">No plan found</span>
        ) : compared > 0 ? (
          <span>{compared} countries compared</span>
        ) : full && !full.product ? (
          <span className="d">{copy.cases.recorded.originOnly}</span>
        ) : (
          <span className="d">No plan yet</span>
        )}
      </div>
    </Link>
  );
}

export function YourCases({ cases, onChange }: { cases: CaseSummary[]; onChange: (c: CaseSummary[]) => void }) {
  const [renaming, setRenaming] = useState<string | null>(null);
  const [confirming, setConfirming] = useState<string | null>(null);
  const [rowError, setRowError] = useState<{ id: string; error: unknown } | null>(null);
  // #605: the ⋯ trigger unmounts with the row it replaces, so remember which
  // one to focus again when the confirmation is cancelled. #622: by case id,
  // since two cases can share a display name.
  const restoreFocusRef = useRef<string | null>(null);
  useEffect(() => {
    if (confirming || !restoreFocusRef.current) return;
    const id = restoreFocusRef.current;
    restoreFocusRef.current = null;
    [...document.querySelectorAll<HTMLButtonElement>("button[data-row-menu-trigger]")]
      .find((button) => button.dataset.rowMenuTrigger === id)
      ?.focus();
  }, [confirming]);

  const rename = async (id: string, name: string) => {
    const old = cases.find((c) => c.id === id)?.display_name;
    setRenaming(null);
    if (!name.trim() || name.trim() === old) return;
    onChange(cases.map((c) => (c.id === id ? { ...c, display_name: name.trim() } : c)));
    try {
      await api.rename(id, name.trim());
    } catch (e) {
      onChange(cases.map((c) => (c.id === id ? { ...c, display_name: old ?? c.display_name } : c)));
      setRowError({ id, error: e });
    }
  };
  const remove = async (id: string) => {
    try {
      await api.deleteCase(id);
      setConfirming(null);
      onChange(cases.filter((c) => c.id !== id));
    } catch (e) {
      setRowError({ id, error: e });
    }
  };

  // Below 640 px each row stacks (judge panel round 10, N7): the header row
  // is hidden, every cell gives its column name, and nothing scrolls
  // sideways. From 640 px up it is the table it was.
  const col = copy.cases.columns;
  const [onlyFollowUp, setOnlyFollowUp] = useState(false);
  const [now] = useState(() => Date.now());
  const waiting = followUpRows(cases, now).length;
  const shown = onlyFollowUp ? followUpRows(cases, now) : cases;
  return (
    <>
      <div className="mb-3 flex flex-col items-start gap-1.5">
        <button
          type="button"
          aria-pressed={onlyFollowUp}
          onClick={() => setOnlyFollowUp((v) => !v)}
          className={cx(
            "inline-flex min-h-11 items-center gap-2 rounded-[2px] border px-3 text-[13px]",
            onlyFollowUp ? "border-ink bg-white font-medium" : "border-line bg-white hover:border-edge",
          )}
        >
          Needs follow-up · {waiting}
        </button>
        <details className="text-[12.5px] text-dim">
          <summary className="inline-flex min-h-11 cursor-pointer items-center text-ok">What counts</summary>
          <p className="read max-w-[70ch]">
            Checks where a broker asked for changes, a broker link ends within {FOLLOW_UP_HOURS} hours, or a cited ruling was revoked or modified. Approved links are not counted.
          </p>
        </details>
      </div>
      {shown.length === 0 && <p className="duo mb-3 text-sm text-dim">Nothing needs follow-up.</p>}
      <ScrollX label="Your checks">
        <table data-stacks-below="sm" className="w-full border-collapse border border-edge bg-sheet text-[13px] shadow-[4px_4px_0_var(--shadow)] max-sm:block sm:min-w-[760px]">
          <thead className="max-sm:hidden">
            <tr>
              {[...copy.cases.columns, ""].map((h, i) => (
                <th key={i} scope="col" className="border-b border-line bg-paper px-3.5 py-2.5 text-left text-[11px] font-medium uppercase tracking-[0.08em] text-dim">
                  {h || <span className="sr-only">Actions</span>}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="max-sm:block">
            {shown.map((c) => {
              const n = stepIndex[c.step] ?? 1;
              if (confirming === c.id)
                return (
                  <tr
                    key={c.id}
                    className="border-b border-line bg-fail-wash max-sm:block"
                    onKeyDown={(e) => {
                      if (e.key === "Escape") {
                        e.preventDefault();
                        setConfirming(null);
                      }
                    }}
                  >
                    <td colSpan={7} className="px-3.5 py-3 max-sm:block">
                      <span className="duo text-fail">
                        Delete &ldquo;{c.display_name}&rdquo;? Its prediction, plans and drafts are removed.
                      </span>
                      <span className="ml-3 inline-flex gap-2">
                        <Button className="min-h-8 border-fail bg-fail px-3 py-1 text-[12.5px] text-white shadow-none" onClick={() => remove(c.id)}>
                          Delete check
                        </Button>
                        <Button variant="ghost" autoFocus className="min-h-8 px-3 py-1 text-[12.5px]" onClick={() => setConfirming(null)}>
                          Cancel
                        </Button>
                      </span>
                    </td>
                  </tr>
                );
              return (
                <tr key={c.id} className="border-b border-line last:border-0 hover:bg-paper max-sm:relative max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] max-sm:gap-x-3 max-sm:gap-y-2 max-sm:px-3.5 max-sm:py-3">
                  <td className="min-w-0 px-3.5 py-3 max-sm:col-span-2 max-sm:p-0 max-sm:pr-10">
                    {renaming === c.id ? (
                      <RenameField value={c.display_name} onDone={(v) => (v === null ? setRenaming(null) : rename(c.id, v))} />
                    ) : (
                      <Link href={caseHref(c)} className="block font-medium [overflow-wrap:anywhere] hover:underline max-sm:flex max-sm:min-h-11 max-sm:items-center">
                        {c.display_name}
                      </Link>
                    )}
                    <span className="text-xs text-dim">Check date {formatDate(c.date)}</span>
                    <AlertBadge n={c.ruling_alerts} />
                    <ReviewReading c={c} />
                    {rowError?.id === c.id && (
                      <span role="alert" className="block text-xs text-fail">
                        {(rowError.error as Error).message}
                      </span>
                    )}
                  </td>
                  <td data-label={col[1]} className={cx(stack, "text-[17px] tracking-[-0.03em]")}>
                    {c.predicted_origin ? <Country name={c.predicted_origin} size={13} /> : <span className="text-sm text-dim">{copy.cases.notAnalysed}</span>}
                    {c.answers_note && copy.cases.answers[c.answers_note] ? (
                      <span data-answers-note={c.answers_note} className={cx("block text-xs tracking-normal", c.answers_note === "added" ? "text-ask" : "text-dim")}>
                        {copy.cases.answers[c.answers_note]}
                      </span>
                    ) : null}
                  </td>
                  <td data-label={col[2]} className={cx(stack, "max-sm:[&_span]:whitespace-normal")}>
                    <StatusChip route={c.triage_route} />
                  </td>
                  <td data-label={col[3]} className={cx(stack, "text-xs", watchOf(c).attention ? "font-medium text-ask" : c.watch_status ? "text-ok" : "text-dim")}>
                    {watchOf(c).label}
                  </td>
                  <td data-label={col[4]} className={stack}>{c.scenario_count || "—"}</td>
                  <td data-label={col[5]} className={cx(stack, "text-dim")}>
                    Step {n} of 4 · {stepNames[n - 1]}
                  </td>
                  <td className="px-2 py-3 text-right max-sm:absolute max-sm:right-1.5 max-sm:top-2 max-sm:p-0">
                    <RowMenu
                      c={c}
                      onRename={() => setRenaming(c.id)}
                      onDelete={() => {
                        restoreFocusRef.current = c.id;
                        setConfirming(c.id);
                      }}
                    />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </ScrollX>
    </>
  );
}

// A data cell: a table cell from 640 px up; below it a block that names its
// column above the value (the header row is hidden there).
const stack =
  "px-3.5 py-3 max-sm:block max-sm:p-0 max-sm:before:block max-sm:before:text-[11px] max-sm:before:font-medium max-sm:before:uppercase max-sm:before:tracking-[0.08em] max-sm:before:text-dim max-sm:before:content-[attr(data-label)]";

function RenameField({ value, onDone }: { value: string; onDone: (v: string | null) => void }) {
  const [v, setV] = useState(value);
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    ref.current?.select();
  }, []);
  return (
    <input
      ref={ref}
      aria-label="Check name (Enter saves, Esc cancels)"
      maxLength={200}
      className="w-full rounded-[2px] border border-ok bg-white px-2 py-1 text-[13px]"
      value={v}
      onChange={(e) => setV(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") onDone(v);
        if (e.key === "Escape") onDone(null);
      }}
      onBlur={() => onDone(v)}
    />
  );
}

function RowMenu({ c, onRename, onDelete }: { c: CaseSummary; onRename: () => void; onDelete: () => void }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  // #553: a menu opened from the keyboard must land focus on its first item,
  // but a mouse click should leave the pointer user's focus alone.
  const keyboardOpen = useRef(false);
  useEffect(() => {
    if (!open) {
      keyboardOpen.current = false;
      return;
    }
    if (keyboardOpen.current) menuRef.current?.querySelector<HTMLElement>('[role="menuitem"]:not([disabled])')?.focus();
    const close = (e: MouseEvent | KeyboardEvent) => {
      if (e instanceof KeyboardEvent ? e.key === "Escape" : !ref.current?.contains(e.target as Node)) {
        setOpen(false);
        // Esc returns keyboard focus to the ⋯ button.
        if (e instanceof KeyboardEvent) ref.current?.querySelector<HTMLButtonElement>("button[aria-expanded]")?.focus();
      }
    };
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", close);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", close);
    };
  }, [open]);
  // #553: arrow/Home/End navigation for a role=menu, skipping disabled items.
  const onMenuKeyDown = (e: ReactKeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp" && e.key !== "Home" && e.key !== "End") return;
    e.preventDefault();
    const items = [...(menuRef.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? [])];
    if (!items.length) return;
    const active = document.activeElement;
    const i = active ? items.indexOf(active as HTMLElement) : -1;
    const next = e.key === "Home" ? 0 : e.key === "End" ? items.length - 1 : i < 0 ? 0 : (i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
    items[next]?.focus();
  };
  return (
    <div
      className="relative inline-block"
      ref={ref}
      // #539: close the ⋯ menu when keyboard focus leaves the whole widget,
      // not only on Escape or an outside mouse click.
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOpen(false);
      }}
    >
      <button
        type="button"
        aria-label={`Actions for ${c.display_name}`}
        data-row-menu-trigger={c.id}
        aria-expanded={open}
        className="min-h-11 min-w-11 px-2 py-1 text-base text-dim hover:text-ink sm:min-h-0 sm:min-w-0"
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") keyboardOpen.current = true;
          if (e.key === "ArrowDown" && !open) {
            e.preventDefault();
            keyboardOpen.current = true;
            setOpen(true);
          }
        }}
        onClick={() => setOpen((o) => !o)}
      >
        ⋯
      </button>
      {open && (
        <div
          role="menu"
          aria-label={`Actions for ${c.display_name}`}
          ref={menuRef}
          onKeyDown={onMenuKeyDown}
          className="absolute right-0 z-20 mt-1 w-40 border border-edge bg-sheet py-1 text-left text-[13px] shadow-[4px_4px_0_var(--shadow)]"
        >
          <Link role="menuitem" href={caseHref(c)} className="block px-3 py-1.5 hover:bg-wash max-sm:flex max-sm:min-h-11 max-sm:items-center">
            Open
          </Link>
          <button role="menuitem" type="button" disabled={caseReadOnly(c)} title={caseReadOnly(c) ? VIEWER_REASON : undefined} className="block w-full px-3 py-1.5 text-left max-sm:min-h-11 hover:bg-wash disabled:text-dim disabled:hover:bg-transparent" onClick={() => (setOpen(false), onRename())}>
            Rename
          </button>
          <button role="menuitem" type="button" disabled={caseReadOnly(c)} title={caseReadOnly(c) ? VIEWER_REASON : undefined} className="block w-full px-3 py-1.5 text-left max-sm:min-h-11 text-fail hover:bg-fail-wash disabled:text-dim disabled:hover:bg-transparent" onClick={() => (setOpen(false), onDelete())}>
            Delete check…
          </button>
        </div>
      )}
    </div>
  );
}

// The newest broker link's status, and when a waiting link ends.
function ReviewReading({ c }: { c: CaseSummary }) {
  const r = reviewRowReading(c);
  if (!r) return null;
  return (
    <span className={cx("block text-xs", r.tone === "ask" ? "font-medium text-ask" : "text-dim")}>
      Broker: {r.label}
      {r.expires ? ` · link ends ${formatDate(r.expires)}` : ""}
    </span>
  );
}

// CBP changed a ruling the case relies on (D480): one line under the name.
function AlertBadge({ n }: { n?: { final: number; proposed: number } | null }) {
  const b = badgeText(n);
  if (!b) return null;
  return <span className={cx("block text-xs", b.attention ? "font-medium text-ask" : "text-dim")}>{b.text}</span>;
}

// The list row's watch reading; the same rule as the case page (watch-state).
function watchOf(c: { watch_status: string | null; watch_basis?: string | null; watch_route?: string | null }) {
  return watchView(c.watch_status, c.watch_basis, c.watch_route as "auto" | "needs_review" | "needs_info" | null);
}

// "CBP ruling N357771 (29 Jan 2026): CBP held Thailand" from the example's
// record of the real change, as a later decision to show beside the first.
function laterDecision(change: ActualChangeExtras | null): { ruling: string; year: string; country: string } | null {
  const src = (change as Record<string, unknown> | null)?._source;
  if (typeof src !== "string") return null;
  const m = /\b([NH]\d{6})\b.*?(\d{4})\).*?held ([A-Z][A-Za-z ]+?)\s*$/.exec(src);
  return m ? { ruling: m[1], year: m[2], country: m[3] } : null;
}
