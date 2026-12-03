"use client";

// A parts list file dropped beside the business check form: the same
// authenticated source upload and draft as the full form (POST /v1/sources,
// then its extract), so a CSV, Excel file or PDF fills in the product the way
// the technical page does. Photos need the review table, so they point to
// the full form.
import Link from "next/link";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { ApiError, unavailableMessage, type ImportResponse } from "@/lib/api/client";
import { routeFor, isImage, isSpreadsheet } from "@/lib/media-upload";

const isPdf = (f: { name: string; type: string }) => f.type === "application/pdf" || /\.pdf$/i.test(f.name);
import { draftFromFiles } from "@/lib/source-upload";
import { isSigninRequired } from "@/lib/roles";

const SAMPLES = [
  { file: "heatgun-bom.csv", type: "text/csv", label: "CSV" },
  {
    file: "heatgun-bom.xlsx",
    type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    label: "Excel",
  },
  { file: "heatgun-bom.pdf", type: "application/pdf", label: "PDF" },
];

// #1316: the demo *-money.csv files hold imports a year, duty rates and group
// costs per plant, not parts. No upload box reads that layout, so say what the
// file is and where its numbers go instead of "No parts were found".
export const MONEY_FILE =
  "This is a money file, not a parts list. Upload the matching parts list instead (for example hair-dryer.csv for hair-dryer-money.csv): it already carries the first plant's money. Duty rates come from the HTS code; type the second plant's group costs in Money inputs.";
const MONEY_WORDS = /duty|tariff|imports?\s*(a|per)\s*year|annual\s*import|cost\s*(per|of each)\s*group/i;
export async function looksLikeMoneyFile(f: File): Promise<boolean> {
  if (/money/i.test(f.name)) return true;
  if (!/\.csv$/i.test(f.name) && f.type !== "text/csv") return false;
  try {
    return MONEY_WORDS.test(await f.slice(0, 4096).text());
  } catch {
    return false;
  }
}

const plainError = (e: unknown) => {
  if (isSigninRequired(e)) return "Sign in to use a parts list file.";
  const busy = unavailableMessage(e);
  if (busy) return `This file did not import. ${busy}`;
  const m = e instanceof ApiError || e instanceof Error ? e.message : "";
  // #1262: a sheet with no country column is refused at once.
  if (/country:missing/.test(m)) return "This file has no country column. Add a column named Country, or type the parts below.";
  return m
    ? `This file did not import: ${m.replace(/\.$/, "")}.`
    : "This file did not import. Try again, or use the full form.";
};

export function BomDrop({
  id: sectionId,
  name,
  disabled,
  onImported,
  onBusy,
}: {
  id?: string;
  name: string;
  disabled?: boolean;
  onImported: (r: ImportResponse, file: string) => void;
  // Told while a file is being read, so the form can be locked (4 Dec).
  onBusy?: (busy: boolean) => void;
}) {
  const id = useId();
  const [drag, setDrag] = useState(false);
  const [busy, setBusy] = useState(false);
  const onBusyRef = useRef(onBusy);
  useEffect(() => {
    onBusyRef.current = onBusy;
  });
  useEffect(() => onBusyRef.current?.(busy), [busy]);
  useEffect(() => () => onBusyRef.current?.(false), []);
  const [problem, setProblem] = useState<ReactNode>(null);
  // Only the newest file fills the form (as in the full form, #346).
  const latest = useRef(0);
  const inflight = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      latest.current++;
      inflight.current?.abort();
    },
    [],
  );

  const upload = async (picked: File[]) => {
    if (picked.some((file) => file.size === 0)) {
      setProblem("This file is empty.");
      return;
    }
    if (picked.some((f) => !isSpreadsheet(f) && !isImage(f) && !isPdf(f))) {
      setProblem("This box takes CSV, Excel (.xlsx) or PDF files. Save older or macro-enabled Excel files as .xlsx.");
      return;
    }
    const routed = routeFor(picked);
    if ("error" in routed) {
      setProblem(routed.error);
      return;
    }
    if (picked.some(isImage)) {
      setProblem(
        <>
          Photos are read by AI and need a review table.{" "}
          <Link href="/cases/new?via=business" className="biz-link">
            Upload them in the full form
          </Link>
          .
        </>,
      );
      return;
    }
    const mine = ++latest.current;
    const isLatest = () => latest.current === mine;
    inflight.current?.abort();
    const ctl = new AbortController();
    inflight.current = ctl;
    setBusy(true);
    setProblem(null);
    try {
      const draft = await draftFromFiles(picked, { name: name.trim(), signal: ctl.signal });
      const parts = draft.product.components ?? [];
      if (!parts.length && (await Promise.all(picked.map(looksLikeMoneyFile))).some(Boolean)) {
        if (isLatest()) setProblem(MONEY_FILE);
        return;
      }
      if (!parts.length) throw new Error("No parts were found. Add name and country columns, or use the full form to review the file.");
      if (parts.length > 40) throw new Error(`This file has ${parts.length} parts; this form accepts at most 40. Use the full form to review all parts.`);
      if (parts.some((p) => !p.name?.trim() || !p.made_in?.trim())) throw new Error("Add a name and country for each part, then upload again, or review the file in the full form.");
      const r: ImportResponse = {
        product: draft.product,
        family: draft.family ?? draft.product.family ?? "",
        warnings: draft.warnings ?? [],
        source_id: draft.source_id,
        expires_at: draft.expires_at,
        economics: draft.economics,
        economics_sources: draft.economics_sources as ImportResponse["economics_sources"],
        name_source: draft.name_source,
        family_source: draft.family_source === "default" ? undefined : draft.family_source,
      };
      if (isLatest()) onImported(r, picked[0].name);
    } catch (e) {
      if (!isLatest()) return;
      setProblem(plainError(e));
    } finally {
      if (isLatest()) {
        setBusy(false);
        inflight.current = null;
      }
    }
  };

  // A PDF can take one to two minutes to read (#1251): Cancel stops waiting
  // for it, and the form keeps what it had (#1268).
  const cancel = () => {
    latest.current++;
    inflight.current?.abort();
    inflight.current = null;
    setBusy(false);
    setProblem("Stopped reading the file. Nothing in the form changed.");
  };

  const pick = (list: FileList | null | undefined) => {
    const picked = Array.from(list ?? []);
    if (picked.length && !disabled) void upload(picked);
  };

  const sample = async (file: string, type: string) => {
    try {
      const r = await fetch(`/samples/${file}`);
      if (!r.ok) throw new Error(`the sample did not load (${r.status})`);
      await upload([new File([await r.blob()], file, { type })]);
    } catch (e) {
      setProblem(plainError(e));
    }
  };

  return (
    <section id={sectionId} aria-labelledby={`${id}-h`} className="biz-bom">
      <h2 id={`${id}-h`}>Have a parts list?</h2>
      <label
        htmlFor={`${id}-file`}
        className={drag ? "biz-drop on" : "biz-drop"}
        aria-busy={busy}
        onDragOver={(e) => {
          e.preventDefault();
          setDrag(true);
        }}
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null))
            setDrag(false);
        }}
        onDrop={(e) => {
          e.preventDefault();
          setDrag(false);
          pick(e.dataTransfer.files);
        }}
      >
        {busy ? (
          <span className="biz-drop-spin" aria-hidden="true" />
        ) : (
        <svg
          width="24"
          height="24"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
        >
          <path d="M12 16V4M7 9l5-5 5 5" />
          <path d="M4 16v4h16v-4" />
        </svg>
        )}
        <b>
          {busy
            ? "Reading your file…"
            : drag
              ? "Drop to fill in the form"
              : "Drop your parts list here"}
        </b>
        <span>
          CSV, Excel (.xlsx) or PDF. Include name and country columns, up to 40 parts.
        </span>
        <span className="biz-btn soft">Choose a file</span>
        <input
          id={`${id}-file`}
          type="file"
          className="sr-only"
          disabled={disabled || busy}
          accept=".csv,.xlsx,.pdf,text/csv,application/pdf,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
          onChange={(e) => {
            pick(e.target.files);
            e.target.value = "";
          }}
        />
      </label>
      {busy && (
        <button type="button" className="biz-link plain" onClick={cancel}>
          Cancel
        </button>
      )}
      {problem && (
        <p role="alert" className="biz-problem">
          {problem}
        </p>
      )}
      <p className="biz-help">
        Try the heat gun sample:{" "}
        {SAMPLES.map((x, i) => (
          <span key={x.file}>
            {i > 0 ? " · " : null}
            <button
              type="button"
              className="biz-link plain inline"
              disabled={disabled || busy}
              onClick={() => void sample(x.file, x.type)}
            >
              {x.label}
            </button>
          </span>
        ))}
      </p>
    </section>
  );
}
