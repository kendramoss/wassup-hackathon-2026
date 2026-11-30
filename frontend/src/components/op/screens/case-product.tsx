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
import { ButtonLink, Fold, Panel, Spinner } from "../ui";

// Step 1 for an existing case: what the engine read. A case is not edited in
// place; "Start a new check" copies nothing and keeps this one intact.
export function CaseProduct() {
  return (
    <CaseShell tab="product">
      {({ id, c, reload }) => (
        <>
          <Main className="flex max-w-[1240px] flex-col gap-6">
            <div>
              <StepEyebrow tab="product" followUps={hasFollowUps(c)} />
              <h1 className="mt-1 text-xl tracking-[-0.04em]">{c.product?.name || "Pasted description"}</h1>
              {c.product?.description && <Description text={c.product.description} />}
            </div>
            {c.product?.components?.length ? (
              <Panel>
                <PartsByGroup product={c.product} origin={c.prediction?.origin_country} />
              </Panel>
            ) : null}
            {c.product?.components?.length && c.prediction?.origin_country ? <BomVersion id={id} c={c} reload={reload} /> : null}
            <div>
              <Fold title="Facts the engine read" open={!c.product?.components?.length}>
                <p className="duo whitespace-pre-wrap text-[13px] leading-relaxed">{c.facts}</p>
              </Fold>
            </div>
            <p className="text-[13px] text-dim">
              <Link href={`/cases/new?from=${encodeURIComponent(id)}`} className="inline-flex items-center text-ok underline underline-offset-2">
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

// The product's own description, first sentence shown; the rest on request.
function Description({ text }: { text: string }) {
  const cut = text.search(/\.\s/);
  if (cut < 0 || cut > text.length - 3) return <p className="duo mt-1 max-w-[80ch] text-sm text-dim">{text}</p>;
  return (
    <details className="group duo mt-1 max-w-[80ch] text-sm text-dim">
      <summary className="cursor-pointer list-none [&::-webkit-details-marker]:hidden">
        {text.slice(0, cut + 1)} <span className="text-ok group-open:hidden">More</span>
      </summary>
      {text.slice(cut + 2)}
    </details>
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
