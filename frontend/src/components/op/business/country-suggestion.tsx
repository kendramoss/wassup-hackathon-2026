import { suggestCountry } from "@/lib/country-match";

// The message under a country field the list does not know: a close typo gets
// "Did you mean Thailand?" and a button that fills it in (#1204).
export function CountrySuggestion({ id, typed, onPick }: { id: string; typed: string; onPick: (name: string) => void }) {
  const s = suggestCountry(typed);
  if (!s) return <span id={id} className="biz-field-error">Choose a country from the list.</span>;
  return (
    <span id={id} className="biz-field-error" aria-live="polite">
      Did you mean {s}?{" "}
      <button type="button" className="biz-btn soft" onClick={() => onPick(s)}>Use {s}</button>
    </span>
  );
}
