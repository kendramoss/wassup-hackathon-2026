"use client";

// "What your broker sees" (D220): on a pinned demo no review link can be made,
// so the Draft step shows the /review page itself, filled from the draft on
// screen. No token exists, nothing is sent and no decision is recorded; the
// same components render it, so it can't drift from the real page.
import { useState } from "react";
import type { CaseResponse, ExportResponse, Plan } from "@/lib/api/client";
import { DISCLAIMER, type BrokerPacket } from "@/lib/broker-review";
import { Button } from "./ui";

// The packet the server would freeze for this draft, built from the case as
// shown: the plan's prediction and parts after the move when a plan is
// drafted, the cited rulings with what the case knows about them.
export function previewPacket(c: CaseResponse, draft: ExportResponse, plan: Plan | undefined, label: string, now = new Date()): BrokerPacket {
  const pred = plan?.prediction ?? c.prediction ?? {};
  const plants = new Map((c.product?.plants ?? []).map((p) => [p.id, p.country]));
  const moved = new Map((plan?.move ?? []).map((m) => [m.group, plants.get(m.to_plant ?? "")]));
  const components = (c.product?.components ?? []).map((x) => ({ name: x.name, made_in: (x.group && moved.get(x.group)) || x.made_in }));
  const cited = new Set(pred.cited_rulings ?? []);
  const known = new Map((c.precedents_detail ?? []).map((r) => [r.id, r]));
  const ids = [plan?.verdict?.supporting_ruling, plan?.verdict?.counter_ruling, ...cited].filter((x): x is string => Boolean(x));
  const rulings = [...new Set(ids)].map((id) => {
    const r = known.get(id);
    return { id, url: r?.url, date: r?.date ?? undefined, subject: r?.subject ?? undefined, origin: r?.origin ?? undefined };
  });
  const later = new Date(now.getTime() + 14 * 864e5);
  return {
    review: { id: "preview", status: "pending", subject: plan ? "plan" : "setup", draft_label: label, format: draft.format, created_at: now.toISOString(), expires_at: later.toISOString() },
    product_name: c.product?.name ?? c.display_name ?? "",
    product: c.product ? { name: c.product.name, components } : null,
    prediction: pred,
    cited_rulings: rulings,
    plan: plan
      ? {
          description: plan.description,
          predicted_origin: plan.prediction?.origin_country,
          supporting_ruling: plan.verdict?.supporting_ruling ?? undefined,
          counter_ruling: plan.verdict?.counter_ruling ?? undefined,
          check_confidence: plan.verdict?.confidence ?? undefined,
          below_bar: !plan.shown && plan.rejection_kind === "below_confidence_bar",
        }
      : null,
    draft: { format: draft.format, content: draft.content, notes: draft.notes },
    disclaimer: DISCLAIMER,
  };
}

// "Preview what your broker sees" (1 Dec): the letter as a PDF in a new tab,
// with the requester's details as filled in on screen. Made in the browser;
// nothing is sent or recorded.
export function BrokerPreview({ draft, letter, date, label }: { draft: ExportResponse | null; letter: string; date?: string; label: string }) {
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState<string | null>(null);
  const open = async () => {
    if (!draft) return;
    // Open the tab inside the click, before any await, so it isn't blocked.
    const tab = window.open("", "_blank");
    setBusy(true);
    try {
      const { letterPdf } = await import("@/lib/letter-pdf");
      const bytes = letterPdf({
        title: `Draft ruling request · for ${label}`,
        note: "What your broker gets to check, sign and file. A draft, not a ruling.",
        date: /\[FILL IN: date\]/.test(letter) ? undefined : date,
        letter,
      });
      const url = URL.createObjectURL(new Blob([bytes as BlobPart], { type: "application/pdf" }));
      if (tab) {
        tab.location.href = url;
        setBlocked(null);
      } else setBlocked(url);
      setTimeout(() => URL.revokeObjectURL(url), 10 * 60 * 1000);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-col gap-1.5">
      <Button variant="ghost" disabled={!draft || busy} onClick={open}>
        {busy ? "Making the PDF…" : "Preview what your broker sees"}
      </Button>
      <p className="text-xs text-dim">Opens the letter as a PDF in a new tab. Nothing is sent.</p>
      {blocked ? (
        <p role="status" className="text-xs">
          Your browser blocked the new tab.{" "}
          <a href={blocked} target="_blank" rel="noopener" className="text-ok underline underline-offset-2">
            Open the PDF
          </a>
        </p>
      ) : null}
    </div>
  );
}
