"use client";

import { useParams, useRouter } from "next/navigation";
import Link from "next/link";
import { useEffect } from "react";
import { stepIndex } from "@/lib/format";
import { hasFollowUps } from "@/lib/market";
import { BomVersion } from "../bom-version";
import { CaseShell } from "../case-shell";
import { Footer, Main, Next, StepEyebrow } from "../chrome";
import { PartsByGroup } from "../parts-by-group";
import { ButtonLink, Fold, Spinner } from "../ui";

// Step 1 for an existing case: what the engine read. A case is not edited in
// place; "Start a new check" copies nothing and keeps this one intact.
export function CaseProduct() {
  return (
    <CaseShell tab="product">
      {({ id, c, reload }) => (
        <>
          <Main className="flex max-w-[1240px] flex-col gap-6">
            {/* Canvas 02 (1 Dec): a big product name and one line of description. */}
            <div className="flex flex-col gap-2.5">
              <StepEyebrow tab="product" followUps={hasFollowUps(c)} />
              <h1 className="text-[34px] font-medium leading-tight tracking-[-0.03em] sm:text-[40px]">{c.product?.name || "Pasted description"}</h1>
              {c.product?.description ? (
                <p className="read max-w-[760px] truncate text-lg text-body" title={c.product.description}>
                  {c.product.description}
                </p>
              ) : null}
            </div>
            {c.product?.components?.length ? (
              <section className="biz-card p-7 sm:px-8">
                <PartsByGroup product={c.product} origin={c.prediction?.origin_country} />
              </section>
            ) : null}
            <div>
              {c.product?.components?.length && c.prediction?.origin_country ? <BomVersion id={id} c={c} reload={reload} /> : null}
              <Fold
                title={
                  <>
                    What the check read
                    <span className="ml-2 rounded-md bg-wash px-2 py-0.5 text-xs font-normal text-dim">Technical</span>
                  </>
                }
                meta="the description it was given"
                open={!c.product?.components?.length}
              >
                <p className="duo whitespace-pre-wrap text-[13px] leading-relaxed">{c.facts}</p>
              </Fold>
            </div>
            <p className="text-[13px] text-dim">
              <Link href={`/cases/new?from=${encodeURIComponent(id)}`} className="inline-flex min-h-11 items-center text-ok underline underline-offset-2">
                {c.product?.plants?.length ? "Start a new check from this one" : "Add parts and plants on a new check"}
              </Link>
            </p>
          </Main>
          <Footer>
            {c.jurisdiction !== "ca" && c.jurisdiction !== "eu" && c.jurisdiction !== "uk" && <Next>See the likely origin and the earlier rulings behind it.</Next>}
            <div className="ml-auto">
              <ButtonLink href={`/cases/${encodeURIComponent(id)}/origin`}>
                {c.jurisdiction === "ca" ? "Canada marking rules →" : c.jurisdiction === "eu" ? "EU origin rules →" : c.jurisdiction === "uk" ? "UK origin rules →" : "Likely origin →"}
              </ButtonLink>
            </div>
          </Footer>
        </>
      )}
    </CaseShell>
  );
}

// /cases/{id} reopens the case on its own step.
export function CaseRedirect() {
  const { id } = useParams<{ id: string }>();
  return (
    <CaseShell tab="origin">
      {({ c }) => <Go to={`/cases/${encodeURIComponent(id)}/${["product", "product", "origin", "plan", "draft"][stepIndex[c.step ?? "origin"] ?? 2]}`} />}
    </CaseShell>
  );
}

function Go({ to }: { to: string }) {
  const router = useRouter();
  useEffect(() => router.replace(to), [router, to]);
  return (
    <Main>
      <Spinner label="Opening the check…" />
    </Main>
  );
}
