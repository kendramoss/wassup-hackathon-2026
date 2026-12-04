"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { Explained } from "../term";
import { useEffect, useMemo, useRef, useState } from "react";
import { deferred, pushPlanEvent, runningPlan, startTask, updateTask, watchPlan, type PlanFeed } from "@/lib/task-queue";
import { api, ApiError, opLock, opsActive, saveEconomics, streamPlan, withStaleFlags, type CaseResponse, type Economics, type MoveRef, type Plan, type PlanEstimate, type PlanRequest, type PlanResult, type Product } from "@/lib/api/client";
import { VIEWER_REASON, caseReadOnly, writeGate } from "@/lib/roles";
import { copy } from "@/lib/copy";
import { demoFor } from "@/lib/demo-store";
import { BAR, conf, isProxy, money } from "@/lib/format";
import { decisionHref } from "@/lib/method";
import { useStepLabel } from "../demo-tour";
import { CaseShell, currentOrigin, type CaseCtx } from "../case-shell";
import { unpricedReason } from "@/lib/unpriced";
import { Elapsed, ErrorBox, Footer, Main, Next, NextSteps } from "../chrome";
import { hasAnyMoney, moneySummary } from "../money-drawer";
import { OPS_UNREADABLE, OperationalFields, opsErrorText, useOpsValidity } from "../operational-fields";
import { BandNet, NotCheckedBanner, OpsDetail, OpsScope, StaleMoneyBanner, taxToday } from "../ops-result";
import { isCostRejection, leadLoses, netText } from "../ops-view";
import { PrefillBar } from "../money-prefill";
import { PlanRuleChip, PlanRuleNote, planRuleCaption } from "../plan-rule";
import { EconomicsEditor, MoveIncludes, PlantDiagram, TierChip, agreementWords, andList, backtestView, moveKey, movePhrase, movedParts, partsMoved, rejectionLabels, smallestSupported, type ActualChangeExtras, type BacktestView } from "../plan-bits";
import { canPlan, hasPlanTemplate, planTemplateVersion } from "@/lib/families";
import { planTarget } from "../plan-target";
import { ReviewNote } from "../review-note";
import { backtestState, type DemoChangeLookup } from "../plan-bits";
import { regimeOf } from "@/lib/regime";
import { pricedEconomics } from "@/lib/live-mfn";
import { Button, ButtonLink, Chip, Country, Dimension, Drawer, Flag, Fold, MiniRuler, RulingLink, ScrollX, cx } from "../ui";

export function PlanStep() {
  return <CaseShell tab="plan">{(ctx) => <PlanScreen {...ctx} />}</CaseShell>;
}

type Row = { key: string; description: string; plan?: Plan; started?: boolean; advice?: boolean };

function PlanScreen(ctx: CaseCtx) {
  const regime = regimeOf(ctx.c);
  if (regime) return <NoPlanForRegime id={ctx.id} label={regime.label} />;
  // A case with parts but no plan template (no family, or a family the
  // planner has no template for): the search would fail with backend text.
  // A stored plan is still shown. A case with no parts keeps the "add parts
  // and plants" hint below.
  if (!ctx.c.plan && ctx.c.product?.components?.length && !canPlan(ctx.c)) return <NoPlanTemplate id={ctx.id} family={ctx.c.family} noSteps={hasPlanTemplate(ctx.c)} />;
  return <PlanSearch {...ctx} />;
}

export { hasPlanTemplate };

// The backend's refusal for the same cases, for a case whose data the screen
// could not judge (an older case, a family list behind the backend's).
export function isNoTemplateError(e: unknown): boolean {
  const m = e instanceof Error ? e.message : "";
  return (e as { code?: string } | null)?.code === "invalid_input" && /plan search needs a case created from a structured product|unknown product family/.test(m);
}

// No plan template for this product: the next step is a ruling request for a
// broker, or a new case with a family that has a template.
export function NoPlanTemplate({ id, family, noSteps = false }: { id: string; family?: string; noSteps?: boolean }) {
  const stepNo = useStepLabel("plan", "Step 3 of 4");
  return (
    <>
      <Main className="grid gap-10 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div className="flex flex-col gap-3">
          <p className="eyebrow">{stepNo} · Plan</p>
          <h1 className="text-xl tracking-[-0.04em]">No production changes to show for this product yet</h1>
          <p className="duo max-w-[72ch] text-sm text-dim">
            To find changes that could lower the import tax, UndeLabs needs to know the product type and which production step each part
            belongs to.{" "}
            {noSteps
              ? "This check doesn't say which step each part belongs to. Check the product again in the full form, or ask a customs broker to review the answer you have."
              : `${family ? "This product type is not covered yet." : "This check has no product type."} Check the product again with a product type, or ask a customs broker to review the answer you have.`}
          </p>
        </div>
        <NextSteps
          steps={[{ label: "Draft for the current setup", href: `/cases/${encodeURIComponent(id)}/draft` }]}
          suggestions={[{ label: "Check again with a product type", href: `/cases/new?from=${encodeURIComponent(id)}` }]}
        />
      </Main>
      <Footer>
        <Next>Draft the ruling request for a broker to review.</Next>
        <div className="ml-auto">
          <ButtonLink href={`/cases/${encodeURIComponent(id)}/draft`}>Draft for a broker →</ButtonLink>
        </div>
      </Footer>
    </>
  );
}

// The same next step inside the search screen, when the backend refused.
function NoPlanTemplateNote({ id }: { id: string }) {
  return (
    <div role="status" className="border border-dashed border-guide bg-sheet px-4 py-3 text-[13px]">
      <p className="duo font-medium text-ink">No plan template for this product yet.</p>
      <p className="duo mt-1">The plan search can&apos;t run on this case. Draft a ruling request for a broker to review the origin instead.</p>
      <ButtonLink href={`/cases/${encodeURIComponent(id)}/draft`} className="mt-2">
        Draft for a broker →
      </ButtonLink>
    </div>
  );
}

// Textile, USMCA and pharmaceutical cases: moves aren't modelled under those
// rules (D51, D61, D62), so there's no search to run.
function NoPlanForRegime({ id, label }: { id: string; label: string }) {
  const stepNo = useStepLabel("plan", "Step 3 of 4");
  return (
    <>
      <Main className="flex flex-col gap-3">
        <p className="eyebrow">{stepNo} · Plan</p>
        <h1 className="text-xl tracking-[-0.04em]">No plan search for {label}</h1>
        <p className="duo max-w-[72ch] text-sm text-dim">
          This product was decided under {label}. The plan search models moves under substantial transformation only, so it doesn&apos;t run here. A broker can review the origin from the
          draft.
        </p>
      </Main>
      <Footer>
        <Next>Draft the ruling request for a broker to review.</Next>
        <div className="ml-auto">
          <ButtonLink href={`/cases/${encodeURIComponent(id)}/draft`}>Draft for a broker →</ButtonLink>
        </div>
      </Footer>
    </>
  );
}

function PlanSearch({ id, c, setCase }: CaseCtx) {
  // A search refused because the check's stored file moved on (a question
  // asked just before, 2 Dec) runs once more by itself after a short wait.
  const retriedStale = useRef(false);
  const stepNo = useStepLabel("plan", "Step 3 of 4");
  const params = useSearchParams();
  const router = useRouter();
  const target = params.get("target") ?? planTarget(c) ?? "";
  const [req, setReq] = useState<PlanRequest | null>(null);
  const [economics, setEconomics] = useState<Economics>({});
  const [result, setResult] = useState<PlanResult | null>(c.plan && c.plan.target === target ? c.plan : null);
  const [rows, setRows] = useState<Row[]>([]);
  const [baseline, setBaseline] = useState<Plan | null>(null);
  const [progress, setProgress] = useState<{ done: number; total: number; since: number } | null>(null);
  // #571: announce one short line per finished move, not the whole table.
  const [announce, setAnnounce] = useState("");
  const [lit, setLit] = useState<string | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [showMoney, setShowMoney] = useState(false);
  // A failed discard-save, shown inside the open drawer (the page behind it is covered).
  const [moneyError, setMoneyError] = useState<unknown>(null);
  const abort = useRef<AbortController | null>(null);
  // The newest case this screen holds, so the save below never writes back the
  // case from when it started (same pattern as the scenarios view).
  const latest = useRef(c);
  useEffect(() => {
    latest.current = c;
  }, [c]);
  // One discard-save at a time: a second press while it is in flight is ignored.
  const lock = useRef(opLock()).current;
  // Both editors (inline and drawer) report here; an entry that cannot be read
  // blocks every run, since a run whole-replaces the stored money.
  const validity = useOpsValidity();

  // A demo case reuses the demo's plan request (target, illustrative
  // economics, backtest); otherwise economics start from the case's latest.
  // After a failed discard-save the user's inputs stay as they left them: a
  // re-read of the SAME stored money (a 403 triggers one) must not reseed them.
  const held = useRef<{ id: string; json: string } | null>(null);
  useEffect(() => {
    if (held.current && held.current.id === id && held.current.json === JSON.stringify(c.economics ?? null)) return;
    held.current = null;
    const demo = demoFor(id);
    const fallback = () => {
      setReq({ target });
      setEconomics(c.economics ?? { illustrative: true });
    };
    if (!demo) return fallback();
    api.demo(demo).then((d) => {
      if (d.plan && (!target || d.plan.target === target)) {
        setReq(d.plan);
        // A case that already has money (edited on step 1) keeps it. The demo
        // fixture is only the starting point.
        const saved = c.economics;
        setEconomics(saved && hasAnyMoney(saved) ? saved : (d.plan.economics ?? { illustrative: true }));
      } else fallback();
    }, fallback);
  }, [id, target, c.economics]);

  // Every search is a task in the queue (lib/task-queue): it keeps running
  // when the screen is left, and the screen shows it again on return.
  const chain = useRef<ReturnType<typeof deferred<string>> | null>(null);
  const taskId = useRef<string | null>(null);
  // Before the search starts there is no task: leaving the screen while the
  // money is saved stops it there.
  const saving = useRef<AbortController | null>(null);
  useEffect(() => () => saving.current?.abort(), []);

  // The demo's record of the real change (which parts were already in the
  // target, and which CBP's change kept in place). A case loaded in this
  // browser has it in its plan request; the pinned demo case doesn't, so it is
  // found by the backtest's source among the demos (D310). Read-only GETs.
  // The lookup is keyed by the backtest's source. Until it settles for that
  // source, a stored backtest that needs it is not drawn (judge panel round 7,
  // N1): without the record the outer shells count as changed and the kept
  // parts are missing.
  const [demoChange, setDemoChange] = useState<ActualChangeExtras | null>(null);
  const [lookup, setLookup] = useState<DemoChangeLookup | null>(null);
  const [lookupTry, setLookupTry] = useState(0);
  const btSource = (result?.backtest as { source?: unknown } | undefined)?.source;
  const reqHasChange = Boolean(req?.actual_change);
  useEffect(() => {
    if (reqHasChange || typeof btSource !== "string") return;
    let live = true;
    const settle = (state: DemoChangeLookup["state"], ac: ActualChangeExtras | null = null) => {
      if (!live) return;
      setDemoChange(ac);
      setLookup({ source: btSource, state });
    };
    api.demos().then(
      async (list) => {
        // A demo that could not be read might hold the record, so "none" is
        // only said when every demo was read (#565). Otherwise the lookup
        // failed and the page offers "Try again" instead of the stale view.
        let unread = false;
        for (const d of list.demos ?? []) {
          if (!live || !d.has_plan || !d.id) continue;
          const full = await api.demo(d.id).catch(() => {
            unread = true;
            return null;
          });
          const ac = full?.plan?.actual_change as (ActualChangeExtras & { _source?: string }) | undefined;
          if (live && ac?._source === btSource) return settle("found", ac);
        }
        settle(unread ? "failed" : "none");
      },
      () => settle("failed"),
    );
    return () => {
      live = false;
    };
  }, [btSource, reqHasChange, lookupTry]);

  // What the search will cost and take, before it runs (D87). It reads the
  // caches and calls no model; on any error the usual sentence stays.
  const [estimate, setEstimate] = useState<PlanEstimate | null>(null);
  useEffect(() => {
    if (!req || !target) return;
    const ctl = new AbortController();
    api.planEstimate(id, { ...req, target }, ctl.signal).then(
      (r) => setEstimate(r.estimate ?? null),
      () => setEstimate(null),
    );
    return () => ctl.abort();
  }, [id, req, target]);

  // A plan POST with annual import value 0 and no operations means "use the
  // saved money" (kept on purpose for legacy clients), so when the case STORES
  // active operating inputs and the user has since switched them off, the
  // search would quietly run in operations mode and keep them. Only then is the
  // whole current money saved first with the existing PUT /economics (the
  // server stores the body whole, so the operations go). Positive annual,
  // unchanged operations, legacy cases, and read-only or pinned cases never
  // take this path. Atomicity: the confirmed discard is saved before the
  // search; if the search then fails, the cleared inputs stay saved.
  const mustClearStored = (e: Economics) =>
    !c.pinned && !demoFor(id) && !caseReadOnly(c) && opsActive(c.economics?.operations) && !opsActive(e.operations) && !((e.annual_import_value_usd ?? 0) > 0);

  // Ends the search's task: done links to this plan, failed says why.
  const planHref = `/cases/${encodeURIComponent(id)}/plan${target ? `?target=${encodeURIComponent(target)}` : ""}`;
  const settle = (ok: boolean, why?: string) => {
    const d = chain.current;
    chain.current = null;
    taskId.current = null;
    if (!d) return;
    if (ok) d.resolve(planHref);
    else d.reject(new Error(why ?? copy.queue.failed.plan));
  };
  // The search keeps running in the queue; a new Step 1 opens.
  const toBackground = () => router.push(`/cases/new?fresh=${Date.now()}`);
  const cancel = () => {
    const t = runningPlan(id, target);
    if (t?.cancel) t.cancel();
    else abort.current?.abort();
  };

  // What the search's events do to this screen, whether this screen started
  // it or came back to it (watchPlan). sent is the money the search ran with,
  // known only to the screen that started it.
  const apply = (e: PlanFeed, sent?: Economics) => {
    switch (e.event) {
      case "reset":
        setError(null);
        setResult(null);
        setRows([]);
        setBaseline(null);
        setProgress({ done: 0, total: 0, since: e.data.since });
        setAnnounce("");
        break;
      case "start":
        setRows(e.data.moves.map((m: MoveRef) => ({ key: m.key, description: m.description })));
        setProgress((p) => p && { ...p, total: e.data.total });
        setAnnounce(`Checking ${e.data.total} moves to ${target}.`);
        break;
      case "baseline":
        setBaseline(e.data.plan);
        break;
      // With FOLLOW_ADVICE on (D85) one more move can start after the
      // listed ones; it isn't in "start", so it gets a row here and the
      // total grows by one.
      case "move_started":
        setRows((rs) =>
          rs.some((r) => r.key === e.data.key)
            ? rs.map((r) => (r.key === e.data.key ? { ...r, started: true } : r))
            : [...rs, { key: e.data.key, description: copy.plan.advice.pending, started: true, advice: true }],
        );
        setProgress((p) => p && { ...p, done: e.data.done, total: Math.max(p.total, e.data.total) });
        break;
      case "move_done":
        setRows((rs) =>
          rs.some((r) => r.key === e.data.key)
            ? rs.map((r) => (r.key === e.data.key ? { ...r, plan: e.data.plan, description: r.advice ? (e.data.plan.description ?? r.description) : r.description } : r))
            : [...rs, { key: e.data.key, description: e.data.plan.description ?? copy.plan.advice.pending, plan: e.data.plan, advice: true }],
        );
        setProgress((p) => p && { ...p, done: e.data.done, total: e.data.total });
        setAnnounce(`Move ${e.data.done} of ${e.data.total} checked: ${e.data.plan.description ?? copy.plan.advice.pending}.`);
        setLit(e.data.key);
        break;
      case "done":
        if (e.data.plan) {
          setResult(e.data.plan);
          const plan = e.data.plan;
          // A plan just run is fresh by construction: its stale flag goes. The
          // stored comparisons may or may not still match the money saved with
          // this run, which only the server knows, so its flags are re-read.
          setCase((d) => (d ? { ...withStaleFlags(d, { targets_economics_stale: d.targets_economics_stale }), plan, step: d.step === "export" ? "export" : "plan", economics: sent ?? d.economics } : d));
          if (!c.pinned)
            api.getCase(id).then(
              (fresh) => setCase((d) => (d && d.id === fresh.id ? withStaleFlags(d, fresh) : d)),
              () => {},
            );
        }
        setProgress(null);
        break;
      case "error":
        setError(Object.assign(new Error(e.data.message), { retryable: e.data.retryable, code: e.data.code }));
        setProgress(null);
        break;
      case "cancelled":
        setProgress(null);
        break;
    }
  };
  // Back on this screen while its search runs (started by an earlier visit):
  // show it from the queue, as it goes.
  const applyRef = useRef(apply);
  useEffect(() => {
    applyRef.current = apply;
  });
  useEffect(() => {
    const t = runningPlan(id, target);
    if (!t || t.id === taskId.current) return;
    return watchPlan(t.id, (e) => applyRef.current(e));
  }, [id, target]);
  const run = (): Promise<void> => go(false);

  const go = async (fromDrawer: boolean) => {
    if (!req) return;
    if (validity.get()) {
      const e = new ApiError(OPS_UNREADABLE, 0, "invalid_input", false);
      setError(e);
      if (fromDrawer) setMoneyError(e);
      return;
    }
    const sent = economics;
    if (mustClearStored(sent)) {
      const release = lock.start();
      if (!release) return;
      const ctl = new AbortController();
      abort.current?.abort();
      abort.current = ctl;
      saving.current = ctl;
      setError(null);
      setMoneyError(null);
      try {
        await saveEconomics(id, sent, {
          latest: () => latest.current,
          apply: (next) => {
            latest.current = next;
            setCase(next);
          },
        });
      } catch (e) {
        if (latest.current.id === id && !ctl.signal.aborted) {
          held.current = { id, json: JSON.stringify(c.economics ?? null) };
          setError(e);
          if (fromDrawer) setMoneyError(e);
          else setShowMoney(false);
        }
        return;
      } finally {
        release();
        saving.current = null;
      }
      // The screen moved to another case, or was left, while the save ran.
      if (latest.current.id !== id || ctl.signal.aborted) return;
    }
    if (fromDrawer) setShowMoney(false);
    // A new search (not the automatic retry below) replaces one still running.
    if (chain.current && !retriedStale.current) settle(false, copy.queue.failed.plan);
    const other = runningPlan(id, target);
    if (other && other.id !== taskId.current) other.cancel?.();
    if (!chain.current) {
      chain.current = deferred<string>();
      taskId.current = startTask(
        { kind: "plan", label: c.display_name || c.product?.name || "Your product", caseId: id, target, live: () => planHref },
        chain.current.promise,
      );
    }
    const task = taskId.current!;
    abort.current?.abort();
    const ctl = new AbortController();
    abort.current = ctl;
    updateTask(task, { cancel: () => ctl.abort() });
    const reset: PlanFeed = { event: "reset", data: { since: Date.now() } };
    apply(reset);
    pushPlanEvent(task, reset);
    // A stream that closes without "done" or "error" was cut (a timeout or a
    // dropped connection): say so, with a retry, rather than spin forever.
    let finished = false;
    let staleRetry = false;
    try {
      await streamPlan(
        id,
        { ...req, target, economics: sent },
        (e) => {
          if (e.event === "done") {
            finished = true;
            settle(true);
          } else if (e.event === "error") {
            finished = true;
            if (e.data.code === "privacy_blocked" && !retriedStale.current) {
              retriedStale.current = true;
              staleRetry = true;
              return;
            }
            settle(false, e.data.message);
          }
          apply(e, sent);
          pushPlanEvent(task, e);
        },
        ctl.signal,
      );
      if (!finished) {
        setError(new ApiError(copy.plan.cut, 0, "network", true));
        pushPlanEvent(task, { event: "error", data: { code: "network", message: copy.plan.cut, retryable: true } });
        settle(false, copy.plan.cut);
        setProgress(null);
      }
    } catch (e) {
      if (e instanceof ApiError && e.code === "privacy_blocked" && !retriedStale.current) {
        retriedStale.current = true;
        staleRetry = true;
      } else {
        const cancelled = e instanceof DOMException && e.name === "AbortError";
        if (!cancelled) setError(e);
        pushPlanEvent(task, cancelled ? { event: "cancelled" } : { event: "error", data: { code: "network", message: e instanceof Error ? e.message : copy.queue.failed.plan, retryable: true } });
        settle(false, cancelled ? copy.queue.cancelled : e instanceof Error ? e.message : copy.queue.failed.plan);
        setProgress(null);
      }
    }
    if (staleRetry) {
      const ctl = abort.current;
      setTimeout(() => {
        if (latest.current.id === id && !ctl?.signal.aborted) void again.current?.(fromDrawer);
        else setProgress(null);
      }, 2500);
      return;
    }
    retriedStale.current = false;
  };
  const again = useRef<((fromDrawer: boolean) => Promise<void>) | null>(null);
  useEffect(() => {
    again.current = go;
  });

  const countries = useMemo(() => {
    const s = new Set<string>();
    for (const p of c.product?.plants ?? []) if (p.country) s.add(p.country);
    if (c.prediction?.origin_country) s.add(c.prediction.origin_country);
    if (target) s.add(target);
    return [...s];
  }, [c, target]);

  // The demo tour (?tour=1) carries on to the draft, its step 3.
  const tour = params.get("tour") === "1";
  const draftHref = (key?: string) => {
    const q = new URLSearchParams();
    if (key) q.set("move", key);
    if (tour) q.set("tour", "1");
    const qs = q.toString();
    return `/cases/${encodeURIComponent(id)}/draft${qs ? `?${qs}` : ""}`;
  };
  const draft = (key?: string) => router.push(draftHref(key));

  // Nothing to plan towards yet: a pasted case has no plants, or every plant
  // is in the origin country. A next step, not an error (#81, #98).
  if (!target) {
    const plants = c.product?.plants?.length ?? 0;
    return (
      <>
        <Main className="grid gap-10 lg:grid-cols-[minmax(0,1fr)_320px]">
          <div className="flex flex-col gap-3">
            <p className="eyebrow">{stepNo} · Plan</p>
            <h1 className="text-xl tracking-[-0.04em]">Plan a move</h1>
            <p className="duo max-w-[72ch] text-sm text-dim">
              {plants
                ? "The plan search moves work between your plants. Every plant on this check is in the origin country, so there is nowhere to move to. Add a plant in another country."
                : "The plan search moves work between your plants, so it needs parts and plants. This check was started from a pasted description. Turn the description into parts and plants on a new check; this one stays as it is."}
            </p>
          </div>
          <NextSteps
            steps={[{ label: "Draft for the current setup", href: `/cases/${encodeURIComponent(id)}/draft` }]}
            suggestions={[{ label: "Try a what-if scenario", href: `/cases/${encodeURIComponent(id)}/scenarios` }]}
          />
        </Main>
        <Footer>
          <Next>{plants ? "Add a plant in another country." : "Turn the description into parts and plants."}</Next>
          <div className="ml-auto">
            <ButtonLink href={`/cases/new?from=${encodeURIComponent(id)}`}>{plants ? "Add a plant →" : "Add parts and plants →"}</ButtonLink>
          </div>
        </Footer>
      </>
    );
  }

  const searching = progress !== null;
  // The stored plan was priced from money that has since changed (#281): its
  // amounts are hidden, never shown as current. The legal facts stay.
  const stale = Boolean(c.plan_economics_stale) && result !== null;
  const readOnly = caseReadOnly(c);
  const opsError = opsErrorText(error);
  const demoted = (result?.rejected ?? []).filter(isCostRejection).length;
  const best = result?.plans?.[0];
  const closest = !best ? result?.rejected?.filter((p) => p.rejection_kind === "below_confidence_bar").sort((a, b) => (b.verdict?.confidence ?? 0) - (a.verdict?.confidence ?? 0))[0] : undefined;
  const lead = best ?? closest;
  // The backtest read for people (D310): parts that really changed origin,
  // which the plan moves, and what it moves that CBP's change kept in place.
  const bt = result?.backtest
    ? backtestView(result.backtest, { change: ((req?.actual_change as ActualChangeExtras | undefined) ?? demoChange), product: c.product, move: lead?.move, recount: !best, madeWith: planTemplateVersion(c) })
    : undefined;
  const from = currentOrigin(c)?.country ?? c.prediction?.origin_country ?? "the old country";
  // Drawn only once the demo's record has been looked up (N1).
  const btState = backtestState(result?.backtest, reqHasChange, lookup);
  const btShown = btState === "ready" ? bt : undefined;

  return (
    <>
      {searching ? (
        <SearchingBand target={target} progress={progress} />
      ) : result && lead ? (
        <PlanBand
          plan={lead}
          product={c.product}
          target={target}
          below={!best}
          shown={result.plans?.length ?? 0}
          stale={stale}
          hasImportValue={(c.economics?.annual_import_value_usd ?? 0) > 0}
          rates={c.economics?.duty_rates}
          from={currentOrigin(c)?.country ?? c.prediction?.origin_country}
          today={taxToday(c.economics, currentOrigin(c)?.country ?? c.prediction?.origin_country)}
          onAddImportValue={() => setShowMoney(true)}
          demoted={stale ? 0 : demoted}
          objective={result.objective}
          result={result}
          backtest={btShown}
          // The search's own count; the "No change" baseline isn't a move.
          total={(result.stats as Record<string, number> | undefined)?.moves_searched ?? (result.plans?.length ?? 0) + (result.rejected ?? []).filter((p) => p.rejection_kind !== "current_setup").length}
        />
      ) : result ? (
        <NoneBand target={target} demoted={demoted > 0} stale={stale} />
      ) : (
        <StartBand target={target} c={c} rates={economics.duty_rates} />
      )}
      <Main className="flex flex-col gap-8">
        {error ? isNoTemplateError(error) ? <NoPlanTemplateNote id={id} /> : <ErrorBox error={error} onRetry={run} demoTitle={c.display_name} /> : null}
        {result && !searching && stale && <StaleMoneyBanner kind="plan" onRun={run} readOnly={readOnly} busy={!req} />}
        {result && !searching && !stale && (
          <NotCheckedBanner count={(result.rejected ?? []).filter((p) => p.rejection_kind === "check_failed").length} onRun={run} readOnly={readOnly} busy={!req} />
        )}
        {!result && !searching && (
          // The action first, then the inputs it uses: money is optional and
          // illustrative, so it folds under a one-line summary (open when
          // nothing is filled in yet).
          <div className="flex flex-col gap-6">
            <div>
              <Button onClick={run} disabled={!req || caseReadOnly(c)} title={caseReadOnly(c) ? VIEWER_REASON : undefined}>
                Search moves to <Flag country={target} size={12} /> {target}
              </Button>
              <p className="duo mt-2 max-w-[80ch] text-xs text-dim">
                Each move is predicted by the origin engine and checked against earlier CBP rulings. {estimate ? estimateWords(estimate) : copy.plan.usuallySentence} A plan is shown when earlier rulings back the move with a score of at least {BAR}.
              </p>
            </div>
            <div>
              <Fold title="Money inputs · illustrative, optional" meta={moneySummary(economics) || "none yet: plans show without a net per year"} open={!hasAnyMoney(economics)}>
                <PrefillBar product={c.product} economics={economics} ready={req !== null} onFill={setEconomics} />
                <EconomicsEditor value={economics} onChange={setEconomics} product={c.product} countries={countries} priced={pricedEconomics(c)} />
                <OperationalFields value={economics} onChange={setEconomics} product={c.product} readOnly={readOnly} serverError={opsError} className="mt-4" validity={validity} />
              </Fold>
            </div>
          </div>
        )}
        {searching && (
          <>
            <p role="status" className="sr-only">
              {announce}
            </p>
            <LiveTable rows={rows} baseline={baseline} lit={lit} hasImportValue={(c.economics?.annual_import_value_usd ?? 0) > 0} />
          </>
        )}
        {/* #4: the decision first (band above), then the moves and why the
            best one is supported side by side; the diagram explains, so it
            comes after. Money inputs open in a drawer. */}
        {/* Top to bottom: the decision (band), every move searched, then why
            (left) beside what to do next (right); the rest folds (17 Oct). */}
        {result && <AllMoves result={result} onDraft={draft} stale={stale} hasImportValue={(c.economics?.annual_import_value_usd ?? 0) > 0} product={c.product} asOf={c.date} today={taxToday(c.economics, currentOrigin(c)?.country ?? c.prediction?.origin_country)} from={currentOrigin(c)?.country ?? c.prediction?.origin_country} />}
        {result && (
          <div>
            {lead && (
              <Fold title={lead.shown ? "Why it's backed" : "Why it's close"} meta="the past decision, side by side">
                <WhySupported plan={lead} asOf={c.date} />
              </Fold>
            )}
            {lead && c.product && (
              <Fold title="Your plants after the move" meta="what moves where">
                {movedParts(c.product, lead).some((g) => g.items.length > 0) ? <MoveIncludes product={c.product} plan={lead} /> : null}
                <PlantDiagram product={c.product} plan={lead} below={!best} />
              </Fold>
            )}
            <Fold title="Money assumptions" meta={economics.annual_import_value_usd ? `${money(economics.annual_import_value_usd)} imports a year · edit` : "no import value yet · edit"}>
              <p className="duo text-[13px]">
                {economics.annual_import_value_usd ? `${money(economics.annual_import_value_usd)} imports a year` : "No import value yet"}
                {Object.keys(economics.duty_rates ?? {}).length ? ` · duty ${Object.entries(economics.duty_rates ?? {}).map(([k, v]) => `${k} ${Math.round(v * 1000) / 10}%`).join(", ")}` : ""}{" "}
                <button type="button" className="inline-flex min-h-6 items-center text-ok underline underline-offset-2" onClick={() => setShowMoney(true)} aria-haspopup="dialog">
                  Edit
                </button>
              </p>
            </Fold>
            {result.backtest && btState !== "ready" ? (
              <Fold id="backtest" title="Backtest against Customs' real decision" open>
                <p role="status" className="duo text-[13px] text-dim">
                  {btState === "loading" ? (
                    copy.plan.backtestLoading
                  ) : (
                    <>
                      {copy.plan.backtestFailed}{" "}
                      <button
                        type="button"
                        className="inline-flex min-h-6 items-center text-ok underline underline-offset-2"
                        onClick={() => {
                          setLookup(null);
                          setLookupTry((n) => n + 1);
                        }}
                      >
                        {copy.plan.backtestRetry}
                      </button>
                    </>
                  )}
                </p>
              </Fold>
            ) : result.backtest && btShown ? (
              <Fold id="backtest" title="Backtest against Customs' real decision" meta={best ? backtestShort(btShown) : undefined} open={tour}>
                <BacktestPanel
                  v={btShown}
                  source={typeof (result.backtest as Record<string, unknown>).source === "string" ? String((result.backtest as Record<string, unknown>).source) : undefined}
                  closest={best ? undefined : closest}
                  target={target}
                  from={from}
                  tour={tour}
                  next={tour && lead ? draftHref(moveKey(lead)) : undefined}
                />
              </Fold>
            ) : null}
            {result.stats ? (
              <Fold
                title={
                  <>
                    How the moves were searched
                    <span className="ml-2 rounded-md bg-wash px-2 py-0.5 text-xs font-normal text-dim">Technical</span>
                  </>
                }
                meta={`${(result.stats as Record<string, number>).moves_searched} moves, precedent check bar ${BAR}`}
              >
                <Stats stats={result.stats as Record<string, number>} proxy={isProxy(c.llm_provider)} />
                <div className="mt-4">
                  <AllTrails result={result} />
                </div>
              </Fold>
            ) : null}
          </div>
        )}
        {result && !searching && (
          <div className="border-t border-line pt-3.5">
            <ReviewNote place="plan" best={Boolean(best)} />
          </div>
        )}
        {showMoney && (
          <MoneyDrawer
            onClose={() => {
              setShowMoney(false);
              setMoneyError(null);
            }}
          >
            <EconomicsEditor value={economics} onChange={setEconomics} product={c.product} countries={countries} priced={pricedEconomics(c)} />
            <OperationalFields value={economics} onChange={setEconomics} product={c.product} readOnly={readOnly} serverError={opsError} validity={validity} />
            {moneyError ? <ErrorBox error={moneyError} demoTitle={c.display_name} /> : null}
            <Button variant="ghost" {...writeGate(caseReadOnly(c))} onClick={() => go(true)}>
              Search again with these inputs
            </Button>
          </MoneyDrawer>
        )}
      </Main>
      <Footer>
        <Next>
          {searching
            ? "Checking each move against earlier CBP rulings. This can take a minute or two."
            : best
              ? "Draft the ruling request for your broker."
              : closest
                ? "Draft for the closest move. The letter says it's below the bar."
                : result
                  ? "No move found support. Draft for the current setup, or compare other countries."
                  : `Search moves to ${target}.`}
        </Next>
        <div className="ml-auto flex flex-wrap items-center gap-2.5">
          {searching && (
            <>
              <Button variant="ghost" onClick={cancel}>
                Cancel
              </Button>
              <Button variant="ghost" onClick={toBackground} title={copy.queue.toBackgroundHint}>
                {copy.queue.toBackground}
              </Button>
            </>
          )}
          {best ? (
            <Button onClick={() => draft(moveKey(best))}>{copy.plan.draft}</Button>
          ) : closest ? (
            <>
              <Button onClick={() => draft(moveKey(closest))}>{copy.plan.draftClosest}</Button>
            </>
          ) : result ? (
            // Nothing cleared or came close: the letter can still go out for
            // today's setup (#84), as the Draft tab already allowed.
            <ButtonLink href={`/cases/${encodeURIComponent(id)}/draft`}>Draft for the current setup →</ButtonLink>
          ) : !searching ? (
            // Same place as every other step's main action.
            <Button onClick={run} disabled={!req || caseReadOnly(c)} title={caseReadOnly(c) ? VIEWER_REASON : undefined}>
              Search moves to <Flag country={target} size={12} /> {target} →
            </Button>
          ) : null}
        </div>
      </Footer>
    </>
  );
}

function Band({ children, left, right }: { children: React.ReactNode; left?: React.ReactNode; right?: string }) {
  return (
    <section aria-label="Plan summary" className="border-b border-dashed border-guide">
      <div className="column relative mx-auto grid max-w-[1240px] items-end gap-8 px-4 pb-8 pt-10 sm:px-10 lg:grid-cols-[minmax(0,1fr)_280px_250px] lg:gap-11">
        {left && <Dimension className="absolute left-4 top-3 sm:left-10">{left}</Dimension>}
        {/* Two labels on one line collide on a phone (judge panel round 4,
            F1): the right one is shown from sm up only. */}
        {right && <Dimension className="absolute right-4 top-3 hidden sm:right-10 sm:block">{right}</Dimension>}
        {children}
      </div>
    </section>
  );
}

function To({ country }: { country: string }) {
  return (
    <span className="inline-flex items-center gap-2.5 whitespace-nowrap">
      <Flag country={country} size={26} />
      {country}
    </span>
  );
}

// "7 moves · about 1–2 min · about $0.13–0.38", or, with every move
// already checked, a replay that costs nothing.
function estimateWords(e: PlanEstimate): string {
  const moves = `${e.moves ?? 0} ${e.moves === 1 ? "move" : "moves"}`;
  if ((e.model_calls?.max ?? 1) === 0) return `${moves}. ${copy.plan.estimate.cached}`;
  const lo = e.wall_seconds?.min ?? 0;
  const hi = e.wall_seconds?.max ?? lo;
  const time =
    hi < 90 ? range(Math.round(lo), Math.round(hi), " s") : range(Math.max(1, Math.round(lo / 60)), Math.max(1, Math.round(hi / 60)), " min");
  const money = (v: number) => (v < 0.01 ? "under $0.01" : `$${v.toFixed(2)}`);
  const cmin = e.cost_usd?.min ?? 0;
  const cmax = e.cost_usd?.max ?? cmin;
  const cost = money(cmin) === money(cmax) ? money(cmax) : cmin < 0.01 ? `up to ${money(cmax)}` : `$${cmin.toFixed(2)}–${cmax.toFixed(2)}`;
  return `${moves} · about ${time} · about ${cost}.`;
}

const range = (a: number, b: number, unit: string) => (a === b ? `${a}${unit}` : `${a}–${b}${unit}`);

function sentence(p: Plan) {
  return movePhrase(p);
}

function PlanBand({
  plan,
  target,
  below,
  stale,
  demoted,
  objective,
  product,
  backtest,
  result,
  hasImportValue,
  rates,
  from,
  today,
  onAddImportValue,
}: {
  hasImportValue: boolean;
  today?: number | null;
  rates?: Record<string, number>;
  from?: string | null;
  onAddImportValue: () => void;
  result?: PlanResult;
  plan: Plan;
  product?: Product | null;
  backtest?: BacktestView;
  target: string;
  below: boolean;
  shown: number;
  total: number;
  stale?: boolean;
  demoted?: number;
  objective?: PlanResult["objective"];
}) {
  const stepNo = useStepLabel("plan", "Step 3 of 4");
  const v = plan.verdict?.confidence;
  const small = smallestSupported(result?.plans ?? [], product);
  const support = plan.verdict?.supporting_ruling;
  const loses = leadLoses(plan, stale);
  // Canvas "Every page, proposed" 04 (1 Dec): the best move is the headline
  // with the yearly money beside it; the check's ruler and the reaches-origin
  // chip are gone (the folds below hold them).
  return (
    <section aria-label="Plan summary" className="column mx-auto w-full max-w-[1240px] px-4 pt-10 sm:px-10">
      <div className="grid items-end gap-10 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div className="flex min-w-0 flex-col gap-3.5">
          <p className={cx("eyebrow", below && "text-ask")}>
            {stepNo} · {below ? copy.plan.none : loses ? "No move lowers the cost" : "The best move"}
          </p>
          <h1 className="text-[32px] font-medium leading-tight tracking-[-0.03em] sm:text-[40px]">
            {loses ? "Keep the current setup" : below ? "Closest: move " : "Move "}
            {!loses && <Explained text={sentence(plan)} terms={["pcba"]} />}
            {!loses && " to "}
            {!loses && <To country={target} />}
          </h1>
          {loses ? (
            <p className="duo max-w-[80ch] text-sm text-dim">
              Moving <Explained text={sentence(plan)} terms={["pcba"]} /> to <To country={target} /> costs more a year.
            </p>
          ) : null}
          <div className="flex flex-wrap gap-2.5">
            {below ? (
              <Chip tone="ask" className="biz-chip ask">△ Below the bar · {conf(v)}</Chip>
            ) : (
              <Chip tone="ok" className="biz-chip ok">
                Backed by {support ? <>past decision <RulingLink id={support} support /></> : "a past decision"}
              </Chip>
            )}
            {!below && backtest ? (
              <a href="#backtest" className="biz-chip ok">
                {backtestShort(backtest)}
              </a>
            ) : null}
            {!below && !loses && small === plan ? <Chip className="biz-chip">Smallest move that works</Chip> : null}
            {!below ? <TierChip plan={plan} result={result} /> : null}
            <PlanRuleChip plan={plan} explain />
          </div>
          <PlanRuleNote plan={plan} className="max-w-[80ch]" />
          {!below && small && small !== plan ? (
            <p className="duo max-w-[80ch] text-xs text-dim">{copy.plan.tier.smallestLine(movePhrase(small, product?.family), partsMoved(small, product))}</p>
          ) : null}
          {demoted ? <p className="text-[13px] text-dim">{demoted} more cleared it but not your operating inputs.</p> : null}
        </div>
        <div className="biz-card p-6">
          {!stale && !plan.operations && (!hasImportValue || plan.net_priced === false) ? (
            <>
              <p className="eyebrow">Yearly saving</p>
              <p className="mt-1 text-[22px] leading-tight text-dim">Not calculated</p>
              <p className="mt-1 text-sm text-dim">{unpricedReason(hasImportValue, rates, from, target)}</p>
              <button type="button" className="mt-2 inline-flex min-h-11 items-center text-sm text-ok underline underline-offset-2" onClick={onAddImportValue} aria-haspopup="dialog">
                {hasImportValue ? "Edit money inputs" : "Add import value"}
              </button>
            </>
          ) : <BandNet plan={plan} below={below} stale={stale} objective={objective} today={today} />}
        </div>
      </div>
    </section>
  );
}

function NoneBand({ target, demoted, stale }: { target: string; demoted?: boolean; stale?: boolean }) {
  const stepNo = useStepLabel("plan", "Step 3 of 4");
  return (
    <Band>
      <div>
        <p className="eyebrow text-ask">{stepNo} · No plan reached {target}</p>
        {demoted ? (
          <h1 className="duo mt-1 text-[26px] font-normal leading-tight tracking-[-0.05em]">{stale ? copy.stale.noneBand : copy.opsResult.noneBand}</h1>
        ) : (
          <h1 className="duo mt-1 text-[26px] font-normal leading-tight tracking-[-0.05em]">No move found precedent support for {target} with these plants.</h1>
        )}
      </div>
    </Band>
  );
}

function StartBand({ target, c, rates }: { target: string; c: CaseResponse; rates?: Record<string, number> }) {
  const stepNo = useStepLabel("plan", "Step 3 of 4");
  const cur = currentOrigin(c);
  const today = cur?.country ?? c.prediction?.origin_country;
  // #1218: a move to a country with a higher import tax is not a saving. Say
  // so before the search, with both rates.
  const pct = (x: number) => `${Math.round(x * 1000) / 10}%`;
  const higher = today && rates?.[target] !== undefined && rates?.[today] !== undefined && rates[target] >= rates[today] ? { to: rates[target], now: rates[today] } : null;
  return (
    <Band>
      <div>
        <p className="eyebrow">{stepNo} · Plan</p>
        <h1 className="duo mt-1 text-[26px] font-normal leading-tight tracking-[-0.05em] sm:text-[32px]">
          Which operations would have to move for the origin to become <To country={target} />?
        </h1>
        <p className="duo mt-3 text-sm text-dim">
          Today: <Country name={cur?.country ?? c.prediction?.origin_country} /> {cur?.ruling ? <>(CBP, <RulingLink id={cur.ruling} />)</> : "(likely origin)"}. Moves only go to plants your product lists.
        </p>
        {higher && (
          <p role="note" className="duo mt-3 border border-ask-line bg-ask-wash px-3 py-2 text-sm text-ask">
            A move to {target} would not lower the U.S. import tax: {target} {pct(higher.to)}, {today} (today) {pct(higher.now)}. Your parts list has no plant in a country with a lower tax. To compare one, add a plant in that country in the full form.
          </p>
        )}
      </div>
    </Band>
  );
}

// After this long the search is slower than usual (the model provider is
// busy and calls are being spaced out); say so instead of a stale estimate.
const SLOW_MS = 3 * 60 * 1000;

function SearchingBand({ target, progress }: { target: string; progress: { done: number; total: number; since: number } }) {
  const stepNo = useStepLabel("plan", "Step 3 of 4");
  const [slow, setSlow] = useState(() => Date.now() - progress.since > SLOW_MS);
  useEffect(() => {
    if (slow) return;
    const t = setTimeout(() => setSlow(true), Math.max(0, progress.since + SLOW_MS - Date.now()));
    return () => clearTimeout(t);
  }, [slow, progress.since]);
  return (
    <Band right="moves run in parallel">
      <div>
        <p className="eyebrow">{stepNo} · {copy.plan.searching}</p>
        <h1 className="duo mt-1 text-[26px] font-normal leading-tight tracking-[-0.05em] sm:text-[32px]">
          Checking each move to <To country={target} /> against earlier CBP rulings
        </h1>
      </div>
      <div>
        <p className="eyebrow">Elapsed</p>
        <p className="mt-1 text-[44px] leading-none tracking-[-0.05em]">
          <Elapsed since={progress.since} />
        </p>
        <p role="status" className={cx("duo mt-2 max-w-[34ch] text-xs", slow ? "text-ask" : "text-dim")}>
          {slow ? copy.plan.slow : copy.plan.usually}
        </p>
      </div>
      <div>
        <p className="eyebrow">
          {progress.done} of {progress.total || "…"} moves checked
        </p>
        <div className="relative mt-3 h-1 bg-wash" role="progressbar" aria-valuemin={0} aria-valuemax={progress.total || 1} aria-valuenow={progress.done}>
          <i className="absolute inset-y-0 left-0 bg-ok transition-[width]" style={{ width: `${progress.total ? (progress.done / progress.total) * 100 : 3}%` }} />
        </div>
      </div>
    </Band>
  );
}

function outcome(p: Plan | undefined) {
  if (!p) return null;
  if (p.shown) return <Chip tone="ok">Plan</Chip>;
  const k = p.rejection_kind ?? "";
  return <Chip tone={k === "below_confidence_bar" ? "ask" : undefined}>{k === "below_confidence_bar" ? "△ " : ""}{rejectionLabels[k] ?? k}</Chip>;
}

function LiveTable({ rows, baseline, lit, hasImportValue }: { rows: Row[]; baseline: Plan | null; lit: string | null; hasImportValue: boolean }) {
  return (
    <ScrollX label="Moves checked so far">
      <table className="w-full min-w-[640px] border-collapse border border-edge bg-sheet text-[13px] shadow-[4px_4px_0_var(--shadow)]">
        <thead>
          <tr>
            {["Move", "Outcome", "Precedent check", "Net per year"].map((h) => (
              <th key={h} scope="col" className="border-b border-line bg-paper px-3.5 py-2.5 text-left text-[11px] font-medium uppercase tracking-[0.08em] text-dim">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          <tr className="border-b border-line text-dim">
            <td className="px-3.5 py-2.5">Current setup</td>
            <td className="px-3.5 py-2.5">{baseline ? <Chip>Baseline</Chip> : "…"}</td>
            <td className="px-3.5 py-2.5">—</td>
            <td className="px-3.5 py-2.5">{baseline ? hasImportValue ? "$0" : "Not calculated" : ""}</td>
          </tr>
          {rows.map((r) => (
            <tr key={r.key} className={cx("border-b border-line last:border-0 transition-colors", lit === r.key && "bg-ok-wash")}>
              <td className="duo px-3.5 py-2.5">
                {r.description}
                {(r.advice || r.plan?.from_advice) && <span className="mt-0.5 block text-xs text-ask">{copy.plan.advice.tried}</span>}
              </td>
              <td className="px-3.5 py-2.5">{r.plan ? outcome(r.plan) : <span className="text-dim">{r.started ? "Checking precedent…" : "Queued"}</span>}</td>
              <td className="px-3.5 py-2.5">{r.plan ? <MiniRuler value={r.plan.verdict?.confidence} /> : null}</td>
              <td className="px-3.5 py-2.5">{r.plan ? !r.plan.operations && (!hasImportValue || r.plan.net_priced === false) ? "Not calculated" : netText(r.plan) : ""}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </ScrollX>
  );
}

// Why the lead move is (or nearly is) supported: flat, summarised; the
// verifier's full reasoning folds behind "Read the full check".
function WhySupported({ plan, asOf }: { plan: Plan; asOf?: string | null }) {
  const v = plan.verdict ?? {};
  return (
    <section aria-label="Precedent check" className="text-[13px]">
      <h3 className="eyebrow mb-1">{plan.shown ? copy.plan.whySupported : copy.plan.closestEvidence}</h3>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
        <dt className="text-dim">Check</dt>
        <dd>
          {[conf(v.confidence), agreementWords(v.agreement)].filter(Boolean).join(" · ")}
        </dd>
        <dt className="text-dim">Supports</dt>
        <dd>{v.supporting_ruling ? <RulingLink id={v.supporting_ruling} asOf={asOf} support /> : "none found"}</dd>
        <dt className="text-dim">Counter</dt>
        <dd>{v.counter_ruling ? <RulingLink id={v.counter_ruling} /> : "none found"}</dd>
      </dl>
      {v.reasoning && <Reasoning text={v.reasoning} />}
    </section>
  );
}

function MoneyDrawer({ onClose, children }: { onClose: () => void; children: React.ReactNode }) {
  return (
    <Drawer
      label="Money inputs"
      onClose={onClose}
      width={600}
      header={
        <>
          <b className="font-medium text-ink">◆ Money inputs</b>
          <span>illustrative — editable</span>
        </>
      }
    >
      <div className="flex flex-col gap-4 p-5">{children}</div>
    </Drawer>
  );
}

// The verifier's reasoning runs to several hundred words: show the first
// four lines and fold the rest behind "Read the full check".
function Reasoning({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  // The first two sentences while folded (copy sweep 1: fewer words on screen).
  const cuts = [...text.matchAll(/[.!?]\s+(?=[A-Z])/g)];
  const lead = cuts.length > 1 ? text.slice(0, (cuts[1].index ?? 0) + 1) : text;
  return (
    <div className="mt-3">
      <p className="read text-[14px] leading-relaxed text-body">{open || text.length <= 280 ? text : lead}</p>
      {text.length > 280 && (
        <button type="button" className="mt-1.5 text-[13px] text-ok hover:underline" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {open ? "Show less" : "Read the full check →"}
        </button>
      )}
    </div>
  );
}

function AllMoves({ result, onDraft, stale, hasImportValue, product, asOf, today, from }: { result: PlanResult; onDraft: (key: string) => void; stale?: boolean; hasImportValue: boolean; product?: Product | null; asOf?: string | null; today?: number | null; from?: string | null }) {
  const rejected = result.rejected ?? [];
  // Shown plans first, then the rest closest first (precedent check, then
  // net), matching the band (DESIGN.md: "every row greyed, closest first");
  // "No change" last.
  const byCheck = (a: Plan, b: Plan) => (b.verdict?.confidence ?? 0) - (a.verdict?.confidence ?? 0) || (b.net_per_year ?? 0) - (a.net_per_year ?? 0);
  const below = rejected.filter((p) => p.rejection_kind === "below_confidence_bar").sort(byCheck);
  const others = rejected.filter((p) => p.rejection_kind !== "below_confidence_bar" && p.rejection_kind !== "current_setup");
  const noChange = rejected.filter((p) => p.rejection_kind === "current_setup");
  // Operations mode: the server's order is the ranking (shown plans priced
  // first, then rejected rows with cost demotions ahead of the confidence-bar
  // rows), so the rejected rows keep it; "No change" stays last.
  const opsMode = [...(result.plans ?? []), ...rejected].some((p) => p.operations);
  const every = opsMode ? [...(result.plans ?? []), ...rejected.filter((p) => p.rejection_kind !== "current_setup"), ...noChange] : [...(result.plans ?? []), ...below, ...others, ...noChange];
  // Count moves only, as the search band does; "No change" is the baseline.
  const moves = every.length - noChange.length;
  const [open, setOpen] = useState(false);
  const all = open ? every : every.slice(0, 3);
  const remaining = every.slice(3);
  const remainingMoves = remaining.filter((p) => p.rejection_kind !== "current_setup").length;
  const remainingSetup = remaining.some((p) => p.rejection_kind === "current_setup");
  const moreLabel = remainingMoves
    ? `Show the other ${remainingMoves} ${remainingMoves === 1 ? "move" : "moves"}${remainingSetup ? " and the current setup" : ""}`
    : "Show the current setup";
  const small = smallestSupported(result.plans ?? [], product);
  // A result stored before D341 keeps its net-only order (it is the order
  // the stored backtest read); say so when that could differ.
  const storedOrder = !result.ranking && (result.plans?.length ?? 0) > 1;
  const plans = result.plans?.length ?? 0;
  return (
    <section className="biz-card min-w-0 p-6 sm:p-8" aria-labelledby="moves-h">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 id="moves-h" className="text-[22px] font-medium tracking-[-0.02em]">
          {plans ? "Moves that work" : "Moves searched, closest first"}
        </h2>
        <span className="text-[13px] text-dim">
          {plans} of {moves} moves are backed by a past decision
        </span>
      </div>
      {/* #1361: the yearly savings below are measured against this. */}
      {today != null && !stale ? (
        <p className="mt-2 text-sm">
          You pay <span className="font-medium">{money(today)}</span> import tax a year today{from ? <>, making it in {from}</> : null}. Each saving below comes off this.
        </p>
      ) : null}
      {storedOrder ? <p className="duo mt-2 text-xs text-dim">{copy.plan.tier.stored}</p> : null}
      {planRuleCaption(result) ? <p className="duo mt-2 max-w-[80ch] text-xs text-dim">{planRuleCaption(result)}</p> : null}
      <div className="relative mt-3 overflow-x-auto">
        <table className="w-full border-collapse text-[15px] max-sm:block sm:min-w-[560px]">
          <thead className="max-sm:sr-only">
            <tr>
              {["Move", "Backed by", "Yearly saving", ""].map((h, i) => (
                <th key={i} scope="col" className="whitespace-nowrap border-b border-line py-2 pr-4 text-left text-[12.5px] font-normal text-dim">
                  {h || <span className="sr-only">Draft</span>}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="max-sm:block">
            {all.map((p) => {
              const key = moveKey(p);
              const grey = !p.shown;
              return (
                <tr key={key || "baseline"} className={cx("border-b border-line/60 align-top last:border-0 max-sm:grid max-sm:grid-cols-[1fr_auto] max-sm:gap-x-3 max-sm:gap-y-1.5 max-sm:py-3", grey && "text-dim")}>
                  <td className="duo py-3.5 pr-4 text-ink max-sm:col-span-2 max-sm:p-0">
                    {p.description}
                    {p.shown && small === p ? <span className="biz-chip ml-2 align-middle">Smallest move that works</span> : null}
                    {!p.shown ? <span className="ml-2 align-middle">{outcome(p)}</span> : null}
                    {isCostRejection(p) ? (
                      <span className="mt-0.5 block text-xs text-dim">
                        <b className="font-medium text-ink">{copy.opsResult.rejectedOps}.</b> {stale ? copy.opsResult.rejectedOpsStale : p.rejection_reason}
                      </span>
                    ) : p.rejection_kind === "below_confidence_bar" && !p.verdict?.supporting_ruling ? (
                      <span className="mt-0.5 block text-xs text-dim">{copy.plan.belowBarRow(conf(p.verdict?.confidence))}</span>
                    ) : !p.shown && p.rejection_kind !== "below_confidence_bar" && p.rejection_reason ? (
                      <span className="mt-0.5 block text-xs text-dim">{p.rejection_reason}</span>
                    ) : null}
                    {p.operations && !stale && <OpsDetail ops={p.operations} objective={result.objective} className="mt-1.5" />}
                    {p.rule_check ? (
                      <span className="mt-1 flex flex-wrap gap-1.5">
                        <PlanRuleChip plan={p} />
                      </span>
                    ) : null}
                    <PlanRuleNote plan={p} className="mt-0.5" />
                    {p.from_advice && <span className="mt-0.5 block text-xs text-ask">{copy.plan.advice.tried}</span>}
                    {p.near_miss && <NearMiss nm={p.near_miss} fallbackRuling={p.verdict?.supporting_ruling} />}
                  </td>
                  <td className="whitespace-nowrap py-3.5 pr-4 text-[13px] text-dim max-sm:p-0">
                    {p.verdict?.supporting_ruling ? (
                      <>
                        {p.shown ? "Backed by " : "Closest "}
                        <RulingLink id={p.verdict.supporting_ruling} asOf={asOf} support />
                      </>
                    ) : p.rejection_kind === "current_setup" ? (
                      "—"
                    ) : (
                      "none found"
                    )}
                  </td>
                  <td className="whitespace-nowrap py-3.5 pr-4 font-mono text-[17px] tabular-nums max-sm:p-0 max-sm:text-right">
                    {stale ? <span className="font-sans text-sm text-dim">{copy.stale.hidden}</span> : !p.operations && (!hasImportValue || p.net_priced === false) ? <span className="font-sans text-sm text-dim">Not calculated</span> : netText(p)}
                    {p.operations && !stale && <OpsScope ops={p.operations} className="mt-1 max-w-[30ch] whitespace-normal font-sans text-[11px]" />}
                  </td>
                  <td className="py-3.5 text-right max-sm:col-span-2 max-sm:p-0 max-sm:text-left empty:max-sm:hidden">
                    {(p.shown || p.rejection_kind === "below_confidence_bar") && key ? (
                      <button type="button" className="inline-flex min-h-11 items-center whitespace-nowrap text-sm text-ok hover:underline sm:min-h-0" onClick={() => onDraft(key)}>
                        Draft{p.shown ? "" : " (below bar)"} →
                      </button>
                    ) : null}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {every.length > 3 && (
        <button type="button" className="mt-3 inline-flex min-h-11 items-center text-sm text-ok hover:underline" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {open ? "Show the top 3" : moreLabel}
        </button>
      )}
      {open && result.duty_rates_note && <p className="duo mt-2 text-xs text-dim">Duty rates: {result.duty_rates_note}</p>}
    </section>
  );
}

// How the check found each move's rulings, for every move in one place
// (canvas 04: one fold for all, not one per row).
function AllTrails({ result }: { result: PlanResult }) {
  const rows = [...(result.plans ?? []), ...(result.rejected ?? [])].filter((p) => p.verdict?.trail?.length);
  if (!rows.length) return <p className="duo text-[13px] text-dim">No search trail was recorded for these moves.</p>;
  return (
    <div className="flex flex-col gap-3">
      {rows.map((p) => (
        <div key={moveKey(p) || "baseline"}>
          <p className="duo text-[13px] font-medium">{p.description}</p>
          <CheckTrail trail={p.verdict?.trail} />
        </div>
      ))}
    </div>
  );
}

type Trail = NonNullable<NonNullable<Plan["verdict"]>["trail"]>;

// How the precedent check found its rulings (D80): each search with the
// rulings it returned and each ruling read, in the order it ran them (read a
// ruling, then search for a counter-ruling). Verdicts cached before D80
// carry no trail, and then there is no fold.
function CheckTrail({ trail }: { trail: Trail | undefined }) {
  if (!trail?.length) return null;
  const searches = trail.filter((t) => t.tool === "search");
  const reads = trail.filter((t) => t.tool === "read");
  const T = copy.plan.trail;
  return (
    <details className="group mt-2 text-xs text-dim">
      <summary className="min-h-6 cursor-pointer list-none py-0.5 [&::-webkit-details-marker]:hidden">
        <span aria-hidden="true" className="mr-1.5 inline-block w-2.5 text-ok transition-transform group-open:rotate-90">
          ▸
        </span>
        <span className="text-ok hover:underline">{T.title}</span> · {T.count(searches.length, reads.length)}
      </summary>
      <ol className="mt-1.5 flex flex-col gap-1 border-l border-line pl-3">
        {trail.map((t, i) =>
          t.tool === "read" ? (
            <li key={i}>
              <span className="text-ink">{T.read}</span> {t.rulings?.[0] ? <RulingLink id={t.rulings[0]} /> : `${t.query ?? ""} (${T.notFound})`}
            </li>
          ) : (
            <li key={i}>
              <span className="text-ink">{T.searched}</span> <span className="duo">“{t.query}”</span>
              <span className="block">
                {t.rulings?.length ? (
                  <>
                    {T.returned}{" "}
                    {t.rulings.map((r, j) => (
                      <span key={r}>
                        {j > 0 && ", "}
                        <RulingLink id={r} />
                      </span>
                    ))}
                  </>
                ) : (
                  T.nothing
                )}
              </span>
            </li>
          ),
        )}
      </ol>
    </details>
  );
}

// Near-miss advice (D81): on at most two rows under the bar, what differs
// from the supporting ruling and what would match it. Advice only, from one
// more model call; it changes neither the check, the bar nor the row.
function NearMiss({ nm, fallbackRuling }: { nm: NonNullable<Plan["near_miss"]>; fallbackRuling?: string }) {
  const ruling = nm.ruling || fallbackRuling;
  const N = copy.plan.nearMiss;
  if (!nm.difference && !nm.would_match) return null;
  // One line in the row; the advice opens under it (#232), so the table
  // stays scannable.
  return (
    <details className="group mt-1.5 text-xs text-dim">
      <summary className="inline-flex min-h-6 cursor-pointer list-none items-center gap-1.5 [&::-webkit-details-marker]:hidden">
        <span className="text-ask hover:underline">{N.short.replace(/:$/, "")}</span>
        <span aria-hidden="true" className="inline-block w-2.5 text-ask transition-transform group-open:rotate-90">
          ▸
        </span>
      </summary>
      <div className="mt-1 border-l-2 border-ask-line pl-3">
        <p className="mb-0.5 text-[11px] uppercase tracking-[0.06em] text-ask">{N.label}</p>
        {nm.difference && <p className="read text-[13px] leading-relaxed text-body">{nm.difference}</p>}
        {nm.would_match && (
          <p className="read mt-1 text-[13px] leading-relaxed text-body">
            <span className="text-ink">
              {N.wouldMatch} {ruling ? <RulingLink id={ruling} /> : N.theRuling} {N.if}
            </span>{" "}
            {nm.would_match}
          </p>
        )}
        <p className="mt-1 text-[11px]">{N.note}</p>
      </div>
    </details>
  );
}

const parts = (n: number) => `${n} ${n === 1 ? "part" : "parts"}`;

// The fold's short meta: "all 6 changed parts · 3 more moved".
function backtestShort(v: BacktestView): string {
  const k = v.missed.length === 0 ? `all ${parts(v.changed.length)} that changed` : `${v.moved.length} of ${parts(v.changed.length)} that changed`;
  return v.alsoKept.length ? `${k} · moves ${v.alsoKept.length} more` : k;
}

// The band's sentence: what the comparison is, and that it is not blind.

// With no plan over the bar the backend compares CBP's change with nothing,
// so the view compares it with the closest move the page highlights instead.
function BacktestPanel({
  v,
  source,
  closest,
  target,
  from,
  tour,
  next,
}: {
  tour?: boolean;
  v: BacktestView;
  source?: string;
  closest?: Plan;
  target: string;
  from: string;
  next?: string;
}) {
  return (
    <div className="flex flex-col gap-2.5">
      {tour ? (
        <p className="eyebrow">
          {copy.tour.stepOf(2)} · {copy.tour.steps[1]}
        </p>
      ) : null}
      {!closest && v.matches ? (
        <p>
          <Chip tone="ok">Matches CBP&apos;s actual change</Chip>
        </p>
      ) : null}
      <p className="duo text-[13px]">
        Parts the maker really moved from {from} to {target}
        {v.ruling ? <> (CBP&apos;s later ruling <RulingLink id={v.ruling} />)</> : null}: {parts(v.changed.length)}.{" "}
        {closest ? (
          <>
            The closest move ({movePhrase(closest)}) moves {v.moved.length} of them.
          </>
        ) : v.missed.length === 0 ? (
          <>This plan moves {v.changed.length === 1 ? "that part" : `all ${v.changed.length}`}.</>
        ) : (
          <>This plan moves {v.moved.length} of them.</>
        )}
      </p>
      <div className="flex flex-wrap gap-1.5" aria-label="Parts the real change switched">
        {v.changed.map((a) => (
          <span key={a} className={cx("border px-2 py-0.5 text-[11.5px]", v.moved.includes(a) ? "border-ok text-ok" : "border-line")}>
            {a}
            {v.moved.includes(a) ? null : <span className="sr-only"> (not moved by this plan)</span>}
          </span>
        ))}
      </div>
      {v.alsoKept.length ? (
        <>
          <p className="duo text-[13px]">
            It also moves {v.alsoKept.length === 1 ? "a part" : `${v.alsoKept.length} parts`} the maker kept in {from}: the {andList(v.alsoKept)}. A smaller move may have been enough
            {v.keptGroups.length ? <> (they share a group: {andList(v.keptGroups.map((g) => (/^[A-Z][a-z]/.test(g) ? g[0].toLowerCase() + g.slice(1) : g)))})</> : null}.
          </p>
          <div className="flex flex-wrap gap-1.5" aria-label={`Parts the real change kept in ${from} that this plan moves`}>
            {v.alsoKept.map((a) => (
              <span key={a} className="border border-ask-line px-2 py-0.5 text-[11.5px] text-ask">
                {a}
              </span>
            ))}
          </div>
        </>
      ) : null}
      {v.already.length ? (
        <p className="text-xs text-dim">
          Not counted: the {andList(v.already)}, already made in {target} before the change.
        </p>
      ) : null}
      <p className="duo border-l-2 border-ask-line pl-3 text-xs text-body">
        Not a blind test: three-group moves were added after the 2026 change was public (
        <a href={decisionHref("D84")} target="_blank" rel="noreferrer" className="text-ok underline underline-offset-2">
          why
        </a>
        ). The check still reads only rulings from before the check date.
      </p>
      {source ? <p className="text-xs text-dim">Source: {source}</p> : null}
      {next ? (
        <p>
          <a href={next} className="inline-flex min-h-8 items-center text-[13px] text-ok underline underline-offset-2">
            {copy.tour.next(copy.tour.steps[2])}
          </a>
        </p>
      ) : null}
    </div>
  );
}

function Stats({ stats, proxy }: { stats: Record<string, number>; proxy: boolean }) {
  return (
    <span className="text-[11px] text-dim">
      {stats.moves_searched} moves searched{stats.advice_followed ? ` (${stats.advice_followed} from advice)` : ""} · {stats.engine_calls} engine calls · {Math.round(stats.wall_seconds ?? 0)} s{proxy ? ` · ${copy.proxy}` : ""}
    </span>
  );
}
