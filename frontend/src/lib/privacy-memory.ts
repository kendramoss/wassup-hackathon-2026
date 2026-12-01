const overlays = new Map<string, unknown>();

export function rememberCase(id: string, value: unknown): void {
  overlays.delete(id);
  overlays.set(id, value);
  while (overlays.size > 32) overlays.delete(overlays.keys().next().value!);
}

export function recallCase(id: string): unknown {
  return overlays.get(id);
}
