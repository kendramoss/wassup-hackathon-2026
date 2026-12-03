import assert from "node:assert/strict";
import { test } from "node:test";
import { nameFromFile } from "../src/lib/product-name.ts";

test("a demo file name reads as a product name", () => {
  assert.equal(nameFromFile("06-led-tub-light-n350085.csv"), "Led tub light");
  assert.equal(nameFromFile("08_paper_napkins_N341898.xlsx"), "Paper napkins");
  assert.equal(nameFromFile("FL-50 LED Floodlight - BOM Rev A.csv"), "FL-50 LED Floodlight");
  assert.equal(nameFromFile("hair-dryer.csv"), "Hair dryer");
});
