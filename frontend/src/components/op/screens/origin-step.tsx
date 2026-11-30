"use client";

import { watchView } from "@/lib/watch-state";
import { conflictLean } from "@/lib/conflict";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { api, type CaseResponse, type Scenario } from "@/lib/api/client";
import { asToday, readsDiffer } from "@/lib/plan-check";
import { VIEWER_REASON, caseReadOnly, writeGate } from "@/lib/roles";
import { copy } from "@/lib/copy";
import { formatDate, formatMonth, isProxy, originConf, originConfCaption, shortSubject } from "@/lib/format";
import { HistoryDrawer } from "../history-drawer";
import { CaseShell, currentOrigin, type CaseCtx } from "../case-shell";
import { DemoNote, ErrorBox, Footer, Main, Next, NextSteps, StepEyebrow } from "../chrome";
import { Audit, RulingsList } from "../evidence";
import { Button, ButtonLink, Chip, Country, Dimension, Flag, Fold, Panel, RulingLink, Ruler, StatusChip, cx } from "../ui";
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
import { Term } from "../term";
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

function Answer({ id, c, setCase }: CaseCtx) {
  const [history, setHistory] = useState(false);
  const p = c.prediction ?? {};
  const target = planTarget(c);
  const route = c.triage?.route;
  const wv = watchView(c.watch?.status, c.watch?.basis, c.watch?.triage?.route);
  const wk = wv.kind;
  // The exception box, not the folded line. A legacy re-check ("recheck")
  // makes no claim either way, so it folds under the evidence instead of
  // sitting above the answer's reasons (judge journey: the pinned heat gun).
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
  const enc = encodeURIComponent(id);

  return (
    <>
      <VerdictBand c={c} />
      {/* Top to bottom: the verdict, then why (left) beside what to do next
          (right); details people may want fold into accordions (17 Oct). */}
      <Main className="grid gap-10 lg:grid-cols-[minmax(0,1fr)_320px]">
        {/* Reading order: the answer's reasons, then what would sharpen it
            (optional), then the evidence behind it, folded. */}
        <div className="flex min-w-0 flex-col gap-6">
          {watchBoxed ? <WatchLine c={c} setCase={setCase} /> : null}
          {p.reasoning || p.key_factors?.length ? (
            <section aria-label="Why" className="border-l-2 border-ink pl-4">
              <h2 className="eyebrow mb-1.5">{route === "auto" ? copy.result.whyAuto(originConf(p)) : "Why"}</h2>
              {p.reasoning ? <Reasoning text={p.reasoning} /> : null}
              {p.key_factors?.length ? (
                <p className="duo mt-3 max-w-[75ch] text-sm">
                  <span className="eyebrow mr-2">{copy.result.keyFactors}</span>
                  {p.key_factors.join("; ")}
                </p>
              ) : null}
            </section>
          ) : null}
          {/* Locked frames: the disagreement first (p-res-conflict.html),
              then the questions; below the bar with no questions, the
              review panel (p-res-review.html). */}
          {differs ? (
            <p role="note" className="duo max-w-[75ch] border border-line bg-sheet px-3 py-2 text-[13px] text-body">
              {differs}
            </p>
          ) : null}
          <RuleCheckPanel c={c} />
          <CanadaCheck c={c} />
          <FamilyIntakePanel c={c} setCase={setCase} />
          {c.clarify?.conflict ? <Conflict c={c} /> : null}
          {qs ? <Questions c={c} setCase={setCase} /> : null}
          {route === "needs_review" && !qs && !regime ? <ReviewPanel c={c} /> : null}
          <div>
            <h2 className="eyebrow mb-1.5">Evidence and details</h2>
            {c.precedents_detail?.length ? (
              <Fold title={copy.result.rulings} meta={`${c.precedents_detail.length} read${cited ? `, ${cited} cited` : ""}`}>
                <RulingsSummary c={c} />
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
            <RcepCheck c={c} />
            {(c.jurisdiction ?? "us") === "us" ? <UsmcaCheck key={c.product?.hts ?? ""} c={c} /> : null}
            {!watchBoxed ? (
              <Fold title="Ruling watch" meta={demoWatch ? "not available on this demo" : c.watch ? (wk === "recheck" ? wv.label.toLowerCase() : `${wk === "unchanged" ? "unchanged" : "checked"}, ${formatDate(c.watch.checked_at)}`) : "not re-checked"}>
                {demoWatch ? <DemoWatchNote c={c} /> : <WatchLine c={c} setCase={setCase} />}
              </Fold>
            ) : null}
            {/* Plain words first; model and prompt ids sit here (#93). */}
            <Fold title="Run details" meta={c.history?.length ? `history ${c.history.length}` : undefined}>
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
        </div>
        <NextSteps
          steps={[{ label: route === "auto" ? "Draft a ruling request" : "Have a broker review: draft a ruling request", href: `/cases/${enc}/draft` }]}
          suggestions={[
            ...(qs ? [{ label: copy.result.suggestAnswer(qs), onClick: () => document.getElementById("q0")?.focus() }] : []),
            { label: copy.report.link, href: `/cases/${enc}/checks` },
          ]}
        />
      </Main>
      <Footer>
        <Next>
          {regime
            ? `Decided under ${regime.label}. Moves aren't modelled under these rules, so there's no plan search; have a broker review this origin.`
            : !c.product?.plants?.length
            ? "To plan a move, turn the description into parts and plants."
            : c.clarify?.questions?.length
              ? copy.result.nextQuestions(target ?? "another country")
              : route === "auto"
                ? `Plan a move to ${target ?? "another country"}, or try a what-if.`
                : `Plan a move to ${target ?? "another country"}, or have a broker review this origin.`}
        </Next>
        <div className="ml-auto flex flex-wrap items-center gap-2.5">
          {regime ? (
            <ButtonLink href={`/cases/${encodeURIComponent(id)}/draft`}>Draft for a broker →</ButtonLink>
          ) : c.product?.plants?.length ? (
            <ButtonLink href={`/cases/${encodeURIComponent(id)}/plan${target ? `?target=${encodeURIComponent(target)}` : ""}`}>
              Plan a move{target ? <> to <Flag country={target} size={12} /> {target}</> : null} →
            </ButtonLink>
          ) : (
            <ButtonLink href={`/cases/new?from=${encodeURIComponent(id)}`}>Add parts and plants →</ButtonLink>
          )}
        </div>
      </Footer>
      {history && <HistoryDrawer c={c} onClose={() => setHistory(false)} />}
    </>
  );
}

// The model's reasoning: the first two sentences, the rest on request.
function Reasoning({ text }: { text: string }) {
  const cuts = [...text.matchAll(/[.!?]\s+(?=[A-Z])/g)];
  const cut = cuts.length > 2 ? (cuts[1].index ?? 0) + 1 : -1;
  if (cut < 0) return <p className="read max-w-[75ch] text-[15px] leading-relaxed">{text}</p>;
  return (
    <details className="group read max-w-[75ch] text-[15px] leading-relaxed">
      <summary className="cursor-pointer list-none [&::-webkit-details-marker]:hidden">
        {text.slice(0, cut)} <span className="text-[13px] text-ok group-open:hidden">Read more</span>
      </summary>
      {text.slice(cut).trim()}
    </details>
  );
}

export function VerdictBand({ c }: { c: CaseResponse }) {
  const p = c.prediction ?? {};
  const regime = regimeOf(c);
  const cur = currentOrigin(c);
  const route = c.triage?.route;
  return (
    <section aria-label="Likely origin" className="relative border-b border-dashed border-guide">
      {/* The country is the headline; under it, two labelled rows in reading
          order; status and confidence on the right (#147). */}
      <div className="column relative mx-auto grid max-w-[1240px] items-end gap-8 px-4 pb-8 pt-10 sm:px-10 lg:grid-cols-[minmax(0,1fr)_260px] lg:gap-11">
        <div className="min-w-0">
          <StepEyebrow tab="origin">{copy.result.eyebrow}</StepEyebrow>
          <h1 className="mt-1 flex items-center gap-4 text-[56px] font-normal leading-none tracking-[-0.06em] sm:text-[84px]">
            <Flag country={p.origin_country} size={58} />
            {p.origin_country || "—"}
          </h1>
          {(p.decisive_step || cur?.country) && (
            <dl className="mt-5 grid max-w-[80ch] gap-x-4 gap-y-1.5 text-[13.5px] sm:grid-cols-[150px_minmax(0,1fr)]">
              {p.decisive_step && (
                <>
                  <dt className="eyebrow pt-0.5">Decisive step</dt>
                  <dd className="duo leading-snug">{p.decisive_step}</dd>
                </>
              )}
              {cur?.country && (
                <>
                  <dt className="eyebrow pt-0.5">CBP held this setup</dt>
                  <dd className={cx("duo", cur.country === p.origin_country ? "text-ok" : "text-ask")}>
                    <Country name={cur.country} />
                    {cur.ruling && (
                      <>
                        , <RulingLink id={cur.ruling} />
                      </>
                    )}{" "}
                    · {cur.country === p.origin_country ? "✓ same" : "△ differs"}
                  </dd>
                </>
              )}
            </dl>
          )}
          <ReviewNote place="origin" c={c} />
        </div>
        <div className="flex flex-col items-start gap-1 pb-3.5">
          <span className="flex flex-wrap items-center gap-1.5">
            <StatusChip route={route} explain />
            {regime && <Chip>{regime.label}</Chip>}
            <Chip>
              <MarketTag code={c.jurisdiction} />
            </Chip>
          </span>
          <OriginRuler p={p} />
        </div>
      </div>
    </section>
  );
}

// The origin ruler: calibrated probability against the calibrated bar when
// the API returned one (D160), else the stated confidence against 0.92.
function OriginRuler({ p, width }: { p: Parameters<typeof originConf>[0]; width?: number }) {
  const o = originConf(p);
  return (
    <Ruler
      value={o.value}
      bar={o.bar}
      label={`${o.bar.toFixed(2)} auto-accept`}
      width={width}
      caption={<Term explain={o.calibrated ? copy.terms.calibrated.text : copy.terms.stated.text}>{originConfCaption(o)}</Term>}
    />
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
