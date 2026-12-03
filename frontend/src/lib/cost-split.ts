// "$x less tax − $y extra cost"; a negative extra cost is a saving (#1296).
export function costSplit(duty: number | null | undefined, added: number | null | undefined, money: (v: number | null | undefined) => string): string {
  if (typeof added === "number" && added < 0) return `${money(duty)} less tax + ${money(-added)} lower cost`;
  return `${money(duty)} less tax − ${money(added)} extra cost`;
}
