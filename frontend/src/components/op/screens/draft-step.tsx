"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect, useId, useMemo, useState } from "react";
import ReactMarkdown from "react-markdown";
import { api, ApiError, type ExportResponse } from "@/lib/api/client";
import { copy } from "@/lib/copy";
import { VIEWER_REASON, caseReadOnly } from "@/lib/roles";
import { recordExport } from "@/lib/record-export";
import { CaseShell, type CaseCtx } from "../case-shell";
import { ErrorBox, Footer, Main, Next } from "../chrome";
import { moveKey, movePhrase } from "../plan-bits";
import { tourHref, useStepLabel, useTour } from "../demo-tour";
import { ReviewNotes, fillIn, letterComponents } from "../letter";
import { ReviewNote } from "../review-note";
import { BrokerReviews } from "../broker-reviews";
import { BrokerPreview } from "../broker-preview";
import { Button, Fold, Spinner, cx } from "../ui";
import { draftPick, forgetDrafts, previewDraft } from "../case-prefetch";

export function DraftStep() {
  return <CaseShell tab="draft">{(ctx) => <Draft {...ctx} />}</CaseShell>;
}

// The backend's draft leaves bracketed placeholders for the requester; the
// form fills them in the live letter. Everything else is shown as returned.
const fields = [
  { key: "[REQUESTER NAME]", label: "Requester (company)", hint: "Named in the opening paragraph" },
  { key: "[NAME]", label: "Name (signs the letter)" },
  { key: "[TITLE]", label: "Title" },
  { key: "[COMPANY]", label: "Company" },
  { key: "[ADDRESS]", label: "Address", area: true },
  { key: "[CONTACT]", label: "Email and phone" },
] as const;

type Format = "markdown" | "cfr177";
const formats: { key: Format; label: string }[] = [
  { key: "markdown", label: "Short draft" },
  { key: "cfr177", label: copy.jurisdiction.part177Label },
];

function Draft({ id, c, setCase }: CaseCtx) {
  const stepNo = useStepLabel("draft", "Step 4 of 4");
  const readOnly = caseReadOnly(c);
  const tour = useTour();
  const params = useSearchParams();
  // With a shown plan, the letter defaults to it: the plan is what people
  // came to draft (D180). ?setup=current asks for today's setup instead.
  const current = params.get("setup") === "current";
  const shownPlan = c.plan?.plans?.find((p) => p.shown && (p.move?.length ?? 0) > 0);
  const defaulted = !params.get("move") && !current && shownPlan ? moveKey(shownPlan) : undefined;
  const move = params.get("move") ?? defaulted;
  const target = params.get("target") ?? undefined;
  const [format, setFormat] = useState<Format>("markdown");
  const [drafts, setDrafts] = useState<Partial<Record<Format, ExportResponse>>>({});
  // null until known: the cfr177 format needs EXPORT_CFR177 on the server,
  // and a 400 to its preview means it's off, so the choice stays hidden.
  const [cfr177, setCfr177] = useState<boolean | null>(null);
  // An error belongs to the move it was drafted for: picking another move or
  // the current setup does not show the last one's refusal (#1333).
  const pickKey = `${move ?? ""}|${target ?? ""}`;
  const [failure, setFailure] = useState<{ pick: string; error: unknown } | null>(null);
  const error = failure && failure.pick === pickKey ? failure.error : null;
  const setError = (e: unknown) => setFailure(e == null ? null : { pick: pickKey, error: e });
  const draft = drafts[format] ?? null;
  const [values, setValues] = useState<Record<string, string>>({});
  const [moreFields, setMoreFields] = useState(false);
  const formId = useId();

  const pick = draftPick(c, move, target);
  // A visit only previews; Download and Print record the export (#86).
  const fetchDraft = () => {
    // The same preview the other steps may have loaded already (4 Dec).
    const version = c.updated_at ?? "";
    previewDraft(id, version, pick, "markdown").then((d) => {
      setDrafts((x) => ({ ...x, markdown: d }));
      setCase((d) => (d && d.step !== "export" ? { ...d, step: "export" } : d));
    }, setError);
    previewDraft(id, version, pick, "cfr177").then(
      (d) => {
        setDrafts((x) => ({ ...x, cfr177: d }));
        setCfr177(true);
      },
      () => setCfr177(false),
    );
  };
  const load = () => {
    forgetDrafts(id);
    setError(null);
    setDrafts({});
    setCfr177(null);
    setFormat("markdown");
    fetchDraft();
  };
  // Draft once per move; the case object changes when the step is saved.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => void fetchDraft(), [id, move, target]);

  // The full letter (Part 177) leaves "[FILL IN: what]" blanks: one field
  // each, named by its own hint, in letter order (4 Dec). A bare "[FILL IN]"
  // has no name, so it stays highlighted in the letter.
  const blanks = useMemo(() => (format === "cfr177" ? fillInBlanks(draft?.content ?? "") : []), [format, draft]);

  const text = useMemo(() => {
    let t = draft?.content ?? "";
    for (const f of [...fields, ...blanks]) if (values[f.key]?.trim()) t = t.split(f.key).join(values[f.key].trim());
    return t;
  }, [draft, values, blanks]);

  // The letter is only what would be filed; the reviewer notes come apart
  // from it (draft.notes) and show on screen only, never printed or
  // downloaded (18 Oct). The below-bar note is the amber one.
  const body = text;
  const notes = draft?.notes ?? [];
  const dated = new Date().toLocaleDateString("en-GB", { day: "numeric", month: "long", year: "numeric" });

  // Recording answers with the letter as the case stands now. The letter goes
  // out only if that answer matches the preview on screen (raw content, before
  // the requester's own fields are filled in). Anything else, including a
  // failed recording, shows an error with the server's own message, drops the
  // stale draft and does not download or print it. See lib/record-export.ts.
  const record = async () => {
    // Recording is a write; a read-only case previews only (preview: true).
    if (readOnly) return false;
    const r = await recordExport(() => api.exportDraft(id, { ...pick, format }), draft?.content ?? "");
    if (r.ok) return true;
    setDrafts({});
    if (r.reason === "failed" && r.error) setError(r.error);
    else if (r.reason === "changed") setError(new ApiError("The check changed after this letter was drafted. Draft it again.", 409, "conflict", true));
    else setError(new ApiError("Couldn't confirm this letter is current. Try again.", 0, "internal", true));
    return false;
  };

  const download = async () => {
    if (!(await record())) return;
    const blob = new Blob([text], { type: "text/markdown" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = format === "cfr177" ? `ruling-request-cfr177-${id}.md` : `ruling-request-${id}.md`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  return (
    <>
      <Main className="flex flex-col gap-8">
        {/* Canvas "Every page, proposed" 05 (1 Dec): a plain outcome and the
            two real actions first; the form is two fields; the rest folds. */}
        <div className="no-print flex flex-wrap items-end justify-between gap-6">
          <div className="flex min-w-0 flex-col gap-2.5">
            <p className="eyebrow">{stepNo}</p>
            <h1 className="text-[34px] font-medium leading-tight tracking-[-0.03em] sm:text-[40px]">Your ruling request is ready</h1>
            <p className="read max-w-[760px] text-lg text-body">Fill in who is asking, then send it to your broker or download it.</p>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <Button variant="ghost" onClick={download} disabled={!draft || readOnly} title={readOnly ? VIEWER_REASON : undefined}>
              Download
            </Button>
            {c.pinned ? null : (
              <a href="#send" className="inline-flex min-h-11 items-center rounded-lg bg-ink px-5 text-[15px] font-medium text-paper hover:bg-body">
                Send to your broker →
              </a>
            )}
          </div>
        </div>
        <div className="grid gap-10 lg:grid-cols-[400px_minmax(0,1fr)]">
          <div className="no-print flex flex-col gap-5">
            {cfr177 && (
              <div role="group" aria-label="Format" className="flex w-fit gap-1 rounded-xl bg-wash p-1">
                {formats.map((f) => (
                  <button
                    key={f.key}
                    type="button"
                    aria-pressed={format === f.key}
                    onClick={() => setFormat(f.key)}
                    className={cx("min-h-9 rounded-[9px] px-3.5 text-sm font-medium", format === f.key ? "bg-sheet text-ink shadow-[0_1px_2px_rgba(19,33,58,0.08)]" : "text-dim hover:text-ink")}
                  >
                    {f.key === "cfr177" ? "Full letter (Part 177)" : f.label}
                  </button>
                ))}
              </div>
            )}
            {format === "cfr177" && <p className="duo -mt-2 text-xs text-dim">{copy.jurisdiction.part177Help}</p>}
            {format === "cfr177" ? <p className="duo -mt-3 text-xs text-dim">Each highlighted [FILL IN] is something the check doesn&apos;t know: complete or delete it before filing.</p> : null}
            {format === "cfr177" && blanks.length > 0 && (
              <section className="biz-card flex flex-col gap-3.5 p-6" aria-labelledby={`${formId}-blanks`}>
                <h2 id={`${formId}-blanks`} className="text-base font-semibold">
                  Fill in the blanks
                </h2>
                <form className="flex flex-col gap-3.5" onSubmit={(e) => e.preventDefault()}>
                  {(moreFields ? blanks : blanks.slice(0, FIRST_BLANKS)).map((f) => (
                    <div key={f.key} className="flex flex-col gap-1.5">
                      <label htmlFor={`${formId}${f.key}`} className="text-sm font-medium text-body">
                        {f.label}
                      </label>
                      {f.area ? (
                        <textarea
                          id={`${formId}${f.key}`}
                          className="duo min-h-20 w-full rounded-[10px] border-0 bg-white px-3.5 py-2.5 text-[15px] shadow-[inset_0_0_0_1px_rgba(19,33,58,0.16)]"
                          value={values[f.key] ?? ""}
                          onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
                        />
                      ) : (
                        <input
                          id={`${formId}${f.key}`}
                          className="min-h-11 w-full rounded-[10px] border-0 bg-white px-3.5 text-[15px] shadow-[inset_0_0_0_1px_rgba(19,33,58,0.16)]"
                          value={values[f.key] ?? ""}
                          onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
                        />
                      )}
                    </div>
                  ))}
                </form>
                {!moreFields && blanks.length > FIRST_BLANKS ? (
                  <button type="button" className="inline-flex min-h-11 items-center self-start text-sm text-ok hover:underline" onClick={() => setMoreFields(true)}>
                    Show all {blanks.length} blanks
                  </button>
                ) : null}
                <p className="text-xs text-dim">Fills the letter&apos;s blanks as you type. Nothing is sent.</p>
              </section>
            )}
            {format === "markdown" && (
              <section className="biz-card flex flex-col gap-3.5 p-6" aria-labelledby={`${formId}-who`}>
                <h2 id={`${formId}-who`} className="text-base font-semibold">
                  Who is asking
                </h2>
                <form id={formId} className="flex flex-col gap-3.5" onSubmit={(e) => e.preventDefault()}>
                  {fields.filter((f) => moreFields || f.key === "[REQUESTER NAME]" || f.key === "[NAME]").map((f) => (
                    <div key={f.key} className="flex flex-col gap-1.5">
                      <label htmlFor={`${formId}${f.key}`} className="text-sm font-medium text-body">
                        {f.key === "[REQUESTER NAME]" ? "Company" : f.label}
                      </label>
                      {"area" in f ? (
                        <textarea
                          id={`${formId}${f.key}`}
                          className="duo min-h-20 w-full rounded-[10px] border-0 bg-white px-3.5 py-2.5 text-[15px] shadow-[inset_0_0_0_1px_rgba(19,33,58,0.16)]"
                          value={values[f.key] ?? ""}
                          onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
                        />
                      ) : (
                        <input
                          id={`${formId}${f.key}`}
                          className="min-h-11 w-full rounded-[10px] border-0 bg-white px-3.5 text-[15px] shadow-[inset_0_0_0_1px_rgba(19,33,58,0.16)]"
                          value={values[f.key] ?? ""}
                          onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
                        />
                      )}
                    </div>
                  ))}
                </form>
                {!moreFields ? (
                  <button type="button" className="inline-flex min-h-11 items-center self-start text-sm text-ok hover:underline" onClick={() => setMoreFields(true)}>
                    Add title, address and contact
                  </button>
                ) : null}
                <p className="text-xs text-dim">Fills the letter&apos;s blanks. Nothing is sent.</p>
              </section>
            )}
            {/* A pinned example can't make review links: it previews what the
                broker gets, as a PDF (1 Dec). */}
            {c.pinned && <BrokerPreview draft={draft} letter={body} date={dated} label={defaulted ? "the shown plan" : move ? "the chosen move" : "the current setup"} />}
            <div>
              {shownPlan && (defaulted || current) ? (
                <Fold title={defaulted ? "For today's setup instead of the plan" : "For the shown plan instead of today's setup"} meta="switch">
                  <p className="duo text-[13px] text-body">
                    {defaulted ? (
                      <>
                        This letter asks about the plan: move {movePhrase(shownPlan)}
                        {c.plan?.target ? ` to ${c.plan.target}` : ""}.{" "}
                        <Link href={tourHref(`/cases/${encodeURIComponent(id)}/draft?setup=current`, tour)} className="text-ok underline underline-offset-2">
                          Draft for today&apos;s setup instead →
                        </Link>
                      </>
                    ) : (
                      <Link href={tourHref(`/cases/${encodeURIComponent(id)}/draft`, tour)} className="text-ok underline underline-offset-2">
                        Draft for the shown plan instead →
                      </Link>
                    )}
                  </p>
                </Fold>
              ) : null}
              {!c.pinned ? (
                <Fold id="send" title="Send to your broker" meta="a private review link" open>
                  <BrokerReviews
                    id={id}
                    c={c}
                    setCase={setCase}
                    // The same plan the draft above shows (#1342): a plan_index when
                    // the link names no country, else the move and country.
                    selection={{ move: pick.move_key ?? null, target: pick.target ?? null, plan_index: pick.plan_index ?? null, format }}
                    draftLabel={defaulted ? "the shown plan" : move ? "the chosen move" : "the current setup"}
                    ready={Boolean(draft)}
                  />
                </Fold>
              ) : null}
              {notes.length ? (
                <Fold title="Check every fact before filing" meta="what the draft assumes">
                  <ReviewNotes notes={notes} />
                </Fold>
              ) : null}
            </div>
          </div>
          {/* From lg up the letter scrolls in its own box beside the form (18 Oct). */}
          <div className="letter-scroll min-w-0 lg:sticky lg:top-[150px] lg:max-h-[calc(100vh-170px)] lg:overflow-y-auto lg:pb-6 lg:pr-3">
            {error ? (
              draftRefusal(error) ? (
                <PlanGone id={id} message={draftRefusal(error)!} />
              ) : (
                <ErrorBox error={error} onRetry={load} />
              )
            ) : null}
            {!draft && !error && <Spinner label="Drafting the letter…" />}
            {draft && (
              <article
                className="letter mx-auto max-w-[760px] rounded-xl bg-white px-7 py-10 text-[15px] leading-[1.7] text-ink shadow-[0_8px_24px_rgba(19,33,58,0.08),inset_0_0_0_1px_rgba(19,33,58,0.08)] sm:px-14 sm:py-14"
                style={{ fontFamily: "Georgia, 'Times New Roman', Times, serif" }}
              >
                {/* The 177.2 letter has its own [FILL IN: date] line. */}
                {!/\[FILL IN: date\]/.test(body) && <p className="mb-10 text-right text-[14px] text-dim">{dated}</p>}
                <ReactMarkdown components={letterComponents}>{body.replace(fillIn, (m) => "`" + m + "`")}</ReactMarkdown>
              </article>
            )}
          </div>
        </div>
        {/* The two disclaimer boxes become one footnote (canvas 05). */}
        <div className="no-print border-t border-line pt-3.5">
          <ReviewNote place="draft" />
        </div>
      </Main>
      <Footer>
        <Next>{readOnly ? "You can preview this letter. Printing or downloading records the export, which needs editor access." : "Fill in the requester, then print or download the letter."}</Next>
        <div className="ml-auto flex flex-wrap gap-2.5">
          <Button variant="ghost" onClick={download} disabled={!draft || readOnly} title={readOnly ? VIEWER_REASON : undefined}>
            Download Markdown
          </Button>
          <Button onClick={async () => {
              if (await record()) window.print();
            }} disabled={!draft || readOnly} title={readOnly ? VIEWER_REASON : undefined}>
            Print the letter
          </Button>
        </div>
      </Footer>
    </>
  );
}

// The blanks shown before "Show all": who asks and who signs come first in
// the letter.
const FIRST_BLANKS = 6;

/** Each distinct "[FILL IN: hint]" in a letter, in order, named by its hint. */
export function fillInBlanks(content: string): { key: string; label: string; area: boolean }[] {
  const seen = new Set<string>();
  const out: { key: string; label: string; area: boolean }[] = [];
  for (const m of content.matchAll(/\[FILL IN: ([^\]\n]+)\]/g)) {
    if (seen.has(m[0])) continue;
    seen.add(m[0]);
    const hint = m[1].trim();
    out.push({ key: m[0], label: hint[0].toUpperCase() + hint.slice(1), area: hint.length > 40 });
  }
  return out;
}

// Kept here for existing imports; it lives in ../letter.
export { ReviewNotes };

// The server refuses a draft whose plan is not in the latest search (#1333):
// a fixed code in the message names why. Each gets a plain sentence and a way
// on, not a bare "Invalid input".
const DRAFT_REFUSALS: Record<string, string> = {
  "move_key:not_found": "This plan is not in your latest plan search.",
  "plan_index:invalid": "This plan is not in your latest plan search.",
  "plan:missing": "This case has no plan search yet.",
  "move_key:rejected": "This plan did not pass the check, so it can't be drafted.",
  "target:not_compared": "This country is not in your latest country comparison.",
};

export function draftRefusal(error: unknown): string | null {
  if (!(error instanceof ApiError) || error.code !== "invalid_input") return null;
  for (const [code, text] of Object.entries(DRAFT_REFUSALS)) if (error.message.includes(code)) return text;
  return null;
}

function PlanGone({ id, message }: { id: string; message: string }) {
  const base = `/cases/${encodeURIComponent(id)}`;
  return (
    <div role="status" className="border border-ask-line bg-ask-wash px-4 py-3 text-[13px] text-ask">
      <p className="duo">{message} Pick a plan again in step 3, or draft the letter for your current setup.</p>
      <p className="mt-2 flex flex-wrap gap-x-4 gap-y-1">
        <Link href={`${base}/plan`} className="text-ok underline underline-offset-2">
          Back to step 3
        </Link>
        <Link href={`${base}/draft?setup=current`} className="text-ok underline underline-offset-2">
          Draft for the current setup
        </Link>
      </p>
    </div>
  );
}
