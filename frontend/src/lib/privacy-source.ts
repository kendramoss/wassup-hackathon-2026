export function sourceReference(value: { source_id?: unknown }): string | undefined {
  return typeof value.source_id === "string" && /^src_[a-f0-9]{40}$/.test(value.source_id) ? value.source_id : undefined;
}

export function withSourceReference<T extends object>(body: T, source?: string): T & { source_id?: string } {
  return source ? { ...body, source_id: source } : body;
}
