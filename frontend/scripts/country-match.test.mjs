// #1204: typed countries, local names and close typos.
import "./render-support.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";

const { matchCountry, suggestCountry } = await import("../src/lib/country-match.ts");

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
