import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { canPlan, hasMovableStep, hasPlanTemplate } from "../src/lib/families.ts";
import { plantName, plantOption } from "../src/lib/plant-label.ts";
import { rowNote } from "../src/lib/triage-csv.ts";
import { structuredFacts } from "../src/lib/product-facts-reconcile.ts";
import { tools } from "../src/app/technical/developers/catalog.ts";

const read = (p) => readFileSync(new URL(p, import.meta.url), "utf8");

// #1281: a typed-in check has no product type, so no plan can run.
test("canPlan: a stored plan or a product type with a template", () => {
  const typed = { product: { name: "Kettle", components: [{ name: "Heating element", made_in: "China" }], plants: [{ id: "p1", country: "Vietnam" }] } };
  assert.equal(canPlan(typed), false);
  assert.equal(hasPlanTemplate(typed), false);
  // A product type with typed parts in no production step still has nothing to move.
  assert.equal(canPlan({ ...typed, family: "motorised_tools_small_appliances" }), false);
  const grouped = { ...typed, product: { ...typed.product, components: [{ name: "Heating element", made_in: "China", group: "heating_element" }] } };
  assert.equal(canPlan({ ...grouped, family: "motorised_tools_small_appliances" }), true);
  assert.equal(hasMovableStep({ ...grouped, family: "motorised_tools_small_appliances" }), true);
  assert.equal(canPlan({ ...typed, plan: { moves: [] } }), true);
});

test("the step bar never marks Plan done when nothing can be planned", () => {
  const chrome = read("../src/components/op/chrome.tsx");
  assert.match(chrome, /!\(noPlan && t\.key === "plan"\)/);
  assert.match(read("../src/components/op/case-shell.tsx"), /noPlan=\{data \? !canPlan\(data\) : false\}/);
});

// #1283: an unnamed plant is its country, never an invented name.
test("an unnamed plant reads 'in <country>'", () => {
  const f = structuredFacts({ name: "Kettle", components: [{ name: "Heating element", made_in: "China" }], operations: [{ name: "Final assembly", plant: "p1" }], plants: [{ id: "p1", name: "", country: "Vietnam" }] });
  assert.match(f, /- Final assembly in Vietnam\n/);
  assert.match(f, /Plants:\n- Vietnam/);
  assert.doesNotMatch(f, /Assembly plant/);
  assert.doesNotMatch(read("../src/components/op/business/business-check.tsx"), /name: "Assembly plant"/);
});

// #1284: the two-inputs line sits under the answer, not in a closed fold.
test("origin: the two-inputs line is outside the folds", () => {
  const src = read("../src/components/op/screens/origin-step.tsx");
  const at = src.indexOf("<Tech>How sure is calculated</Tech>");
  assert.doesNotMatch(src.slice(at, src.indexOf("</Fold>", at)), /differs/);
  assert.match(src, /\{differs\} The plan and the other setups use the parts list\./);
});

// #1285: Check many says sign-in is needed before the upload.
test("Check many says sign-in is needed up front", () => {
  const src = read("../src/components/op/screens/triage-page.tsx");
  assert.match(src, /signedIn === false/);
  assert.match(src, /Sign in with Google to check these products\./);
});

// #1287: the tool count is the real list, and the AD/CVD check is in it.
test("the tool count comes from the catalog, which lists the AD/CVD check", () => {
  assert.ok(tools.some((t) => t.name === "check_adcvd_exposure"));
  const bar = read("../src/components/op/site-bar.tsx");
  assert.match(bar, /Browse all \$\{tools\.length\} tools/);
  assert.doesNotMatch(bar, /21 tools/);
});

// #1289: the moves bar uses the 18-pair figure.
test("method: the moves bar is 9 of 9 on 18 pairs", () => {
  const src = read("../src/components/op/screens/method-page.tsx");
  assert.match(src, /On 18 later changes and controls, every move shown at the bar was right: 9 of 9\./);
  assert.doesNotMatch(src, /8 of 8/);
});

// #1290: no scoring internals under a result row.
test("Check many rows: the error, a not-covered reason, or nothing", () => {
  assert.equal(rowNote({ triage_route: "needs_review", reason: "calibrated confidence 0.60 below 0.90 (cal-v2; model stated 0.78)" }), "");
  assert.equal(rowNote({ reason: "textile rules (19 CFR 102.21): confidence 0.90 below 0.95" }), "");
  assert.equal(rowNote({ out_of_scope: true, reason: "out of scope: food products" }), "food products");
  assert.equal(rowNote({ error: "timed out", reason: "x" }), "timed out");
});

// #1292: privacy tokens never label a plant.
test("plant labels hide privacy tokens", () => {
  const plants = [{ id: "th", name: "[SITE_agndkxnjilkvr5by4iwhief7w4]", country: "Thailand" }, { id: "cn", name: "[SITE_kqe7y6jkfbda3o3ijyntie2xxf]", country: "China" }];
  assert.deepEqual(plants.map((p) => plantOption(p, plants)), ["Thailand plant", "China plant"]);
  assert.equal(plantOption({ id: "p1", name: "Assembly plant", country: "Thailand" }), "Assembly plant · Thailand");
  assert.equal(plantName(plants[0]), "");
  const twins = [{ id: "a", name: "", country: "China" }, { id: "b", country: "China" }];
  assert.deepEqual(twins.map((p) => plantOption(p, twins)), ["China plant (a)", "China plant (b)"]);
  assert.doesNotMatch(read("../src/components/op/screens/scenarios-view.tsx"), /p\.name \|\| p\.id/);
});

// #1291: on an example the page says the setups are not saved.
test("scenarios: an example says runs are not saved", () => {
  assert.match(read("../src/components/op/screens/scenarios-view.tsx"), /This is an example, so your setups are not saved\./);
});

// #1281 (live follow-up): an uploaded file with no product type can still
// get one, and "See changes" shows only when a part can move.
test("business check: the type picker stays for a file with no type; changes need a movable part", () => {
  const check = read("../src/components/op/business/business-check.tsx");
  assert.match(check, /\{!bom\?\.family && \(/);
  assert.match(check, /family: bom\?\.family \|\| family \|\| undefined/);
  const answers = read("../src/components/op/business/business-answers.tsx");
  assert.match(answers, /us && canPlan\(c\) \? \(/);
  assert.match(answers, /say which production step each part belongs to/);
});

test("plan: no tooltip text inline in the search intro", () => {
  const plan = read("../src/components/op/screens/plan-step.tsx");
  assert.doesNotMatch(plan, /A plan is shown when its\{" "\}\s*<Term/);
  assert.match(plan, /earlier rulings back the move with a score of at least \{BAR\}/);
});

// #1262: a sheet with no country column says so in plain words.
test("parts list: a missing country column has a plain message", () => {
  assert.match(read("../src/components/op/business/business-bom-drop.tsx"), /This file has no country column\./);
});

// #1283: a parts-list plant named by its country is written once.
test("a plant named by its country reads once", () => {
  const f = structuredFacts({ name: "Hairdryer", components: [{ name: "Motor", made_in: "China", plant: "cn" }, { name: "Cord", made_in: "Malaysia", plant: "th" }], operations: [{ name: "Final assembly", plant: "th" }], plants: [{ id: "cn", name: "China", country: "China" }, { id: "th", name: "thailand", country: "Thailand" }] });
  assert.match(f, /- Motor: made in China\n/);
  assert.match(f, /- Cord: made in Malaysia in Thailand\n/);
  assert.match(f, /- Final assembly in Thailand\n/);
  assert.match(f, /Plants:\n- China\n- Thailand\n/);
  assert.doesNotMatch(f, /China, China| at /);
});
