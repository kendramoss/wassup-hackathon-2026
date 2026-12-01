import type { paths } from "./api/schema";

export type StatusBody = paths["/v1/status"]["get"]["responses"]["200"]["content"]["application/json"];
export type Level = "operational" | "degraded" | "unknown";

const LEVELS: readonly string[] = ["operational", "degraded", "unknown"];
const level = (v: unknown): Level => (typeof v === "string" && LEVELS.includes(v) ? (v as Level) : "unknown");

// Reads the /api/v1/status answer for display. Any shape the server does not
// promise, or a level it does not name, shows as unknown rather than as ok.
export function readStatus(raw: unknown): { status: Level; checkedAt: string | null; components: { name: string; status: Level }[] } | null {
  if (!raw || typeof raw !== "object") return null;
  const b = raw as Record<string, unknown>;
  const comps = Array.isArray(b.components) ? b.components : [];
  const checked = typeof b.checked_at === "string" && !Number.isNaN(Date.parse(b.checked_at)) ? b.checked_at : null;
  return {
    status: level(b.status),
    checkedAt: checked,
    components: comps
      .filter((c): c is Record<string, unknown> => !!c && typeof c === "object" && typeof (c as Record<string, unknown>).name === "string")
      .map((c) => ({ name: c.name as string, status: level(c.status) })),
  };
}
