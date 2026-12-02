import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { findAll } from "./lib/hook-runtime.mjs";

// #1204: the business check's country fields take names in the region's
// languages and offer a one-click fix for a close typo.
const { matchCountry, suggestCountry, resetCountryIndex } = await import("../src/lib/country-match.ts");
const { CountrySuggestion } = await import("../src/components/op/business/country-suggestion.tsx");

const words = (n) => (n == null || typeof n === "boolean" ? "" : Array.isArray(n) ? n.map(words).join("") : typeof n === "object" ? words(n.props?.children) : String(n));

test("English names and aliases still match", () => {
  for (const [typed, want] of [["USA", "United States"], ["UK", "United Kingdom"], ["PRC", "China"], ["Viet Nam", "Vietnam"], ["Hong Kong", "Hong Kong"], ["Taiwan", "Taiwan"], ["china", "China"], ["  thailand  ", "Thailand"]]) {
    assert.equal(matchCountry(typed), want, typed);
  }
});

test("country names in Thai, Chinese, Vietnamese, Malay, Indonesian, Japanese and Korean match", () => {
  for (const [typed, want] of [
    ["ประเทศไทย", "Thailand"], ["ไทย", "Thailand"], ["中国", "China"], ["中國", "China"], ["泰国", "Thailand"], ["新加坡", "Singapore"],
    ["Việt Nam", "Vietnam"], ["Thái Lan", "Thailand"], ["Thailand", "Thailand"], ["Thailand ", "Thailand"],
    ["Jepun", "Japan"], ["Jepang", "Japan"], ["Tiongkok", "China"],
    ["日本", "Japan"], ["タイ", "Thailand"], ["대한민국", "South Korea"], ["태국", "Thailand"], ["중국", "China"],
  ]) {
    assert.equal(matchCountry(typed), want, typed);
  }
});

test("an unknown place stays invalid and gets no suggestion", () => {
  assert.equal(matchCountry("Mars"), null);
  assert.equal(suggestCountry("Mars"), null);
  assert.equal(suggestCountry(""), null);
  assert.equal(suggestCountry("xy"), null);
  assert.equal(suggestCountry("Atlantis"), null);
});

test("a close typo suggests one country, a valid name suggests nothing", () => {
  assert.equal(matchCountry("Tailand"), null);
  assert.equal(suggestCountry("Tailand"), "Thailand");
  assert.equal(suggestCountry("Singapor"), "Singapore");
  assert.equal(suggestCountry("Germny"), "Germany");
  assert.equal(suggestCountry("Thailand"), null);
});

test("a typo that fits two countries is not guessed", () => {
  assert.equal(suggestCountry("Guinea-Bissa"), "Guinea-Bissau");
  assert.equal(suggestCountry("Aigeria"), null);
});

test("the suggestion says what it means and the button fills it in", () => {
  const picked = [];
  const tree = CountrySuggestion({ id: "f-err", typed: "Tailand", onPick: (n) => picked.push(n) });
  const [btn] = findAll(tree, (e) => e.type === "button");
  assert.match(words(tree), /Did you mean Thailand\?/);
  assert.equal(btn.props.type, "button");
  btn.props.onClick();
  assert.deepEqual(picked, ["Thailand"]);
});

test("without a close match the message is the plain one", () => {
  const tree = CountrySuggestion({ id: "f-err", typed: "Mars", onPick() {} });
  assert.match(words(tree), /Choose a country from the list\./);
  assert.equal(findAll(tree, (e) => e.type === "button").length, 0);
});

test("both the parts table and the assembly field use the suggestion", async () => {
  const { readFile } = await import("node:fs/promises");
  const src = await readFile(new URL("../src/components/op/business/business-check.tsx", import.meta.url), "utf8");
  assert.match(src, /countryError\(cf, p\.country/);
  assert.match(src, /countryError\(`\$\{id\}-assembly`, assembly/);
});

test("Vietnamese 'country' prefix, Burma and invisible characters", () => {
  assert.equal(matchCountry("nước Pháp"), "France");
  assert.equal(matchCountry("Burma"), "Myanmar");
  assert.equal(matchCountry("Thai\u200Bland"), "Thailand");
  assert.equal(matchCountry("\uFEFFThailand"), "Thailand");
});

test("English names still match when Intl.DisplayNames throws", () => {
  const real = Intl.DisplayNames;
  Intl.DisplayNames = function () { throw new RangeError("no locale data"); };
  try {
    resetCountryIndex();
    assert.equal(matchCountry("thailand"), "Thailand");
    assert.equal(matchCountry("ไทย"), null);
    assert.equal(suggestCountry("Tailand"), "Thailand");
  } finally {
    Intl.DisplayNames = real;
    resetCountryIndex();
  }
});

test("the suggestion is announced politely", () => {
  const tree = CountrySuggestion({ id: "f-err", typed: "Tailand", onPick() {} });
  assert.equal(tree.props["aria-live"], "polite");
});
