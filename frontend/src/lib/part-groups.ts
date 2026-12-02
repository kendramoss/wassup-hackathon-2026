import { families } from "@/lib/families";

// Which production step of a product type a typed part belongs to (#1243),
// by the words of its name. Only a part whose words point to exactly one
// step is placed; anything else is left for the person to place, so the
// plan never moves a part it was not sure of.

// Words that name the parts of a step, beyond the words of its name.
const terms: Record<string, string[]> = {
  motor_fan_assembly: ["motor", "fan", "impeller", "rotor", "stator", "armature", "blower", "fan blade"],
  pcba: ["pcba", "pcb", "circuit board", "control board", "controller board", "driver board", "main board", "printed circuit", "smt"],
  heating_element: ["heating element", "heater", "heating coil", "heating wire", "resistance wire"],
  housing_moulding: ["housing", "shell", "enclosure", "casing"],
  switch_cord_minor_parts: ["switch", "trigger", "wiring", "wire", "screw", "fastener", "bracket", "spring"],
  cord_knobs_covers: ["power cord", "cord", "plug", "knob", "cover", "cord set"],
  led_pcba: ["led", "led board", "led pcba", "chip"],
  lens: ["lens", "diffuser", "optic"],
  battery_cells: ["cell", "battery cell"],
  bms_pcba: ["bms", "battery management", "protection board"],
  pcba_manufacturing: ["pcba", "pcb", "circuit board", "main board", "control board"],
};

// Name words that say nothing about which part it is.
const stop = new Set(["and", "the", "of", "for", "with", "parts", "part", "minor", "other", "final", "assembly", "making", "moulding", "molding", "forming", "fabrication", "manufacturing", "production", "power", "unit", "module", "modules", "smt", "testing"]);

const words = (s: string) =>
  s
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, " ")
    .trim()
    .split(" ")
    .filter(Boolean)
    .map((w) => (w.length > 3 && w.endsWith("s") && !w.endsWith("ss") ? w.slice(0, -1) : w));

const has = (name: string[], phrase: string[]) =>
  phrase.length > 0 && name.some((_, i) => phrase.every((w, j) => name[i + j] === w));

// The step a part's name points to, or "" when it points to none or to
// more than one. Final assembly is a step, never a part's.
export function partGroup(name: string, family: string | undefined): string {
  const f = families.find((x) => x.id === family);
  if (!f) return "";
  const n = words(name);
  const hits = f.groups
    .filter((g) => g.id !== "final_assembly")
    .filter((g) => {
      const own = words(g.name).filter((w) => !stop.has(w) && w.length > 2).map((w) => [w]);
      return [...own, ...(terms[g.id] ?? []).map(words)].some((p) => has(n, p));
    });
  return hits.length === 1 ? hits[0].id : "";
}

// The steps a part can be put in by hand: every step but final assembly.
export function partSteps(family: string | undefined): { id: string; name: string }[] {
  return families.find((x) => x.id === family)?.groups.filter((g) => g.id !== "final_assembly") ?? [];
}
