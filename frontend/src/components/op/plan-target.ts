import type { CaseResponse } from "@/lib/api/client";

// The default plan target: the latest plan's target, else the first plant
// country that isn't the predicted origin.
export function planTarget(c: CaseResponse): string | undefined {
  if (c.plan?.target) return c.plan.target;
  const origin = c.prediction?.origin_country;
  const others = [...new Set((c.product?.plants ?? []).map((p) => p.country).filter((country): country is string => !!country && country !== origin))];
  // #1218: with known import tax rates, the plant country with the lowest
  // one first (the list's order breaks ties and fills unknown rates).
  const rates = c.economics?.duty_rates;
  if (rates) {
    const rate = (x: string) => rates[x] ?? Number.POSITIVE_INFINITY;
    return [...others].sort((a, b) => rate(a) - rate(b))[0];
  }
  return others[0];
}
