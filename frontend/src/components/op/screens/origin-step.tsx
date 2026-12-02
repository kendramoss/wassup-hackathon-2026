"use client";

import { canPlan } from "@/lib/families";
import { watchView } from "@/lib/watch-state";
import { conflictLean } from "@/lib/conflict";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState, type ReactNode } from "react";
import { api, type CaseResponse, type Scenario } from "@/lib/api/client";
import { asToday, readsDiffer } from "@/lib/plan-check";
import { VIEWER_REASON, caseReadOnly, writeGate } from "@/lib/roles";
import { copy } from "@/lib/copy";
import { formatDate, formatMonth, isProxy, originConf, originConfCaption, shortSubject } from "@/lib/format";
import { HistoryDrawer } from "../history-drawer";
import { CaseShell, currentOrigin, type CaseCtx } from "../case-shell";
import { DemoNote, ErrorBox, Footer, Main, Next, StepEyebrow } from "../chrome";
import { Audit, RulingsList } from "../evidence";
import { Button, ButtonLink, Chip, Country, Flag, Fold, Panel, RulingLink, StatusChip, cx } from "../ui";
import { planTarget } from "../plan-target";
import { ReviewNote } from "../review-note";
import { RuleCheckPanel } from "../rule-check";
import { RcepCheck } from "../rcep-check";
import { CanadaCheck } from "../canada-check";
import { CbsaRulings } from "../cbsa-rulings";
import { OriginRulesCheck } from "../origin-rules-check";
import { FamilyIntakePanel } from "../family-intake";
import { UsmcaCheck } from "../usmca-check";
import { JapanPreference } from "../japan-preference";
import { regimeOf } from "@/lib/regime";
import { hasFollowUps, marketOf } from "@/lib/market";
import { MarketTag } from "../market-picker";
import { blankAnswers, buildAnswerPayload, reconcileAnswers, type AnswerState } from "@/lib/answer-state";

export function OriginStep() {
  return <CaseShell tab="origin">{(ctx) => <Result {...ctx} />}</CaseShell>;
}

function Result(ctx: CaseCtx) {
  const { c } = ctx;
  if (c.jurisdiction === "jp" && (c.prediction?.japan_preference || c.jurisdiction_detail?.supported)) return <JapanPreference c={c} setCase={ctx.setCase} />;
  // A market with no origin engine (D680): no answer was made, so there is
  // no verdict to show, only what to do next.
  if (ctx.c.jurisdiction_detail?.supported === false) return <UnsupportedMarket c={ctx.c} />;
  // Canada is a rules-only market (D725): the marking-rule check, no model answer.
  if (ctx.c.jurisdiction === "ca") return <CanadaMarket c={ctx.c} />;
  // The EU and the UK are rules-only markets (D766): the list-rule check, no model answer.
  if (ctx.c.jurisdiction === "eu" || ctx.c.jurisdiction === "uk") return <OriginRulesMarket c={ctx.c} market={ctx.c.jurisdiction} />;
  return <Answer {...ctx} />;
}

function OriginRulesMarket({ c, market }: { c: CaseResponse; market: "eu" | "uk" }) {
  const m = marketOf(c.jurisdiction);
  return (
    <>
      <section aria-label="Market" className="border-b border-dashed border-guide">
        <div className="column mx-auto max-w-[1240px] px-4 pb-8 pt-10 sm:px-10">
          <StepEyebrow tab="origin" followUps={hasFollowUps(c)}>{copy.market.label}</StepEyebrow>
          <h1 className="mt-1 flex items-center gap-4 text-[44px] font-normal leading-none tracking-[-0.05em] sm:text-[64px]">
            {m.flag ? <Flag country={m.flag} size={44} /> : null}
            {m.name}
          </h1>
        </div>
      </section>
      <Main className="flex flex-col gap-4">
        <OriginRulesCheck c={c} market={market} />
        <ChecksLink c={c} />
      </Main>
    </>
  );
}

// ChecksLink opens every check on the same product (#771).
function ChecksLink({ c }: { c: CaseResponse }) {
  return (
    <p className="duo text-[13px]">
      <Link href={`/cases/${encodeURIComponent(c.id ?? "")}/checks`} className="inline-flex min-h-11 items-center text-ok underline underline-offset-2">
        {copy.report.link} →
      </Link>
    </p>
  );
}

function CanadaMarket({ c }: { c: CaseResponse }) {
  const m = marketOf(c.jurisdiction);
  return (
    <>
      <section aria-label="Market" className="border-b border-dashed border-guide">
        <div className="column mx-auto max-w-[1240px] px-4 pb-8 pt-10 sm:px-10">
          <StepEyebrow tab="origin" followUps={hasFollowUps(c)}>{copy.market.label}</StepEyebrow>
          <h1 className="mt-1 flex items-center gap-4 text-[44px] font-normal leading-none tracking-[-0.05em] sm:text-[64px]">
            {m.flag ? <Flag country={m.flag} size={44} /> : null}
            {m.name}
          </h1>
        </div>
      </section>
      <Main className="flex flex-col gap-4">
        <CanadaCheck c={c} auto />
        <CbsaRulings rulings={c.prediction?.canada_rulings} />
        <ChecksLink c={c} />
      </Main>
    </>
  );
}

function UnsupportedMarket({ c }: { c: CaseResponse }) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const m = marketOf(c.jurisdiction);
  const d = c.jurisdiction_detail;
  // The same question, asked as U.S. entry: a new case with the market chosen.
  const asUS = async () => {
    setBusy(true);
    setError(null);
    try {
      const n = await api.predict({
        source_id: c.source_id,
        source_expires_at: c.expires_at,
        date: c.date ?? "",
        facts: c.facts,
        product: c.product,
        family: c.family || undefined,
        display_name: c.display_name || undefined,
        jurisdiction: "us",
      });
      router.push(`/cases/${encodeURIComponent(n.id!)}/origin`);
    } catch (e) {
      setError(e);
      setBusy(false);
    }
  };
  return (
    <>
      <section aria-label="Market" className="border-b border-dashed border-guide">
        <div className="column mx-auto max-w-[1240px] px-4 pb-8 pt-10 sm:px-10">
          <StepEyebrow tab="origin" followUps={hasFollowUps(c)}>{copy.market.label}</StepEyebrow>
          <h1 className="mt-1 flex items-center gap-4 text-[44px] font-normal leading-none tracking-[-0.05em] sm:text-[64px]">
            {m.flag ? <Flag country={m.flag} size={44} /> : null}
            {m.name}
          </h1>
          <p className="read mt-5 max-w-[60ch] text-[17px]">{d?.cue === "Northern Ireland" ? copy.market.northernIreland : copy.market.unsupported(m.phrase)}</p>
          <p className="duo mt-1.5 max-w-[60ch] text-sm text-dim">
            {copy.market.unsupportedNext}
            {d?.source === "detected" && d.cue ? ` Read from your text: “${d.cue}”.` : ""}
          </p>
          {error ? <ErrorBox error={error} onRetry={asUS} /> : null}
        </div>
      </section>
      <Footer>
        <Next>{copy.market.unsupportedNext}</Next>
        <div className="ml-auto">
          <Button onClick={asUS} disabled={busy}>
            {busy ? "Starting…" : copy.market.startUS}
          </Button>
        </div>
      </Footer>
    </>
  );
}

function Answer({ c, setCase }: CaseCtx) {
  const [history, setHistory] = useState(false);
  const p = c.prediction ?? {};
  const route = c.triage?.route;
  const wv = watchView(c.watch?.status, c.watch?.basis, c.watch?.triage?.route);
  const wk = wv.kind;
  // The exception box, not the folded line. A legacy re-check ("recheck")
  // makes no claim either way, so it folds under the evidence instead.
  const watchBoxed = wv.attention && wk !== "recheck";
  // A pinned demo can't re-run its watch, and a legacy watch makes no claim,
  // so the demo explains why instead (D220).
  const demoWatch = Boolean(c.pinned) && wk === "recheck";
  // The same setup read from the parts list (the As today what-if, else the
  // plan search's current-setup row) can give another answer (D220).
  const today = asToday(c.scenarios) ?? (c.plan?.baseline?.prediction && c.product ? ({ product: c.product, prediction: c.plan.baseline.prediction } as Scenario) : undefined);
  const differs = today ? readsDiffer(c, today) : null;
  const regime = regimeOf(c);
  const qs = c.clarify?.questions?.length ?? 0;
  const cited = p.cited_rulings?.length ?? 0;
  const o = originConf(p);
  const us = (c.jurisdiction ?? "us") === "us";
  const noAnswer = !us && !p.origin_country;
  // A check with plants but no plan to search (no product type, #1281).
  const noPlan = us && !regime && Boolean(c.product?.plants?.length) && !canPlan(c);

  // Canvas "Every page, proposed" 03 (1 Dec): the answer and a "how sure"
  // card with the one next step, the reasons, then everything else folded.
  return (
    <>
      {/* The how-sure card spans both rows on the right, so the reasons
          start right under the chips (1 Dec). */}
      <Main className="grid items-start gap-x-10 gap-y-8 lg:grid-cols-[minmax(0,1fr)_340px]">
        <VerdictBand c={c} />
        <div className="flex min-w-0 flex-col gap-6 lg:col-start-1 lg:row-start-2">
        {watchBoxed ? <WatchLine c={c} setCase={setCase} /> : null}
        {differs ? (
          <p role="note" className="border border-dashed border-guide bg-sheet px-4 py-3 text-[15px] text-body">
            {differs} The plan and the other setups use the parts list.
          </p>
        ) : null}
        {p.reasoning || p.key_factors?.length ? (
          <section aria-labelledby="why" className="biz-card p-7">
            <h2 id="why" className="text-base font-semibold">
              {route === "auto" ? copy.result.whyAuto(o) : `Why ${p.origin_country || "this country"}`}
            </h2>
            {p.reasoning ? <p className="read mt-3 text-base leading-relaxed text-body">{p.reasoning}</p> : null}
            {p.key_factors?.length ? (
              <p className="duo mt-3 text-sm text-dim">
                <span className="mr-2 font-medium text-ink">{copy.result.keyFactors}</span>
                {p.key_factors.join("; ")}
              </p>
            ) : null}
          </section>
        ) : null}
        <RuleCheckPanel c={c} />
        <CanadaCheck c={c} />
        <FamilyIntakePanel c={c} setCase={setCase} />
        {route === "needs_review" && !qs && !regime ? <ReviewPanel c={c} /> : null}
        <div className="max-w-[880px]">
          {c.clarify?.conflict ? (
            <Fold title="Past decisions disagree" meta="read both">
              <Conflict c={c} />
            </Fold>
          ) : null}
          {qs ? (
            <Fold id="questions" title={`${qs} ${qs === 1 ? "question" : "questions"} U.S. Customs would likely ask`} meta={copy.result.questionsNote} open={!c.pinned}>
              <Questions c={c} setCase={setCase} />
            </Fold>
          ) : null}
          {c.answers?.length ? (
            <Fold title="Your answers" meta={c.answers.length}>
              <ul className="duo flex flex-col gap-2 text-[13px]">
                {c.answers.map((a, i) => (
                  <li key={i}>
                    <span className="text-dim">{a.question}</span>
                    <br />
                    {a.answer}
                  </li>
                ))}
              </ul>
            </Fold>
          ) : null}
          {c.precedents_detail?.length ? (
            <Fold title={<Tech>Past decisions it read</Tech>} meta={`${c.precedents_detail.length} read${cited ? `, ${cited} used` : ""}`}>
              <RulingsSummary c={c} />
            </Fold>
          ) : null}
          <Fold title={<Tech>Other trade rules</Tech>} meta={(c.jurisdiction ?? "us") === "us" ? "RCEP, USMCA" : "RCEP"}>
            <RcepCheck c={c} />
            {(c.jurisdiction ?? "us") === "us" ? <UsmcaCheck key={c.product?.hts ?? ""} c={c} /> : null}
          </Fold>
          {noAnswer ? null : (
          <Fold title={<Tech>How sure is calculated</Tech>} meta={originConfCaption(o)}>
            <p className="duo text-[13px] text-body">{o.calibrated ? copy.terms.calibrated.text : copy.terms.stated.text}</p>
            <p className="duo mt-2 text-[13px] text-dim">It answers on its own from {o.bar.toFixed(2)}; below that, a person checks it.</p>
          </Fold>
          )}
          {!watchBoxed ? (
            <Fold title={<Tech>Ruling watch</Tech>} meta={demoWatch ? "not available on this example" : c.watch ? (wk === "recheck" ? wv.label.toLowerCase() : `${wk === "unchanged" ? "unchanged" : "checked"}, ${formatDate(c.watch.checked_at)}`) : "not re-checked"}>
              {demoWatch ? <DemoWatchNote c={c} /> : <WatchLine c={c} setCase={setCase} />}
            </Fold>
          ) : null}
          {/* Plain words first; model and prompt ids sit here (#93). */}
          <Fold title={<Tech>Run details and history</Tech>} meta={c.history?.length ? `${c.history.length} ${c.history.length === 1 ? "run" : "runs"}` : undefined}>
            <Audit>
              Read {p.precedents?.length ?? 0} CBP rulings dated before {formatDate(c.date)}
              {isProxy(c.llm_provider) ? ` · ${copy.proxy}` : ""}
              {c.history?.length ? (
                <>
                  {" · "}
                  <button type="button" className="inline-flex min-h-6 items-center text-ok underline underline-offset-2" onClick={() => setHistory(true)}>
                    History ({c.history.length})
                  </button>
                </>
              ) : null}
            </Audit>
            <p className="duo mt-1 text-xs text-dim">
              Model {c.model_ids?.engine} · prompt {c.prompt_versions?.engine}
              {c.prompt_versions?.clarify && c.clarify ? ` · questions ${c.prompt_versions.clarify}` : ""}
              {c.triage?.route ? ` · route ${c.triage.route}` : ""}
            </p>
          </Fold>
        </div>
        {/* The one main button also sits in the steps row (canvas 03). */}
        <Footer>
          <Next>
            {noAnswer
              ? "Add the tariff (HS) codes to run this country's origin rules."
              : !us
                ? "Have a broker review this origin."
                : regime
                  ? "Have a broker review this origin."
                  : noPlan
                    ? "Have a broker review this origin. To plan a move, add the product type."
                  : `Plan a move to ${planTarget(c) ?? "another country"}, or have a broker review this origin.`}
          </Next>
          <div className="ml-auto flex flex-wrap items-center gap-2.5">
            {noAnswer ? (
              <ButtonLink href={`/cases/new?from=${encodeURIComponent(c.id ?? "")}`}>Add the tariff codes →</ButtonLink>
            ) : !us ? null : regime ? (
              <ButtonLink href={`/cases/${encodeURIComponent(c.id ?? "")}/draft`}>Draft for a broker →</ButtonLink>
            ) : noPlan ? (
              <>
                <ButtonLink variant="ghost" href={`/cases/new?from=${encodeURIComponent(c.id ?? "")}`}>
                  Add the product type
                </ButtonLink>
                <ButtonLink href={`/cases/${encodeURIComponent(c.id ?? "")}/draft`}>Draft for a broker →</ButtonLink>
              </>
            ) : c.product?.plants?.length ? (
              <ButtonLink href={`/cases/${encodeURIComponent(c.id ?? "")}/plan${planTarget(c) ? `?target=${encodeURIComponent(planTarget(c)!)}` : ""}`}>
                Plan a move{planTarget(c) ? <> to <Flag country={planTarget(c)} size={12} /> {planTarget(c)}</> : null} →
              </ButtonLink>
            ) : (
              <ButtonLink href={`/cases/new?from=${encodeURIComponent(c.id ?? "")}`}>Add parts and plants →</ButtonLink>
            )}
          </div>
        </Footer>
        {/* The disclaimer box becomes one footnote at the end. */}
        <div className="max-w-[880px] border-t border-line pt-3.5">
          <ReviewNote place="origin" c={c} />
        </div>
        </div>
      </Main>
      {history && <HistoryDrawer c={c} onClose={() => setHistory(false)} />}
    </>
  );
}

// A fold's "Technical" tag: detail most readers can skip.
function Tech({ children }: { children: ReactNode }) {
  return (
    <>
      {children}
      <span className="ml-2 rounded-md bg-wash px-2 py-0.5 text-xs font-normal text-dim">Technical</span>
    </>
  );
}

export function VerdictBand({ c }: { c: CaseResponse }) {
  const p = c.prediction ?? {};
  const regime = regimeOf(c);
  const cur = currentOrigin(c);
  const route = c.triage?.route;
  const o = originConf(p);
  const enc = encodeURIComponent(c.id ?? "");
  const target = planTarget(c);
  const pct = (v: number | null | undefined) => (typeof v === "number" ? `${Math.round(v * 100)}%` : "—");
  const qs = c.clarify?.questions?.length ?? 0;
  const market = marketOf(c.jurisdiction);
  // Plans and ruling requests are for U.S. Customs only (#1255). A rules
  // check elsewhere without an answer needs tariff codes, nothing else.
  const us = (c.jurisdiction ?? "us") === "us";
  const noAnswer = !us && !p.origin_country;
  return (
    <>
      {/* The country is the headline; one sentence and the chips (#147, canvas 03). */}
      <section aria-label="Likely origin" className="flex min-w-0 flex-col gap-4 lg:col-start-1 lg:row-start-1">
        <StepEyebrow tab="origin">{`${copy.result.eyebrow} for ${(c.jurisdiction ?? "us") === "us" ? "U.S. Customs" : market.name}`}</StepEyebrow>
        <h1 className="flex items-center gap-4 text-[52px] font-medium leading-none tracking-[-0.04em] sm:text-[64px]">
          <Flag country={p.origin_country} size={44} />
          {p.origin_country || "—"}
        </h1>
        {p.decisive_step ? <p className="read max-w-[760px] text-lg leading-7 text-body">{p.decisive_step}</p> : null}
        <div className="flex flex-wrap gap-2.5">
          {cur?.country ? (
            <span className={cx("biz-chip block", cur.country === p.origin_country ? "ok" : "ask")}>
              Customs said <Country name={cur.country} /> for this setup
              {cur.ruling ? (
                <>
                  {" "}
                  (<RulingLink id={cur.ruling} />)
                </>
              ) : null}
              {cur.country === p.origin_country ? "" : " · differs"}
            </span>
          ) : null}
          {regime ? <Chip className="biz-chip">{regime.label}</Chip> : null}
          <Chip className="biz-chip">
            <MarketTag code={c.jurisdiction} />
          </Chip>
        </div>
      </section>
      {noAnswer ? (
      <aside aria-label="What it needs" className="biz-card flex flex-col gap-3 p-6 lg:col-start-2 lg:row-span-2 lg:row-start-1">
        <p className="text-[15px] leading-[22px]">
          No answer yet. {market.name} checks origin with the tariff (HS) codes of the product and its parts.
        </p>
        <ButtonLink href={`/cases/new?from=${enc}`}>Add the tariff codes →</ButtonLink>
      </aside>
      ) : (
      <aside aria-label="How sure" className="biz-card flex flex-col gap-3 p-6 lg:col-start-2 lg:row-span-2 lg:row-start-1">
        <span className="self-start">
          <StatusChip route={route} explain />
        </span>
        <p className="text-[15px] leading-[22px]">
          {pct(o.value)} sure. {route === "auto" ? `It answers on its own from ${pct(o.bar)}.` : `It answers on its own from ${pct(o.bar)}, so a person checks this one.`}
        </p>
        <OriginMeter value={o.value} bar={o.bar} />
        {regime ? (
          <ButtonLink href={`/cases/${enc}/draft`}>Draft for a broker →</ButtonLink>
        ) : qs && !c.pinned ? (
          <ButtonLink href="#questions">Answer {qs === 1 ? "the question" : `${qs} questions`} →</ButtonLink>
        ) : !us ? null : c.product?.plants?.length && !canPlan(c) ? (
          <ButtonLink href={`/cases/new?from=${enc}`}>Add the product type →</ButtonLink>
        ) : c.product?.plants?.length ? (
          <ButtonLink href={`/cases/${enc}/plan${target ? `?target=${encodeURIComponent(target)}` : ""}`}>Plan a move{target ? ` to ${target}` : ""} →</ButtonLink>
        ) : (
          <ButtonLink href={`/cases/new?from=${enc}`}>Add parts and plants →</ButtonLink>
        )}
        {us ? (
          <Link href={`/cases/${enc}/draft`} className="inline-flex min-h-11 items-center justify-center text-sm text-ok underline-offset-2 hover:underline">
            {route === "auto" ? "Draft a ruling request" : "Draft a ruling request for your broker"}
          </Link>
        ) : null}
      </aside>
      )}
    </>
  );
}

// One plain meter: the fill is how sure; the line is where it answers on its own.
function OriginMeter({ value, bar }: { value: number | null | undefined; bar: number }) {
  const v = typeof value === "number" ? Math.max(0, Math.min(1, value)) : 0;
  return (
    <div className="relative h-2 rounded bg-wash" role="img" aria-label={`${Math.round(v * 100)}% sure; answers on its own from ${Math.round(bar * 100)}%`}>
      <span className="absolute inset-y-0 left-0 rounded bg-ok" style={{ width: `${v * 100}%` }} />
      <span className="absolute -inset-y-1.5 w-0.5 bg-ink" style={{ left: `${bar * 100}%` }} />
    </div>
  );
}

// A pinned demo's ruling watch (D220). The demo excludes the rulings it is
// tested against, including CBP's later ruling on the same product, so a
// re-check here could never show that change; its stored re-check is from an
// older version and makes no claim either way.
function DemoWatchNote({ c }: { c: CaseResponse }) {
  const ex = c.exclude_rulings ?? [];
  return (
    <p className="duo text-[13px] text-dim">
      The ruling watch re-checks a check with rulings published after its date. This demo leaves out {ex.length ? <>{ex.map((r, i) => (
        <span key={r}>
          {i > 0 ? (i === ex.length - 1 ? " and " : ", ") : ""}
          <RulingLink id={r} />
        </span>
      ))}</> : "the rulings it is tested against"}
      , which include CBP&apos;s own rulings on this product, so a re-check here can&apos;t show a change. Its saved re-check is from an older version of UndeLabs and makes no claim. Start a new case from the
      demo to run a watch.
    </p>
  );
}

// Ruling watch as one line in the evidence column (was a full-width band).
// A changed result is the exception: it gets the ink dashed "look again" box.
export function WatchLine({ c, setCase }: { c: CaseResponse; setCase: (c: CaseResponse) => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const w = c.watch;
  const run = async () => {
    setBusy(true);
    setError(null);
    try {
      setCase(await api.watch(c.id!));
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };
  const view = watchView(w?.status, w?.basis, w?.triage?.route, w?.triage?.reason);
  const changed = view.attention;
  return (
    <section aria-label="Ruling watch" className={cx("duo text-[13px]", changed && "border border-ask-line bg-ask-wash p-3")}>
      {changed && <p className="eyebrow mb-1">Ruling watch</p>}
      <p>
        {!w && <>Not re-checked against rulings after {formatDate(c.date)}.</>}
        {w && view.kind === "unchanged" && <>Unchanged with today&apos;s rulings ({formatDate(w.checked_at)}).</>}
        {w && (view.kind === "review" || view.kind === "recheck") && (
          <>
            <b className="font-medium text-ask">{view.label}:</b> {view.note}{" "}
          </>
        )}
        {w && view.kind === "changed" && (
          <>
            <b className="font-medium text-ask">Changed:</b> with today&apos;s rulings it&apos;s <Country name={w.prediction?.origin_country} /> ({originConfCaption(originConf(w.prediction))}).{" "}
            {view.reviewNote ? <>{view.reviewNote}{" "}</> : null}
            {w.newer_rulings?.map((r) => (
              <span key={r.id}>
                <RulingLink id={r.id} /> ({formatMonth(r.date)}){" "}
              </span>
            ))}
          </>
        )}{" "}
        <button type="button" className="inline-flex min-h-6 items-center text-ok underline underline-offset-2 disabled:text-dim" onClick={run} disabled={busy || caseReadOnly(c)} title={caseReadOnly(c) ? VIEWER_REASON : undefined}>
          {busy ? "Re-checking…" : w ? "Re-check again" : "Re-check now"}
        </button>
      </p>
      {error ? <p className="mt-1 text-fail">Re-check failed: {(error as Error).message}</p> : null}
    </section>
  );
}

// Earlier rulings, summarised: the cited ones show, the rest fold behind
// "Show all N" (cited first, as before).
function RulingsSummary({ c }: { c: CaseResponse }) {
  const all = c.precedents_detail ?? [];
  const cited = c.prediction?.cited_rulings ?? [];
  const shown = all.filter((r) => cited.includes(r.id));
  const [open, setOpen] = useState(shown.length === 0);
  return (
    <section aria-label={copy.result.rulings}>
      <RulingsList rulings={open ? all : shown} cited={cited} asOf={c.date} />
      {all.length > shown.length && (
        <button type="button" className="mt-1.5 inline-flex min-h-6 items-center text-[13px] text-ok hover:underline" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {open ? "Show cited only" : `Show all ${all.length}`}
        </button>
      )}
    </section>
  );
}

// Earlier rulings disagree (locked 16 Oct, p-res-conflict.html): the two
// rulings as halves. The one named by conflict.leans is tinted blue with
// "this check follows" only when CBP's holding there is the origin this case
// predicts; otherwise the model's lean and its answer disagree, so the half
// gets a neutral "closest earlier ruling" and no tint (D180). An amber
// ("look again") panel above the questions, as framed.
function Conflict({ c }: { c: CaseResponse }) {
  const k = c.clarify!.conflict!;
  const detail = new Map((c.precedents_detail ?? []).map((r) => [r.id, r]));
  const predicted = c.prediction?.origin_country;
  const halves = [
    { side: "a", id: k.ruling_a, holding: k.holding_a },
    { side: "b", id: k.ruling_b, holding: k.holding_b },
  ];
  return (
    <Panel tone="ask" aria-label={copy.result.conflict}>
      <h2 className="text-base font-medium tracking-[-0.02em] text-ask">{copy.result.conflict}</h2>
      <div className="mt-3 grid gap-4 sm:grid-cols-2">
        {halves.map(({ side, id }) => {
          const r = id ? detail.get(id) : undefined;
          const lean = conflictLean(k.leans === side, r?.origin, predicted);
          const follows = lean === "follows";
          return (
            <div key={side} className={cx("border p-3 text-[13px]", follows ? "border-ok bg-ok-wash" : "border-line bg-white")}>
              {follows && <p className="mb-1.5 text-[11px] font-medium uppercase tracking-[0.06em] text-ok">This case follows</p>}
              {lean === "closest" && <p className="mb-1.5 text-[11px] font-medium uppercase tracking-[0.06em] text-dim">Closest earlier ruling</p>}
              {r?.subject && <p className="font-medium">{shortSubject(r.subject)}</p>}
              <p className="mt-0.5 text-xs text-dim">
                {id && <RulingLink id={id} />}
                {r?.origin && (
                  <>
                    {" "}
                    · held <Country name={r.origin} />
                  </>
                )}
              </p>
            </div>
          );
        })}
      </div>
      <details className="group mt-3 text-[13px]">
        <summary className="inline-flex min-h-6 cursor-pointer list-none items-center gap-1.5 text-ok [&::-webkit-details-marker]:hidden">
          <span aria-hidden="true" className="inline-block w-3 text-dim transition-transform group-open:rotate-90">
            ▸
          </span>
          Why they differ
        </summary>
        {halves.map(({ side, id, holding }) => (
          <p key={side} className="duo mt-2">
            {id ? <span className="text-dim">{id}: </span> : null}
            {holding}
          </p>
        ))}
        {k.deciding_difference && (
          <p className="duo mt-2">
            <span className="text-dim">What CBP relied on: </span>
            {k.deciding_difference}
          </p>
        )}
      </details>
    </Panel>
  );
}

// Needs expert review and no questions came back (p-res-review.html): why a
// broker should look, in the held-out rates (NUMBERS.md, official: 52 of 77
// under the bar right, 96.0% on the fast path), and what to do next. Not for
// cases decided under other rule sets: those rates are for the substantial
// transformation engine.
function ReviewPanel({ c }: { c: CaseResponse }) {
  const R = copy.result.review;
  const enc = encodeURIComponent(c.id ?? "");
  return (
    <Panel tone="ask" aria-label={R.title}>
      <h2 className="text-base font-medium tracking-[-0.02em] text-ask">{R.title}</h2>
      <p className="duo mt-1.5 text-sm">{R.body(originConf(c.prediction))}</p>
      <p className="mt-3 flex flex-wrap gap-x-5 gap-y-1.5 text-[13px]">
        <Link href={`/cases/${enc}/draft`} className="text-ok underline underline-offset-2">
          {R.draft}
        </Link>
        <Link href={`/cases/${enc}/product`} className="text-ok underline underline-offset-2">
          {R.addFacts}
        </Link>
      </p>
    </Panel>
  );
}

// The one panel with focus on this screen: the first question shows with its
// answer field; the rest fold behind "N more questions".
function Questions({ c, setCase }: { c: CaseResponse; setCase: (c: CaseResponse) => void }) {
  const qs = c.clarify!.questions!;
  const [form, setForm] = useState<{ qs: string[]; state: AnswerState }>(() => ({ qs, state: blankAnswers(qs) }));
  // Re-analysis can change the questions while this stays mounted: reconcile
  // by question text so no answer or "I don't know" lands on another question.
  let state = form.state;
  if (form.qs !== qs && (form.qs.length !== qs.length || form.qs.some((q, i) => q !== qs[i]))) {
    state = reconcileAnswers(form.qs, form.state, qs);
    setForm({ qs, state });
  }
  const { answers, unknown } = state;
  const setState = (next: AnswerState) => setForm({ qs, state: next });
  const [more, setMore] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  // "Unknown" answers are kept but add no fact; the button stays disabled
  // until one real answer is typed (the API returns 400 otherwise).
  const addsFact = answers.some((a, i) => !unknown[i] && a.trim() !== "");
  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      setCase(
        await api.answers(c.id!, buildAnswerPayload(qs, state)),
      );
      setForm((f) => ({ ...f, state: blankAnswers(f.qs) }));
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  };
  const visible = more ? qs : qs.slice(0, 1);
  if (c.pinned)
    return (
      <Panel tone="ask">
        <h2 className="text-base font-medium tracking-[-0.02em]">
          {copy.result.questions} <span className="text-[13px] font-normal text-dim">· {copy.result.questionsNote}</span>
        </h2>
        <ol className="duo mt-3 flex list-decimal flex-col gap-2 pl-5 text-sm">
          {visible.map((q) => (
            <li key={q}>{q}</li>
          ))}
        </ol>
        {qs.length > 1 && (
          <button type="button" className="mt-2 inline-flex min-h-6 items-center text-[13px] text-ok hover:underline" aria-expanded={more} onClick={() => setMore((m) => !m)}>
            {more ? "Show one question" : `${qs.length - 1} more ${qs.length - 1 === 1 ? "question" : "questions"}`}
          </button>
        )}
        <div className="mt-4">
          <DemoNote title={c.display_name} message="Pinned demo: answers stay as they are." />
        </div>
      </Panel>
    );
  return (
    <Panel tone="ask">
      <h2 className="text-base font-medium tracking-[-0.02em]">
        {copy.result.questions} <span className="text-[13px] font-normal text-dim">· {copy.result.questionsNote}</span>
      </h2>
      <p className="duo mt-1 text-[13px] text-dim">
        {c.clarify?.closest_ruling ? (
          <>
            Closest earlier ruling: <RulingLink id={c.clarify.closest_ruling} />.{" "}
          </>
        ) : null}
        {copy.result.questionsWhy}
      </p>
      {visible.map((q, i) => (
        <div key={i} className="mt-4">
          <label htmlFor={`q${i}`} className="duo block text-sm font-medium">
            {i + 1}. {q}
          </label>
          <div className="mt-1.5 flex gap-2">
            <input
              id={`q${i}`}
              className="min-w-0 flex-1 rounded-[2px] border border-line bg-white px-3 py-2 text-sm placeholder:text-faint disabled:text-dim"
              placeholder="Type your answer"
              value={unknown[i] ? "" : answers[i]}
              disabled={unknown[i]}
              onChange={(e) => setState({ answers: answers.map((a, j) => (j === i ? e.target.value : a)), unknown })}
            />
            <button
              type="button"
              aria-pressed={unknown[i]}
              onClick={() => setState({ answers, unknown: unknown.map((u, j) => (j === i ? !u : u)) })}
              className={cx("whitespace-nowrap rounded-[2px] border px-3 text-[13px]", unknown[i] ? "border-ask-line bg-ask-wash text-ask" : "border-line text-dim hover:bg-wash")}
            >
              {copy.result.idk}
            </button>
          </div>
        </div>
      ))}
      {qs.length > 1 && (
        <button type="button" className="mt-3 inline-flex min-h-6 items-center text-[13px] text-ok hover:underline" aria-expanded={more} onClick={() => setMore((m) => !m)}>
          {more ? "Show one question" : `${qs.length - 1} more ${qs.length - 1 === 1 ? "question" : "questions"}`}
        </button>
      )}
      <div className="mt-4 flex flex-wrap items-center gap-3.5">
        <Button variant="ghost" onClick={submit} disabled={!addsFact || busy} {...writeGate(caseReadOnly(c))}>
          {busy ? "Re-running…" : copy.result.rerun}
        </Button>
        {!addsFact && <span className="text-xs text-dim">{copy.result.rerunHint}</span>}
      </div>
      {error ? (
        <div className="mt-3">
          <ErrorBox error={error} onRetry={submit} demoTitle={c.display_name} />
        </div>
      ) : null}
    </Panel>
  );
}
