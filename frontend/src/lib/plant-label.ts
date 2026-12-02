// Plant names on public examples arrive as privacy tokens ("[SITE_…]"), which
// mean nothing to a reader (#1292): show the country instead.
const TOKEN = /\[[A-Z][A-Z_]*_[A-Za-z0-9]{4,}\]/;

type PlantLike = { id: string; name?: string | null; country: string };

// The plant's own name, or "" when it has none a person can read.
export function plantName(p: PlantLike): string {
  const n = (p.name ?? "").trim();
  return n && !TOKEN.test(n) ? n : "";
}

// One plant in a picker: "Assembly plant · Thailand", else "Thailand plant",
// with the id only when two such plants share a country.
export function plantOption(p: PlantLike, all: readonly PlantLike[] = [p]): string {
  const n = plantName(p);
  if (n) return `${n} · ${p.country}`;
  const twin = all.some((o) => o.id !== p.id && !plantName(o) && o.country === p.country);
  return twin ? `${p.country} plant (${p.id})` : `${p.country} plant`;
}
