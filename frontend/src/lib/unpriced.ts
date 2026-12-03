// What to add so an unpriced plan shows its yearly saving (#1307).
export function unpricedReason(hasImportValue: boolean, rates: Record<string, number> | undefined, from: string | null | undefined, to: string): string {
  if (!hasImportValue) return "Add import value to see the saving";
  const has = (c: string | null | undefined) => !!c && rates?.[c] !== undefined;
  if (!has(from) || !has(to)) return "Add duty rates to see the saving";
  return "Add costs for the moved parts to see the saving";
}
