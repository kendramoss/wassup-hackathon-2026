// The confidence sentence on the origin page. The backend answers on its own
// when value >= bar; the shown numbers never contradict the route (#1298).
export function sureLine(value: number | null | undefined, bar: number, route: string | undefined): string {
  const b = Math.round(bar * 100);
  if (typeof value !== "number") return `It answers on its own from ${b}%.`;
  if (route === "auto") return `${Math.round(value * 100)}% sure. It answers on its own from ${b}%.`;
  if (value >= bar) return `${Math.round(value * 100)}% sure. A person checks this one.`;
  const v = Math.min(Math.floor(value * 100), b - 1);
  return `${v}% sure. It answers on its own from ${b}%, so a person checks this one.`;
}
