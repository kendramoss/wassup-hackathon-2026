export const kobaltSources = {
  prediction: "eval/results/demo-seed-heatgun-predict-vertex-prod.json",
  plan: "eval/results/plan-heatgun-2022-relaxed-search-litellm.json",
  ask: "eval/results/ask-heatgun-2022-litellm.json",
  fixture: "backend/internal/demos/fixtures/heatgun_2022.json",
};

export const kobalt = {
  setupRuling: { id: "N328954", date: "2022-11-15", label: "15 Nov 2022" },
  cutoff: { date: "2026-01-14", label: "14 Jan 2026" },
  route: "assembly",
  regime: "substantial_transformation",
  origin: "China",
  statedConfidence: 0.85,
  triage: "needs_info",
  citations: ["N348083", "N351922"],
  target: "Thailand",
  movesSearched: 7,
  movesShown: 1,
  supporting: { id: "N345938", date: "2025-03-06", label: "6 Mar 2025" },
  counterRuling: null,
  verifierScore: 0.96,
  planBar: 0.92,
  backtestRuling: { id: "N357771", date: "2026-01-29", label: "29 Jan 2026" },
  askTool: "what_if",
  askChange: "motor-fan assembly made in Thailand",
  askOrigin: "Thailand",
  askStatedConfidence: 0.98,
} as const;

// A plain name, what it holds, and the API field behind it (shown on hover
// or tap, #685).
type Field = readonly [name: string, kind: string, field: string];

type Stage = {
  id: string;
  title: string;
  label: string;
  tone: "model" | "review" | "evidence";
  input: readonly Field[];
  output: readonly Field[];
  guard: string;
  trace: readonly (readonly [label: string, value: string])[];
  source: keyof typeof kobaltSources;
  recording: string;
};

export const methodStages = [
  {
    id: "router",
    title: "Pick the country's rulings",
    label: "Gemini 3.8 Flash",
    tone: "model",
    input: [["Product facts", "text", "facts: string"]],
    output: [["Origin rules", "rule set", "regime: string"], ["Product type", "type", "subfamily: string"]],
    guard: "The market is picked first. U.S. checks get the U.S. rules.",
    trace: [["Route", "Assembly"], ["Origin rules", "Where it became a new product"]],
    source: "prediction",
    recording: "Vertex production snapshot",
  },
  {
    id: "origin",
    title: "Compare with past decisions",
    label: "Gemini 4 Argon + ruling search",
    tone: "model",
    input: [["Check date", "date", "date: ISO date"], ["Product facts", "text", "facts: string"], ["Rulings to leave out", "optional list", "exclude_rulings?: ID[]"]],
    output: [["Likely origin", "country", "origin_country: string"], ["Rulings cited", "list", "cited_rulings: ID[]"]],
    guard: "Rulings must predate the check and pass its exclusions. Citations come from the retrieved set.",
    trace: [["Origin", kobalt.origin], ["Cited", kobalt.citations.join(", ")], ["Cutoff", kobalt.cutoff.label]],
    source: "prediction",
    recording: "Vertex production snapshot",
  },
  {
    id: "triage",
    title: "Confidence gate",
    label: "0.92 bar in the saved run",
    tone: "review",
    input: [["Model’s own confidence", "0–1", "confidence: 0–1"], ["Calibrated confidence", "0–1, if any", "calibrated_confidence?: 0–1"]],
    output: [["Next step", "accept, review or ask", "route: auto | needs_review | needs_info"]],
    guard: "The saved run used stated ≥0.92. Today, the main engine auto-accepts in-scope cases at calibrated ≥0.90. Other cases go to review or ask for more facts.",
    trace: [["Stated confidence", kobalt.statedConfidence.toFixed(2)], ["Route", "Needs more facts"], ["Question", "How was the heating element made in Thailand?"]],
    source: "prediction",
    recording: "Vertex production snapshot",
  },
  {
    id: "planner",
    title: "Find parts to move",
    label: "Rule-based search",
    tone: "evidence",
    input: [["Product", "parts and plants", "product: Product"], ["Target country", "country", "target: country"]],
    output: [["Moves shown", "list", "plans: Plan[]"], ["Moves set aside", "list", "rejected: Plan[]"], ["Search counts", "numbers", "stats: Stats"]],
    guard: "Moves use groups in the product template and target plants that can perform them. Each candidate is re-predicted.",
    trace: [["Target", kobalt.target], ["Searched → shown", kobalt.movesSearched + " → " + kobalt.movesShown], ["Shown move", "Motor-fan, PCBA, switch, cord and minor parts → Thailand"]],
    source: "plan",
    recording: "Gateway replay",
  },
  {
    id: "verifier",
    title: "For and against check",
    label: "Gemini 4 Argon",
    tone: "evidence",
    input: [["Facts before and after", "text", "FactsA / FactsB"], ["Target country", "country", "Target"], ["Cutoff date", "date", "Before"]],
    output: [["Ruling for", "optional ruling", "supporting_ruling?: ID"], ["Ruling against", "optional ruling", "counter_ruling?: ID"], ["Score", "0–1", "confidence: 0–1"]],
    guard: "Search both sides. Show a move only when the verdict reaches the target, contains eligible support and scores at least 0.92.",
    trace: [["For", kobalt.supporting.id], ["Against", kobalt.counterRuling ?? "None accepted"], ["Score", kobalt.verifierScore.toFixed(2)]],
    source: "plan",
    recording: "Gateway replay",
  },
  {
    id: "ask",
    title: "Answer what-if questions",
    label: "What-if questions",
    tone: "model",
    input: [["Question", "text", "question: string"], ["Saved check", "case", "case: saved check"]],
    output: [["What-ifs", "list", "what_ifs: WhatIf[]"], ["Steps", "list", "steps: Step[]"], ["Rulings cited", "list", "cited_rulings: ID[]"]],
    guard: "What-ifs keep the case date and run the same routing and review checks. Citations must come from the case or the tools’ returned evidence.",
    trace: [["Tool", kobalt.askTool], ["Change", kobalt.askChange], ["Origin", kobalt.askOrigin], ["Stated confidence", kobalt.askStatedConfidence.toFixed(2)]],
    source: "ask",
    recording: "Earlier gateway replay",
  },
] as const satisfies readonly Stage[];

export const methodExperiments = [
  {
    title: "Tariff shifts from model memory",
    failed: "The Part 102 model invented a compressor exception. Quoting the rule text still failed the adoption check.",
    fix: "Go checks the encoded rule separately. Certain conflicts get a review flag.",
    failedDecision: "D551",
    fixDecision: "D591",
  },
  {
    title: "One-sided precedent search",
    failed: "The early verifier could support a move without a targeted search for counterexamples.",
    fix: "Search for support and counter-rulings. Tie the score to eligible evidence.",
    failedDecision: "D74",
    fixDecision: "D74",
  },
  {
    title: "Moves limited to two groups",
    failed: "The early planner never tried the three-group Kobalt move.",
    fix: "Try eligible triples alongside singles and pairs.",
    failedDecision: "D84",
    fixDecision: "D84",
  },
] as const;
