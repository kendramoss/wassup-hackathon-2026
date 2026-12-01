"use client";

// Grey outlines shaped like the content that is loading (#931; canvas mock
// "#931 · skeletons"), so nothing jumps when it arrives. The labels stay
// real; only the values are grey. They pulse only when reduced motion is
// off, and after 10 s say the service may be busy.
import { useEffect, useState } from "react";
import { cx } from "./ui";

const block = "block bg-[#dfe7f2] motion-safe:animate-pulse";

function useSlow(ms = 10_000) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setSlow(true), ms);
    return () => clearTimeout(t);
  }, [ms]);
  return slow;
}

function Status({ label }: { label: string }) {
  const slow = useSlow();
  return (
    <p role="status" className={cx("text-[13px] text-dim", slow ? "mt-4" : "sr-only")}>
      {slow ? "Still loading. The service may be busy." : label}
    </p>
  );
}

// The demo cards on /cases: same grid as the real list.
export function CasesSkeleton() {
  // The same rounded cards as the examples (cases.css): name, line under it,
  // country, status, past decision, plan (30 Nov: no sharp blueprint boxes).
  const widths = ["58%", "46%", "64%", "52%", "60%", "44%", "56%", "50%"];
  const bar = cx(block, "rounded-[6px]");
  return (
    <section className="cs-sec" aria-busy="true" aria-label="Examples, loading">
      <span className={cx(bar, "h-3 w-72")} />
      <div className="cs-grid" aria-hidden="true">
        {/* The first example is the wide "full story" card (1 Dec), so the
            grid keeps its shape when the cards arrive: it plus six fill two rows. */}
        <CardSkeleton wide />
        {widths.slice(0, 6).map((w, i) => (
          <CardSkeleton key={i} width={w} />
        ))}
      </div>
      <Status label="Loading examples…" />
    </section>
  );
}

// A case page (origin and the other tabs) while the case loads.
export function CaseSkeleton() {
  return (
    <div className="flex max-w-[1020px] flex-col gap-5" aria-busy="true" aria-label="The check, loading">
      <div className="flex flex-col gap-4 border border-edge bg-sheet p-6 shadow-btn" aria-hidden="true">
        <span className="text-[12px] text-dim">Likely origin</span>
        <span className="block h-11 w-60 shadow-[inset_0_0_0_2px_#dfe7f2]" />
        <span className="flex items-center gap-3">
          <span className={cx(block, "h-3 w-36")} />
          <span className={cx(block, "h-3 w-20")} />
        </span>
        <span className="flex flex-col gap-2.5 border-t border-line pt-3">
          <span className={cx(block, "h-2.5 w-full")} />
          <span className={cx(block, "h-2.5 w-[92%]")} />
          <span className={cx(block, "h-2.5 w-[70%]")} />
        </span>
      </div>
      <div className="flex flex-col gap-3 border border-edge bg-sheet px-6 py-5 shadow-btn" aria-hidden="true">
        <span className="text-[12px] text-dim">Past decisions used</span>
        {["80%", "64%", "72%"].map((w) => (
          <span key={w} className="grid grid-cols-[90px_1fr_60px] items-center gap-3">
            <span className={cx(block, "h-3")} />
            <span className={cx(block, "h-3")} style={{ width: w }} />
            <span className={cx(block, "h-3")} />
          </span>
        ))}
      </div>
      <Status label="Loading the check…" />
    </div>
  );
}

// One example card while its data loads (1 Dec), about as tall as the
// finished card (320 px, the wide one 340) so the grid does not grow. The card shows only when
// everything it needs has arrived, then fades in (cases.css).
export function CardSkeleton({ width = "56%", wide = false }: { width?: string; wide?: boolean }) {
  const bar = cx(block, "rounded-[6px]");
  if (wide) return <WideCardSkeleton />;
  return (
    <div className="cs-card cs-skel" style={{ minHeight: 320 }} aria-hidden="true">
      <span className="flex flex-col gap-2">
        <span className={cx(bar, "h-4")} style={{ width }} />
        <span className={cx(bar, "h-3 w-3/4")} />
      </span>
      <span className="flex items-center gap-2.5">
        <span className={cx(bar, "h-5 w-7")} />
        <span className={cx(bar, "h-7 w-28")} />
      </span>
      <span className={cx(block, "h-[26px] w-36 rounded-full")} />
      <span className={cx(bar, "h-3 w-4/5")} />
      <span className="mt-auto border-t border-[rgba(19,33,58,0.08)] pt-3">
        <span className={cx(bar, "h-3 w-1/2")} />
      </span>
    </div>
  );
}

// The wide "full story" card while it loads, in its own shape: name and chip,
// the two Customs decisions side by side, a line, two chips, the plan and its
// button (cases-home.tsx, canvas 01).
function WideCardSkeleton() {
  const bar = cx(block, "rounded-[6px]");
  const pill = cx(block, "h-[26px] rounded-full");
  return (
    <div className="cs-card cs-skel cs-feature" style={{ minHeight: 340 }} aria-hidden="true">
      <span className="flex items-start justify-between gap-2">
        <span className="flex flex-col gap-2" style={{ width: "50%" }}>
          <span className={cx(bar, "h-4 w-2/5")} />
          <span className={cx(bar, "h-3 w-3/5")} />
        </span>
        <span className={cx(pill, "w-24")} />
      </span>
      <span className="flex items-center gap-5">
        <span className={cx(bar, "h-3 w-14")} />
        <span className="flex items-center gap-2">
          <span className={cx(bar, "h-5 w-7")} />
          <span className={cx(bar, "h-8 w-28")} />
        </span>
        <span className={cx(bar, "h-3 w-4")} />
        <span className="flex items-center gap-2">
          <span className={cx(bar, "h-5 w-7")} />
          <span className={cx(bar, "h-8 w-32")} />
        </span>
      </span>
      <span className="flex flex-col gap-2">
        <span className={cx(bar, "h-3 w-11/12")} />
        <span className={cx(bar, "h-3 w-2/5")} />
      </span>
      <span className="flex gap-2">
        <span className={cx(pill, "w-48")} />
        <span className={cx(pill, "w-44")} />
      </span>
      <span className="mt-auto flex items-center justify-between gap-3 border-t border-[rgba(19,33,58,0.08)] pt-3">
        <span className={cx(bar, "h-3 w-3/5")} />
        <span className={cx(block, "h-10 w-40 rounded-[8px]")} />
      </span>
    </div>
  );
}
