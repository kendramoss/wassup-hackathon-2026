// #1204: typed countries, local names and close typos.
import "./render-support.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";

const { matchCountry, suggestCountry, resetCountryIndex, severalCountries, matchedAs } = await import("../src/lib/country-match.ts");

test("list names, aliases, case and spaces", () => {
  for (const [typed, want] of [["Thailand", "Thailand"], ["  thailand  ", "Thailand"], ["USA", "United States"], ["PRC", "China"], ["china", "China"], ["UK", "United Kingdom"]]) {
    const got = matchCountry(typed);
    assert.ok(got && got.startsWith(want.split(" ")[0]), `${typed} -> ${got}`);
  }
  assert.equal(matchCountry(""), null);
  assert.equal(matchCountry("Mars"), null);
});

test("names in the region's languages", () => {
  assert.equal(matchCountry("ประเทศไทย"), matchCountry("Thailand"));
  assert.equal(matchCountry("ไทย"), matchCountry("Thailand"));
  assert.equal(matchCountry("中国"), matchCountry("China"));
  assert.equal(matchCountry("越南"), matchCountry("Vietnam"));
  assert.equal(matchCountry("Việt Nam"), matchCountry("Vietnam"));
  assert.equal(matchCountry("viet nam"), matchCountry("Vietnam"));
  assert.equal(matchCountry("日本"), matchCountry("Japan"));
  assert.equal(matchCountry("Malaysia"), matchCountry("Malaysia"));
});

test("a close typo is suggested, never matched", () => {
  assert.equal(matchCountry("Tailand"), null);
  assert.equal(suggestCountry("Tailand"), matchCountry("Thailand"));
  assert.equal(suggestCountry("Vietnma"), matchCountry("Vietnam"));
  assert.equal(suggestCountry("Mars"), null);
  assert.equal(suggestCountry("Thailand"), null, "an exact name needs no suggestion");
  assert.equal(suggestCountry("ab"), null);
});

test("regional aliases, prefixes, width and invisible characters normalize", () => {
  for (const [typed, want] of [["nước Pháp", "France"], ["negara Jepang", "Japan"], ["Burma", "Myanmar"], ["Jepun", "Japan"], ["Jepang", "Japan"], ["Tiongkok", "China"], ["한국", "South Korea"], ["Thai\u200Bland", "Thailand"], ["\uFEFFThailand", "Thailand"], ["Ｔｈａｉｌａｎｄ", "Thailand"]]) {
    assert.equal(matchCountry(typed), want, typed);
  }
});

test("suggestions handle transpositions but do not guess ties or non-Latin near misses", () => {
  for (const [typed, want] of [["Singapor", "Singapore"], ["Germny", "Germany"], ["Guinea-Bissa", "Guinea-Bissau"], ["Veit Nam", "Vietnam"], ["Aigeria", null], ["Atlantis", null], ["中囯", null], ["Ital", "Italy"]]) {
    assert.equal(suggestCountry(typed), want, typed);
    assert.equal(matchCountry(typed), null, "typos never silently match");
  }
});

test("English fallback works without Intl.DisplayNames", () => {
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

// #1249: codes, ERP names, label prefixes and two countries in one field.
test("ISO codes, ERP and local names, and label prefixes match", () => {
  for (const [typed, want] of [["CN", "China"], ["cn", "China"], ["CHN", "China"], ["DE", "Germany"], ["DEU", "Germany"], ["VNM", "Vietnam"], ["GBR", "United Kingdom"],
    ["Britain", "United Kingdom"], ["Great Britain", "United Kingdom"], ["England", "United Kingdom"], ["Deutschland", "Germany"], ["Holland", "Netherlands"],
    ["Taiwan, Province of China", "Taiwan"], ["Korea, Republic of", "South Korea"], ["Czechia", "Czech Republic"], ["Korea", "South Korea"],
    ["Made in China", "China"], ["MADE IN VIETNAM", "Vietnam"], ["Origin: Thailand", "Thailand"], ["Country of origin: Japan", "Japan"]]) {
    assert.equal(matchCountry(typed), want, typed);
  }
  assert.equal(matchCountry("US"), "United States");
  assert.equal(matchCountry("UK"), "United Kingdom");
});

test("two countries in one field are told apart from an unknown name", () => {
  for (const t of ["Japan/China", "Japan / China", "China and Vietnam", "CN, VN", "Thailand & Malaysia"]) assert.equal(severalCountries(t), true, t);
  for (const t of ["China", "Taiwan, Province of China", "Mars/Venus", "Atlantis"]) assert.equal(severalCountries(t), false, t);
  assert.equal(matchCountry("Japan/China"), null);
});

test("a match that reads differently is shown; the same name is not", () => {
  assert.equal(matchedAs("Korea"), "South Korea");
  assert.equal(matchedAs("CN"), "China");
  assert.equal(matchedAs("  china "), null);
  assert.equal(matchedAs("Thailand"), null);
  assert.equal(matchedAs("Mars"), null);
});
