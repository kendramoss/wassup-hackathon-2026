"use client";

import Link from "next/link";
import { useId, useRef, useState } from "react";
import { ApiError, api, type BatchResponse } from "@/lib/api/client";
import { originConf, originConfCaption, seconds } from "@/lib/format";
import { marketOf } from "@/lib/market";
import { MARKET_CODES, csvNumber, csvText, fileKind, fileProblem as checkFileProblem, inspectCsv, inspectXlsxRows, marketProblems, serverUnreadable, type Preview } from "@/lib/triage-csv";
import { xlsxRows } from "@/lib/xlsx-rows";
import { Elapsed, ErrorBox, Main } from "../chrome";
import { Button, Chip, Country, ScrollX, StatusChip, cx } from "../ui";
import { VIEWER_REASON, canCreate } from "@/lib/roles";
import { useWorkspaceRole } from "@/lib/use-role";
import { useSignedIn } from "../sign-in";

// Portfolio triage (DESIGN.md, backend D47, locked 16 Oct, option 1 of
// c-batch.html; frames p-batch-upload, p-batch-running, p-batch).

type Row = BatchResponse["rows"][number];

const MAX = 20;
const OUT = /^out of scope:\s*/i;

// What to do next first: more facts, expert review, out of scope, then auto;
// failures last, in red.
function rank(r: Row): number {
  if (r.error) return 4;
  if (r.out_of_scope) return 2;
  return { needs_info: 0, needs_review: 1, auto: 3 }[r.triage_route ?? "needs_review"] ?? 1;
}

// Model cost per product is cents, so three decimals: "$0.021".
const usd = (n: number | null | undefined) => (n == null ? "—" : `$${n.toFixed(3)}`);

export function TriagePage() {
  const noCreate = !canCreate(useWorkspaceRole());
  // Signed out: say so before the upload, as Check a product does (#1285).
  const signedIn = useSignedIn();
  const inputId = useId();
  const [file, setFile] = useState<File | null>(null);
  const [rows, setRows] = useState<Preview | null>(null);
  const [drag, setDrag] = useState(false);
  const [since, setSince] = useState<number | null>(null);
  const [result, setResult] = useState<BatchResponse | null>(null);
  const [error, setError] = useState<unknown>(null);
  // A file that cannot be checked, in plain words (#1206).
  const [fileProblem, setFileProblem] = useState<string | null>(null);
  const abort = useRef<AbortController | null>(null);
  const picked = useRef(0);
  const [asFile, setAsFile] = useState(false);

  const pick = async (f: File) => {
    const mine = ++picked.current;
    setError(null);
    setResult(null);
    setFile(f);
    setRows(null);
    setFileProblem(null);
    setAsFile(false);
    const kind = fileKind(f);
    let found: { rows: Preview } | { error: string };
    try {
      if (!kind) found = { error: checkFileProblem(f) ?? "Save your product list as .csv or .xlsx" };
      else if (kind === "xlsx") {
        try {
          found = inspectXlsxRows(await xlsxRows(new Uint8Array(await f.arrayBuffer())));
        } catch (e) {
          found = { error: e instanceof Error ? e.message : "We could not read this Excel file" };
        }
      } else found = inspectCsv(await f.text());
    } catch {
      found = { error: "We could not read this file. Pick it again, or save it as .csv or .xlsx" };
    }
    if (mine !== picked.current) return;
    setAsFile(kind === "xlsx");
    if ("error" in found) setFileProblem(found.error);
    else setRows(found.rows);
  };

  const loadSample = async () => {
    const mine = ++picked.current;
    try {
      const r = await fetch("/samples/portfolio_sample.csv");
      if (!r.ok) throw new Error("We could not load the sample. Try again or choose your own file");
      const blob = await r.blob();
      if (mine !== picked.current) return;
      await pick(new File([blob], "portfolio_sample.csv", { type: "text/csv" }));
    } catch (e) {
      if (mine === picked.current) setError(e);
    }
  };

  const run = async () => {
    if (!file || !rows || fileProblem || rows.length === 0 || rows.length > MAX || marketProblems(rows).length > 0 || noCreate) return;
    setError(null);
    setSince(Date.now());
    abort.current = new AbortController();
    try {
      // A CSV is already parsed for the preview. Send those rows, including
      // one with empty facts, so that row comes back failed. The file upload
      // drops empty facts rows. Excel is previewed but still goes as a file.
      const result = rows && !asFile
        ? await api.batchItems(
            rows.map((r) => ({ name: r.name, facts: r.facts, ...(r.date ? { date: r.date } : {}), ...(r.market ? { jurisdiction: r.market } : {}) })),
            abort.current.signal,
          )
        : await api.batch(file, abort.current.signal);
      setResult(result);
    } catch (e) {
      if (e instanceof DOMException && e.name === "AbortError") return;
      const unreadable = asFile && e instanceof ApiError ? serverUnreadable(e) : null;
      if (e instanceof ApiError && unreadable) {
        setError(new ApiError(unreadable, e.status, e.code, e.retryable, e.retryAfter));
        return;
      }
      setError(e);
    } finally {
      setSince(null);
    }
  };

  const reset = () => {
    picked.current++;
    setAsFile(false);
    setFileProblem(null);
    setFile(null);
    setRows(null);
    setResult(null);
    setError(null);
  };

  const tooMany = rows !== null && rows.length > MAX;
  // A market the server does not know is flagged here, by row (#1207).
  const badMarket = rows ? marketProblems(rows) : [];

  return (
    <Main>
      <Link href="/examples" className="text-[13px] text-ok hover:underline max-sm:inline-flex max-sm:min-h-11 max-sm:items-center">
        ← Examples
      </Link>
      <h1 className="mt-3 text-[40px] font-medium leading-tight tracking-[-0.03em]">Check many products at once</h1>

      {result ? (
        <Results file={file} result={result} onAgain={reset} />
      ) : since !== null ? (
        <Running count={rows?.length} since={since} onCancel={() => abort.current?.abort()} />
      ) : (
        <>
          <p className="read mt-2 max-w-[70ch] text-lg text-body">
            Up to {MAX} products. Each one becomes a check with its likely country.
          </p>
          {signedIn === false && (
            <p role="note" className="mt-4 max-w-[70ch] border border-line bg-sheet px-4 py-3 text-[15px] text-body">
              Sign in with Google to check these products. The button is at the top right. You can choose your file first.
            </p>
          )}

          {file && (
            <section className="mt-8 border border-edge bg-sheet shadow-[4px_4px_0_var(--shadow)]" aria-label="File to check">
              <header className="flex flex-wrap items-center gap-3 border-b border-line bg-paper px-4 py-2.5 text-[13px]">
                <b className="font-medium">{file.name}</b>
                {rows && <span className="text-dim">{rows.length} products</span>}
                <label htmlFor={inputId} className="ml-auto cursor-pointer text-ok hover:underline">
                  Choose another file
                </label>
              </header>
              {fileProblem ? (
                <p role="alert" className="duo px-4 py-3 text-[13px] text-fail">{fileProblem}</p>
              ) : rows ? (
                <ol>
                  {rows.slice(0, MAX + 5).map((r, i) => (
                    <li key={i} className="grid grid-cols-[2rem_minmax(0,14rem)_minmax(0,1fr)] gap-3 border-b border-line px-4 py-2.5 text-[13px] last:border-b-0">
                      <span className="text-dim">{r.row}</span>
                      <span className="min-w-0">
                        <b className={cx("block truncate font-medium", !r.name && "text-dim")}>{r.name || "no name"}</b>
                        <span className={cx("block break-words", r.marketError ? "text-fail" : "text-dim")}>
                          {r.marketError ? `Market: ${r.market}` : <>Market: {marketOf(r.market).name}</>}
                        </span>
                      </span>
                      <span className={cx("duo truncate", r.facts ? "text-dim" : "text-fail")}>{r.facts.split("\n")[0] || "no facts: this row will fail"}</span>
                    </li>
                  ))}
                </ol>
              ) : (
                <p className="duo px-4 py-3 text-[13px] text-dim">Reading the file…</p>
              )}
            </section>
          )}

          {file && !fileProblem && (
            <div className="mt-5 flex flex-wrap items-center gap-4">
              <Button onClick={run} disabled={tooMany || !rows || rows.length === 0 || !!fileProblem || badMarket.length > 0 || noCreate} title={noCreate ? VIEWER_REASON : undefined}>
                Check {rows ? `${rows.length} product${rows.length === 1 ? "" : "s"}` : "the file"}
              </Button>
              <span className="duo text-[13px] text-dim">
                {tooMany
                  ? `This file has ${rows!.length} products; the limit is ${MAX}. Split it and check each part.`
                  : "About 1 to 2 minutes and $0.07 for five products · each becomes a check"}
              </span>
            </div>
          )}
          {badMarket.length > 0 && (
            <p role="alert" className="mt-5 border border-fail/40 bg-fail-wash px-4 py-3 text-[14px] text-fail">
              {badMarket
                .slice(0, 3)
                .map((r) => `Row ${r.row}: ${r.message}`)
                .join(" ")}{" "}
              Write a country name (Canada, Japan) or one of these codes: {MARKET_CODES.join(", ")}. Leave it empty for the United States.
            </p>
          )}
          {error ? (
            <div className="mt-5">
              <ErrorBox error={error} onRetry={run} />
            </div>
          ) : null}

          {/* Same upload pattern as the Step 1 BOM import (#157). */}
          <label
            htmlFor={inputId}
            onDragOver={(e) => {
              e.preventDefault();
              setDrag(true);
            }}
            onDragLeave={(e) => {
              // Moving over a child fires dragleave on the label too.
              if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDrag(false);
            }}
            onDrop={(e) => {
              e.preventDefault();
              setDrag(false);
              const f = e.dataTransfer.files[0];
              if (f) pick(f);
            }}
            className={cx(
              "group mt-8 flex cursor-pointer flex-col items-center gap-3 rounded-2xl border-2 px-6 py-10 text-center transition-colors has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-ink",
              drag ? "border-solid border-ok bg-ok-wash" : "border-dashed border-edge bg-sheet hover:border-dim",
            )}
          >
            <span aria-hidden="true" className={cx("grid size-12 place-items-center rounded-xl border bg-paper transition-transform", drag ? "-translate-y-1 border-ok text-ok" : "border-line text-ink group-hover:-translate-y-0.5")}>
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="square">
                <path d="M12 15V4M7.5 8.5 12 4l4.5 4.5" />
                <path d="M4 14v6h16v-6" />
              </svg>
            </span>
            <span className="text-[15px] font-medium text-ink">{drag ? "Release to check them" : file ? "Drop another product list" : "Drop your product list here"}</span>
            <span className="text-sm text-dim">CSV or Excel · one row per product</span>
            <span className="inline-flex min-h-10 items-center justify-center rounded-lg bg-ink px-5 py-2 text-sm font-medium text-paper group-hover:bg-body">
              Browse files
            </span>
            <input id={inputId} type="file" accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" className="sr-only" onChange={(e) => e.target.files?.[0] && pick(e.target.files[0])} />
          </label>
          <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
            {!file ? (
              <button type="button" onClick={loadSample} className="inline-flex min-h-6 items-center text-ok hover:underline max-sm:min-h-11">
                Try the sample (5 products)
              </button>
            ) : null}
            {!file ? <span aria-hidden="true" className="text-dim">·</span> : null}
            <a className="inline-flex min-h-6 items-center gap-1.5 text-ok hover:underline max-sm:min-h-11" href="/samples/portfolio-template.csv" download>
              <svg aria-hidden="true" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="square">
                <path d="M12 4v11M7.5 10.5 12 15l4.5-4.5" />
                <path d="M4 14v6h16v-6" />
              </svg>
              Download the template
            </a>
            <span className="text-dim">· about 1 to 2 minutes and $0.07 for 5 products</span>
          </div>

          <details className="group mt-6">
          <summary className="mb-2 flex min-h-6 max-sm:min-h-11 cursor-pointer list-none items-center gap-2 [&::-webkit-details-marker]:hidden">
            <span aria-hidden="true" className="inline-block w-3 text-dim transition-transform group-open:rotate-90">
              ▸
            </span>
            <h2 className="text-[15px] font-medium">Column format</h2>
            <span className="text-sm text-dim">· the columns we read</span>
          </summary>
          <table className="w-full max-w-[760px] border-collapse border border-line bg-sheet text-left text-[13px]">
            <thead>
              <tr className="border-b border-line bg-wash text-[11px] uppercase tracking-[.06em] text-dim">
                <th scope="col" className="px-3 py-2 font-medium">Field</th>
                <th scope="col" className="px-3 py-2 font-medium">Status</th>
                <th scope="col" className="px-3 py-2 font-medium">What it holds</th>
              </tr>
            </thead>
            <tbody>
              {(
                [
                  ["name", true, "What you call the product"],
                  ["facts", true, "Where parts are made and what happens where, as you would tell CBP"],
                  ["date", false, "Check date (YYYY-MM-DD); defaults to today"],
                  ["market", false, "us, eu, uk, ca, jp, kr, au or mx; country names work too. Empty means United States"],
                ] as const
              ).map(([c, req, what]) => (
                <tr key={c} className="border-b border-line last:border-b-0">
                  <th scope="row" className="px-3 py-2 font-medium">
                    <code>{c}</code>
                  </th>
                  <td className="px-3 py-2">
                    <span className={cx("inline-flex rounded-[2px] border px-2 py-0.5 text-[11px] font-medium", req ? "border-ink bg-ink text-paper" : "border-line bg-paper text-dim")}>{req ? "Required" : "Optional"}</span>
                  </td>
                  <td className="duo px-3 py-2 text-body">{what}</td>
                </tr>
              ))}
            </tbody>
          </table>
          </details>
        </>
      )}
    </Main>
  );
}

function Running({ count, since, onCancel }: { count?: number; since: number; onCancel: () => void }) {
  return (
    <section className="mt-8 border border-edge bg-sheet px-6 py-6 shadow-[4px_4px_0_var(--shadow)]" aria-live="polite">
      <p className="eyebrow">Checking{count ? ` ${count} products` : ""}</p>
      <p className="mt-2 text-[44px] leading-none tracking-[-0.05em]">
        {/* #548: this section is a live region; hide the ticking counter so
            screen readers announce the status once, not a new second each time. */}
        <span aria-hidden="true">
          <Elapsed since={since} />
        </span>
      </p>
      <div className="relative mt-5 h-1 overflow-hidden bg-wash" role="progressbar" aria-label="Checking">
        <i className="absolute inset-y-0 w-1/3 animate-[slide_1.6s_ease-in-out_infinite] bg-ok" />
      </div>
      <p className="duo mt-3 text-[13px] text-dim">Each product gets its likely country and is saved as a check. Usually 1 to 2 minutes for five. Results show when all are done.</p>
      <Button variant="ghost" className="mt-4" onClick={onCancel}>
        Stop waiting
      </Button>
      <p className="duo mt-2 text-xs text-dim">Checks already started still finish and are saved in My products.</p>
    </section>
  );
}

function Results({ file, result, onAgain }: { file: File | null; result: BatchResponse; onAgain: () => void }) {
  const s = result.summary ?? {};
  const rows = [...(result.rows ?? [])].sort((a, b) => rank(a) - rank(b));
  const total = s.total ?? rows.length;
  const failed = s.failed ?? 0;
  const auto = s.auto ?? 0;
  const out = s.out_of_scope ?? 0;
  const look = total - auto - failed;
  const split = [
    { n: auto, label: "sure", cls: "bg-ok" },
    { n: s.needs_info ?? 0, label: "needs more facts", cls: "bg-ask" },
    { n: (s.needs_review ?? 0) - out, label: "a broker should check", cls: "bg-ask-line" },
    { n: out, label: "not covered", cls: "bg-dim" },
    { n: failed, label: "failed", cls: "bg-fail" },
  ].filter((x) => x.n > 0);

  const download = () => {
    // The first confidence column is the model's own number, not the
    // calibrated one; name it so a spreadsheet cannot read it as calibrated
    // (issue #492, D265).
    const head: [keyof Row, string][] = [
      ["name", "name"],
      ["case_id", "case_id"],
      ["predicted_origin", "predicted_origin"],
      ["confidence", "stated_confidence"],
      ["calibrated_confidence", "calibrated_confidence"],
      ["calibration", "calibration"],
      ["triage_route", "triage_route"],
      ["out_of_scope", "out_of_scope"],
      ["reason", "reason"],
      ["cost_usd", "cost_usd"],
      ["error", "error"],
    ];
    const numeric = new Set<keyof Row>(["confidence", "calibrated_confidence", "cost_usd"]);
    const lines = [head.map(([, label]) => label).join(","), ...rows.map((r) => head.map(([k]) => (numeric.has(k) ? csvNumber : csvText)(r[k])).join(","))];
    const url = URL.createObjectURL(new Blob([lines.join("\n") + "\n"], { type: "text/csv" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `triage-${(file?.name ?? "portfolio").replace(/\.\w+$/, "")}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <>
      <p className="mt-1 text-[13px] text-dim">
        {file?.name ? `${file.name} · ` : ""}
        {total} products
      </p>
      <section className="mt-6 grid gap-6 border border-edge bg-sheet px-6 py-5 shadow-[4px_4px_0_var(--shadow)] lg:grid-cols-[minmax(0,1fr)_260px]">
        <div>
          <dl className="flex flex-wrap gap-x-10 gap-y-3">
            {[
              [total, "products"],
              [auto, "sure"],
              [look, "need a look"],
              [failed, "failed"],
            ].map(([n, l]) => (
              <div key={l}>
                <dd className={cx("text-[40px] leading-none tracking-[-0.05em]", l === "failed" && Number(n) > 0 && "text-fail")}>{n}</dd>
                <dt className="mt-1 text-xs text-dim">{l}</dt>
              </div>
            ))}
          </dl>
          <div className="mt-5 flex h-2 w-full overflow-hidden bg-wash" aria-hidden="true">
            {split.map((x) => (
              <i key={x.label} className={x.cls} style={{ width: `${(x.n / Math.max(total, 1)) * 100}%` }} />
            ))}
          </div>
          <p className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-dim">
            {split.map((x) => (
              <span key={x.label} className="inline-flex items-center gap-1.5">
                <i className={cx("inline-block size-2", x.cls)} aria-hidden="true" />
                {x.label} {x.n}
              </span>
            ))}
          </p>
        </div>
        <div className="border-t border-dashed border-guide pt-4 text-[13px] lg:border-l lg:border-t-0 lg:pl-6 lg:pt-0">
          <p className="duo">In our test on 377 past rulings, UndeLabs was sure of 79.6% of them.</p>
          <p className="duo mt-1 text-xs text-dim">Your own list can land far from that.</p>
          <p className="mt-3 text-xs text-dim">
            {usd(s.cost_usd)} · {s.latency_ms != null ? seconds(s.latency_ms) : "—"}
          </p>
        </div>
      </section>

      <section className="mt-10" aria-labelledby="look-h">
        <h2 id="look-h" className="eyebrow mb-3">
          Needs a look first <span className="normal-case tracking-normal text-dim">· sorted by what to do next</span>
        </h2>
        <ScrollX label="Triage results">
          <table className="w-full min-w-[760px] border-collapse border border-edge bg-sheet text-[13px] shadow-[4px_4px_0_var(--shadow)]">
            <thead>
              <tr>
                {["Product", "Likely origin", "Status", "Cost", ""].map((h, i) => (
                  <th key={i} scope="col" className="border-b border-line bg-paper px-3.5 py-2.5 text-left text-[11px] font-medium uppercase tracking-[0.08em] text-dim">
                    {h || <span className="sr-only">Open</span>}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((r, i) => (
                <tr key={r.case_id ?? i} className={cx("border-b border-line align-top", r.error && "bg-fail-wash")}>
                  <td className="px-3.5 py-3">
                    <b className="font-medium">{r.name}</b>
                    <p className={cx("duo mt-0.5 text-xs", r.error ? "text-fail" : "text-dim")}>{r.error ?? r.reason?.replace(OUT, "")}</p>
                  </td>
                  <td className="whitespace-nowrap px-3.5 py-3">
                    {r.predicted_origin ? (
                      <>
                        <Country name={r.predicted_origin} /> <span className="text-dim">{originConfCaption(originConf(r))}</span>
                      </>
                    ) : (
                      "—"
                    )}
                  </td>
                  <td className="px-3.5 py-3">{r.error ? <Chip tone="fail">Failed</Chip> : r.out_of_scope ? <Chip>Not covered</Chip> : <StatusChip route={r.triage_route} />}</td>
                  <td className="px-3.5 py-3 text-dim">{r.cost_usd != null ? usd(r.cost_usd) : "—"}</td>
                  <td className="whitespace-nowrap px-3.5 py-3 text-right">
                    {r.case_id && (
                      <Link href={`/cases/${encodeURIComponent(r.case_id)}/origin`} className="text-ok hover:underline">
                        Open check →
                      </Link>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      </section>

      <div className="mt-6 flex flex-wrap items-center gap-3">
        <Button onClick={download}>Download results (CSV)</Button>
        <Button variant="ghost" onClick={onAgain}>
          Check another file
        </Button>
        <span className="text-[13px] text-dim">
          All {total - failed} are saved on{" "}
          <Link href="/cases" className="text-ok underline underline-offset-2">
            My products
          </Link>
        </span>
      </div>
    </>
  );
}
