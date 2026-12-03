import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

// #1333: the Draft step showed a bare "Invalid input" when the server refused
// the chosen plan. The server now names why with a fixed code; the step says it
// in plain words and offers step 3 or the current setup instead.

const { draftRefusal } = await import("../src/components/op/screens/draft-step.tsx");
const { ApiError } = await import("../src/lib/api/client.ts");

const refused = (m) => new ApiError(m, 400, "invalid_input", false);

test("each draft refusal code gets a plain sentence", () => {
  assert.equal(draftRefusal(refused("invalid input: move_key:not_found")), "This plan is not in your latest plan search.");
  assert.equal(draftRefusal(refused("invalid input: plan:missing")), "This case has no plan search yet.");
  assert.equal(draftRefusal(refused("invalid input: move_key:rejected")), "This plan did not pass the check, so it can't be drafted.");
  assert.equal(draftRefusal(refused("invalid input: target:not_compared")), "This country is not in your latest country comparison.");
});

test("other errors keep the ordinary error box", () => {
  assert.equal(draftRefusal(refused("invalid input")), null);
  assert.equal(draftRefusal(new ApiError("move_key:not_found", 500, "internal", true)), null);
  assert.equal(draftRefusal(new Error("move_key:not_found")), null);
  assert.equal(draftRefusal(null), null);
});

// 4 Dec: the full letter (Part 177) had no fields to fill; each named blank
// now gets one, in letter order, once, and a bare [FILL IN] is left alone.
test("the full letter's named blanks become fields, once each, in order", async () => {
  const { fillInBlanks } = await import("../src/components/op/screens/draft-step.tsx");
  const letter = "From [FILL IN: requester's legal name].\n[FILL IN]\nSigned [FILL IN: name of signer], [FILL IN: requester's legal name].\n[FILL IN: what the article is, how it works and its chief use in the United States]";
  const b = fillInBlanks(letter);
  assert.deepEqual(b.map((x) => x.label), ["Requester's legal name", "Name of signer", "What the article is, how it works and its chief use in the United States"]);
  assert.equal(b[0].key, "[FILL IN: requester's legal name]");
  assert.deepEqual(b.map((x) => x.area), [false, false, true]);
});
