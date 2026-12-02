import { allCountries, countryCodes } from "./countries";

// Country names people type, matched to the list's own names (#933, #1204):
// the list's names, its aliases (USA, UK, Viet Nam), a few common others, and
// each country's name in the region's main languages from Intl.DisplayNames.
const LANGS = ["th", "zh-Hans", "zh-Hant", "vi", "ms", "id", "ja", "ko", "tl", "km", "my", "lo", "hi"];
const EXTRA: [string, string][] = [
  ["us", "us"], ["u.s.", "us"], ["u.s.a.", "us"], ["america", "us"], ["united states of america", "us"],
  ["prc", "cn"], ["mainland china", "cn"], ["people's republic of china", "cn"],
  ["korea", "kr"], ["republic of korea", "kr"], ["great britain", "gb"], ["england", "gb"], ["holland", "nl"],
  ["burma", "mm"], ["한국", "kr"], ["jepun", "jp"], ["jepang", "jp"], ["tiongkok", "cn"],
];
const LATIN = /^[\p{Script=Latin}\s.'’()-]+$/u;

// Case, width and spacing never matter; accents don't for Latin letters.
const norm = (s: string) => {
  const t = s.normalize("NFKC").replace(/[\u200B\uFEFF]/g, "").trim().replace(/\s+/g, " ").toLowerCase();
  return LATIN.test(t) ? t.normalize("NFD").replace(/\p{M}/gu, "") : t;
};

type Index = { byKey: Map<string, string>; latin: [key: string, name: string][] };
let index: Index | null = null;

function build(): Index {
  const byKey = new Map<string, string>();
  const nameOfCode = new Map(allCountries.map(([n, c]) => [c, n]));
  for (const [n] of allCountries) byKey.set(norm(n), n);
  for (const [alias, code] of Object.entries(countryCodes)) {
    const n = nameOfCode.get(code);
    if (n && !byKey.has(norm(alias))) byKey.set(norm(alias), n);
  }
  for (const [alias, code] of EXTRA) {
    const n = nameOfCode.get(code);
    if (n) byKey.set(norm(alias), n);
  }
  // Other languages never override English; a name two countries share is dropped.
  const own = new Set(byKey.keys());
  const seen = new Map<string, string | null>();
  for (const lang of typeof Intl !== "undefined" && "DisplayNames" in Intl ? LANGS : []) {
    let names: Intl.DisplayNames;
    try {
      names = new Intl.DisplayNames([lang], { type: "region" });
    } catch {
      continue;
    }
    for (const [n, code] of allCountries) {
      let local: string | undefined;
      try {
        local = names.of(code.toUpperCase());
      } catch {
        continue;
      }
      if (!local || local.toUpperCase() === code.toUpperCase()) continue;
      const k = norm(local);
      if (own.has(k)) continue;
      if (seen.has(k) && seen.get(k) !== n) seen.set(k, null);
      else seen.set(k, n);
    }
  }
  for (const [k, n] of seen) if (n) byKey.set(k, n);
  return { byKey, latin: [...byKey].filter(([k]) => k.length >= 4 && LATIN.test(k)) };
}
const get = () => (index ??= build());
// For tests: build the index again from the current Intl.
export const resetCountryIndex = () => void (index = null);

// "ประเทศไทย" is "country Thailand": a leading word for "country" is dropped.
const PREFIX = /^(ประเทศ|nuoc |negara )/u;

export function matchCountry(typed: string): string | null {
  const t = norm(typed);
  if (!t) return null;
  const { byKey } = get();
  return byKey.get(t) ?? byKey.get(t.replace(PREFIX, "")) ?? null;
}

// Edit distance where swapping two neighbouring letters counts as one.
function distance(a: string, b: string, max: number): number {
  if (Math.abs(a.length - b.length) > max) return max + 1;
  const d: number[][] = Array.from({ length: a.length + 1 }, (_, i) => [i, ...Array(b.length).fill(0)]);
  for (let j = 0; j <= b.length; j++) d[0][j] = j;
  for (let i = 1; i <= a.length; i++)
    for (let j = 1; j <= b.length; j++) {
      const c = a[i - 1] === b[j - 1] ? 0 : 1;
      d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1, d[i - 1][j - 1] + c);
      if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) d[i][j] = Math.min(d[i][j], d[i - 2][j - 2] + 1);
    }
  return d[a.length][b.length];
}

// The one country a near-miss most likely means, or null: only Latin text of
// 4+ letters, one slip (two for long names), and never a tie between countries.
export function suggestCountry(typed: string): string | null {
  const t = norm(typed);
  if (t.length < 4 || !LATIN.test(t) || matchCountry(t)) return null;
  const max = t.length >= 8 ? 2 : 1;
  let best = max + 1;
  let found = new Set<string>();
  for (const [k, n] of get().latin) {
    const dist = distance(t, k, max);
    if (dist > max || dist > best) continue;
    if (dist < best) {
      best = dist;
      found = new Set();
    }
    found.add(n);
  }
  return found.size === 1 ? [...found][0] : null;
}
