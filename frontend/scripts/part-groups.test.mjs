import "./render-support.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { canPlan } from "../src/lib/families.ts";

const { partGroup, partSteps } = await import("../src/lib/part-groups.ts");

const tools = "motorised_tools_small_appliances";

// #1243: the heat gun's typed parts land in the steps of its product type.
test("heat gun parts go to their steps", () => {
  const want = {
    Motor: "motor_fan_assembly",
    Fan: "motor_fan_assembly",
    "Heating element": "heating_element",
    PCBA: "pcba",
    Switch: "switch_cord_minor_parts",
    "Power cord": "cord_knobs_covers",
    Housing: "housing_moulding",
  };
  for (const [name, group] of Object.entries(want)) assert.equal(partGroup(name, tools), group, name);
});

// A drill: the motor is placed; the battery and gearbox are no step of the
// type and stay unplaced, so a plan can still move the motor.
test("drill parts: only the sure one is placed", () => {
  assert.equal(partGroup("Brushless motor", tools), "motor_fan_assembly");
  assert.equal(partGroup("Lithium battery pack", tools), "");
  assert.equal(partGroup("Gearbox and chuck", tools), "");
  const product = { components: [
    { name: "Brushless motor", made_in: "China", group: partGroup("Brushless motor", tools) },
    { name: "Lithium battery pack", made_in: "Vietnam" },
  ] };
  assert.equal(canPlan({ product, family: tools }), true);
});

// A name that points to two steps is left for the person.
test("ambiguous or unknown names are not placed", () => {
  assert.equal(partGroup("Motor housing", tools), "");
  assert.equal(partGroup("Widget", tools), "");
  assert.equal(partGroup("Final assembly", tools), "");
  assert.equal(partGroup("Motor", ""), "");
  assert.equal(partGroup("Motor", "no_such_type"), "");
});

test("a part can be put in any step but final assembly", () => {
  const ids = partSteps(tools).map((g) => g.id);
  assert.ok(ids.includes("motor_fan_assembly") && !ids.includes("final_assembly"));
  assert.deepEqual(partSteps(undefined), []);
});
