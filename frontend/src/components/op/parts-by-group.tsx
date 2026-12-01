import type { Product } from "@/lib/api/client";
import { Country } from "./ui";
import { useGroupName } from "./grouping";

type Part = NonNullable<Product["components"]>[number];

// Parts and plants, one row per group: the plan moves groups between plants,
// not single parts (17 Oct audit). A share bar first says how much is made
// where, which is what the origin turns on; the origin country is dark.
export function PartsByGroup({ product, origin }: { product: Product; origin?: string }) {
  const groupLabel = useGroupName();
  const parts = product.components ?? [];
  const groups = new Map<string, Part[]>();
  for (const p of parts) groups.set(p.group ?? "", [...(groups.get(p.group ?? "") ?? []), p]);
  const share = new Map<string, number>();
  for (const p of parts) if (p.made_in) share.set(p.made_in, (share.get(p.made_in) ?? 0) + 1);
  const plants = product.plants?.length ?? 0;

  return (
    <section aria-label="Parts and plants">
      {/* Canvas 02 (1 Dec): a plain heading, then the share bar in flag colours. */}
      <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
        <h2 className="text-[22px] font-medium tracking-[-0.02em]">
          {parts.length} {parts.length === 1 ? "part" : "parts"} in {groups.size} {groups.size === 1 ? "group" : "groups"}
        </h2>
        <p className="text-[13px] text-dim">
          Parts in a group are made together, so they move together.{plants ? ` ${plants} ${plants === 1 ? "plant" : "plants"}.` : ""}
        </p>
      </div>
      <div className="mt-4 flex h-2.5 max-w-[640px] overflow-hidden rounded-full bg-wash" aria-hidden="true">
        {[...share].map(([country, n]) => (
          <span key={country} style={{ width: `${(n / parts.length) * 100}%`, background: barColour(country, origin) }} />
        ))}
      </div>
      <p className="mt-2.5 flex flex-wrap gap-x-6 gap-y-1 text-sm">
        {[...share].map(([country, n]) => (
          <span key={country}>
            <Country name={country} /> <span className="text-dim">{n} {n === 1 ? "part" : "parts"}</span>
          </span>
        ))}
      </p>

      <table className="mt-4 w-full border-collapse text-[13px]">
        <thead>
          <tr className="text-left text-[12.5px] text-dim">
            <th scope="col" className="py-2 pr-4 font-medium">
              Group
            </th>
            <th scope="col" className="py-2 pr-4 font-medium">
              Made in
            </th>
            <th scope="col" className="hidden py-2 font-medium sm:table-cell">
              Parts
            </th>
          </tr>
        </thead>
        <tbody>
          {[...groups].map(([g, ps]) => {
            const names = ps.map((p) => p.name).join(", ");
            return (
              <tr key={g} className="border-t border-line align-top">
                <th scope="row" className="py-2.5 pr-4 text-left font-medium">
                  {groupLabel(g, product.family, product)} <span className="font-normal text-dim">· {ps.length}</span>
                  {/* On phones the part list sits under the group name. */}
                  <span className="duo mt-0.5 block font-normal text-dim sm:hidden">{names}</span>
                </th>
                <td className="whitespace-nowrap py-2.5 pr-4">
                  {[...new Set(ps.map((p) => p.made_in))].map((c) => (
                    <span key={c} className="block">
                      <Country name={c} />
                    </span>
                  ))}
                </td>
                <td className="duo hidden py-2.5 text-dim sm:table-cell">{names}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </section>
  );
}

// The share bar in the countries' own flag colours (canvas 02): Thailand navy,
// China red; any other country the site blue, the answer's country ink.
const FLAG_BAR: Record<string, string> = { Thailand: "#2D2A4A", China: "#a3201f", Vietnam: "#c8102e", "South Korea": "#0047a0", Japan: "#bc002d", Indonesia: "#ce1126", Mexico: "#006847", Canada: "#d52b1e" };
function barColour(country: string, origin?: string): string {
  return FLAG_BAR[country] ?? (country === origin ? "var(--ink)" : "var(--ok)");
}
