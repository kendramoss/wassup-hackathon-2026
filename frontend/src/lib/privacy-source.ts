import type { SourceExpiry } from "./api/client";

export function sourceReference(value: { source_id?: unknown }): string | undefined {
  return typeof value.source_id === "string" && /^src_[a-f0-9]{40}$/.test(value.source_id) ? value.source_id : undefined;
}

export function freshSourceDraft<T extends object>(body: T): Omit<T, "source_id" | "source_expires_at"> {
  const copy = { ...body };
  delete (copy as SourceExpiry).source_id;
  delete (copy as SourceExpiry).source_expires_at;
  return copy;
}

export function withSourceReference<T extends object>(body: T, source?: string): T & { source_id?: string } {
  return source ? { ...body, source_id: source } : body;
}
