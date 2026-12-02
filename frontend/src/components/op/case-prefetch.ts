"use client";

// Loads the other steps of a check while the visitor reads the one on screen
// (4 Dec): their pages, and the broker draft, so a step switch shows at once.
// The case itself is kept by useCase. Nothing here writes: a draft preview
// only reads (the server records an export only on Download or Print).
import { api, type CaseResponse, type ExportResponse } from "@/lib/api/client";
import { forget, load } from "@/lib/page-cache";
import { moveKey } from "./plan-bits";

export const STEP_PATHS = ["product", "origin", "plan", "draft", "scenarios"] as const;

type Pick = { move_key?: string; target?: string };
export type DraftFormat = "markdown" | "cfr177";

const draftKey = (id: string, version: string, pick: Pick, format: DraftFormat) => `draft:${id}:${version}:${pick.move_key ?? ""}:${pick.target ?? ""}:${format}`;

/** The draft preview for a case and move, shared by the Draft step and the prefetch. */
export function previewDraft(id: string, version: string, pick: Pick, format: DraftFormat): Promise<ExportResponse> {
  return load(draftKey(id, version, pick, format), () => api.exportDraft(id, { ...pick, preview: true, ...(format === "cfr177" ? { format } : {}) }));
}

/** Forget a case's kept drafts, so Try again asks the server. */
export function forgetDrafts(id: string) {
  forget(`draft:${id}:`);
}

/** The move the Draft step opens with when the link names none. */
export function defaultDraftPick(c: CaseResponse): Pick {
  const shown = c.plan?.plans?.find((p) => p.shown && (p.move?.length ?? 0) > 0);
  return shown ? { move_key: moveKey(shown) } : {};
}

/** Warm the other steps of a loaded case. Errors are left for the step itself. */
export function prefetchSteps(c: CaseResponse, prefetchRoute: (href: string) => void) {
  if (!c.id) return;
  const enc = encodeURIComponent(c.id);
  for (const p of STEP_PATHS) prefetchRoute(`/cases/${enc}/${p}`);
  const version = c.updated_at ?? "";
  const pick = defaultDraftPick(c);
  previewDraft(c.id, version, pick, "markdown").catch(() => {});
  previewDraft(c.id, version, pick, "cfr177").catch(() => {});
}
