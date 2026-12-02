// Country names people type, matched to the list's own names (#933, #1204):
// the list's names, its aliases (USA, UK, Viet Nam), a few common others,
// and each country's name in the region's main languages (ประเทศไทย, 中国,
// Việt Nam), from Intl.DisplayNames. A close typo ("Tailand") gets a
// suggestion, never a silent match.
import { allCountries, countryCodes } from "./countries";

// The languages visitors in Southeast and East Asia are most likely to type.
const LANGS = ["th", "zh-Hans", "zh-Hant", "vi", "ms", "id", "ja", "ko", "tl", "km", "my", "lo", "hi"];

const fold = (s: string) =>
  s
    .normalize("NFKC")
    .trim()
    .replace(/\s+/g, " ")
    .toLowerCase();
// Accents dropped too, so "viet nam" matches "Việt Nam".
const bare = (s: string) => fold(s).normalize("NFD").replace(/\p{M}/gu, "");

let table: Map<string, string> | null = null;

function build(): Map<string, string> {
  const m = new Map<string, string>();
  const add = (alias: string, name: string) => {
    for (const k of [fold(alias), bare(alias)]) if (k && !m.has(k)) m.set(k, name);
  };
  for (const [n] of allCountries) add(n, n);
  const nameOfCode = new Map(allCountries.map(([n, c]) => [c, n]));
  for (const [alias, code] of Object.entries(countryCodes)) {
    const n = nameOfCode.get(code);
    if (n) add(alias, n);
  }
  for (const [alias, code] of [
    ["us", "us"], ["u.s.", "us"], ["u.s.a.", "us"], ["america", "us"], ["united states of america", "us"],
    ["prc", "cn"], ["mainland china", "cn"], ["people's republic of china", "cn"],
    ["korea", "kr"], ["republic of korea", "kr"], ["great britain", "gb"], ["england", "gb"], ["holland", "nl"],
  ] as const) {
    const n = nameOfCode.get(code);
    if (n) m.set(alias, n);
  }
  if (typeof Intl !== "undefined" && "DisplayNames" in Intl) {
    for (const lang of LANGS) {
      let dn: Intl.DisplayNames;
      try {
        dn = new Intl.DisplayNames([lang], { type: "region", fallback: "none" });
      } catch {
        continue;
      }
      for (const [n, c] of allCountries) {
        let local: string | undefined;
        try {
          local = dn.of(c.toUpperCase());
        } catch {
          local = undefined;
        }
        if (local) add(local, n);
      }
    }
    // Thai speakers often write ประเทศ ("country") before the name.
    for (const [n, c] of allCountries) {
      try {
        const th = new Intl.DisplayNames(["th"], { type: "region", fallback: "none" }).of(c.toUpperCase());
        if (th) add(`ประเทศ${th}`, n);
      } catch {
        /* no Thai names in this runtime */
      }
    }
  }
  return m;
}

/** The list's own name for what was typed, or null. */
export function matchCountry(typed: string): string | null {
  table ??= build();
  const t = fold(typed);
  if (!t) return null;
  return table.get(t) ?? table.get(bare(typed)) ?? null;
}

function distance(a: string, b: string): number {
  if (Math.abs(a.length - b.length) > 2) return 3;
  let prev = Array.from({ length: b.length + 1 }, (_, j) => j);
  for (let i = 1; i <= a.length; i++) {
    const cur = [i];
    for (let j = 1; j <= b.length; j++) {
      cur[j] = Math.min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
    }
    prev = cur;
  }
  return prev[b.length];
}

/**
 * The one country a close typo most likely means ("Tailand" → Thailand), or
 * null when nothing is close or two countries are equally close.
 */
export function suggestCountry(typed: string): string | null {
  const t = bare(typed);
  if (t.length < 4 || matchCountry(typed)) return null;
  const limit = t.length < 7 ? 1 : 2;
  let best: string | null = null;
  let bestD = limit + 1;
  let tie = false;
  for (const [n] of allCountries) {
    const d = distance(t, bare(n));
    if (d < bestD) {
      best = n;
      bestD = d;
      tie = false;
    } else if (d === bestD && n !== best) tie = true;
  }
  return best && !tie ? best : null;
}
