"use client";

import { MarketTag } from "./market-picker";
import { hasFollowUps } from "@/lib/market";
import { useParams, useRouter } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import Link from "next/link";
import { ApiError, type CaseResponse } from "@/lib/api/client";
import { formatDate, stepIndex } from "@/lib/format";
import { copy } from "@/lib/copy";
import { caseReadOnly } from "@/lib/roles";
import { caseTitle, useCase } from "@/lib/use-case";
import { ActionSlotProvider } from "./action-bar";
import { GroupingProvider } from "./grouping";
import { canPlan, planTemplateVersion } from "@/lib/families";
import { AskDrawer } from "./ask-drawer";
import { BrokerReviewStatus } from "./broker-reviews";
import { RulingAlertsBanner } from "./ruling-alerts";
import { CaseTabs, ErrorBox, Main, tabStep, type CaseTab } from "./chrome";
import { DemoTour } from "./demo-tour";
import { CaseSkeleton } from "./skeletons";
import { prefetchSteps } from "./case-prefetch";

export type CaseCtx = {
  id: string;
  c: CaseResponse;
  // Takes the new case, or an updater applied to the newest one: an async
  // result merges into what the shell holds now, not the copy it rendered with.
  setCase: (next: CaseResponse | ((d: CaseResponse | null) => CaseResponse | null)) => void;
  reload: () => void;
  // Opens the Ask drawer (also offered as a suggestion on screens).
  ask: () => void;
};

// The case as the API stores it also carries current_origin (CBP's holding on
// the current setup), which the OpenAPI CaseResponse doesn't list yet.
export function currentOrigin(c: CaseResponse): { country?: string; ruling?: string } | undefined {
  return (c as CaseResponse & { current_origin?: { country?: string; ruling?: string } }).current_origin ?? c.plan?.current_origin;
}

// Loads the case from the URL and renders the step bar around a screen.
export function CaseShell({ tab, children }: { tab: CaseTab; children: (ctx: CaseCtx) => ReactNode }) {
  const { id } = useParams<{ id: string }>();
  const { data, error, reload, setData } = useCase(id);
  const [asking, setAsking] = useState(false);
  // Once the case is in, the other steps load behind it (4 Dec).
  const router = useRouter();
  const loadedId = data?.id;
  useEffect(() => {
    if (data && loadedId) prefetchSteps(data, (href) => router.prefetch(href));
    // Once per case: later edits to the case need no new prefetch.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loadedId, router]);
  const step = tabStep[tab];
  const gone = error instanceof ApiError && error.status === 404;
  const reached = data ? (stepIndex[data.step ?? "origin"] ?? 2) : step;
  const title = data ? (
    <>
      {caseTitle(data)} <span className="text-dim">· {formatDate(data.date)}</span>{" "}
      <span className="text-dim">
        · <MarketTag code={data.jurisdiction} />
      </span>
    </>
  ) : gone ? (
    "Check not found"
  ) : (
    "Loading…"
  );
  return (
    <ActionSlotProvider>
      <CaseTabs caseId={gone ? undefined : id} current={tab} reached={Math.max(reached, step)} title={title} onAsk={data?.prediction?.origin_country && hasFollowUps(data) ? () => setAsking(true) : undefined} followUps={data ? hasFollowUps(data) : true} noPlan={data ? !canPlan(data) : false} />
      {gone ? (
        // A deleted case or a mistyped link: say so and offer the way back (#88).
        <Main className="flex flex-col gap-3">
          <h1 className="text-xl tracking-[-0.04em]">Case not found</h1>
          <p className="duo max-w-[72ch] text-sm text-dim">
            There is no check <span className="font-mono">{id}</span>. It may have been deleted, the link may be incomplete, or it was started in another browser: each visitor sees only their own cases.
          </p>
          <p>
            <Link href="/examples" className="text-sm text-ok underline underline-offset-2">
              ← Back to examples and checks
            </Link>
          </p>
        </Main>
      ) : error ? (
        <Main>
          <ErrorBox error={error} onRetry={reload} />
        </Main>
      ) : !data ? (
        <Main>
          <CaseSkeleton />
        </Main>
      ) : (
        <>
          {caseReadOnly(data) && (
            <p role="status" className="duo mx-auto w-full max-w-[1240px] px-5 pt-3 text-[13px] text-dim">
              {copy.access.readOnlyNote}
            </p>
          )}
          <DemoTour id={id} tab={tab} />
          <BrokerReviewStatus id={id} c={data} />
          <RulingAlertsBanner c={data} setCase={setData} />
          <GroupingProvider madeWith={planTemplateVersion(data)}>{children({ id, c: data, setCase: setData, reload, ask: () => setAsking(true) })}</GroupingProvider>
        </>
      )}
      {asking && data && <AskDrawer c={data} onClose={() => setAsking(false)} onChat={(chat) => setData((d) => (d ? ({ ...d, chat } as CaseResponse) : d))} />}
    </ActionSlotProvider>
  );
}
