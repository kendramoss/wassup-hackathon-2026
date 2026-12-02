// The MCP tools shown on /technical/developers/tools, in plain words.
// Keep names, rate classes and the REST route in sync with docs/MCP.md and the
// server registry (backend/internal/mcpserver); the test in
// scripts/developers-copy.test.mjs compares them.

export const toolGroups = {
  check: "Check a product",
  rulings: "Past official decisions",
  planning: "Plan production changes",
  tariff: "Tariff codes and tax",
  broker: "Send to a broker",
  rules: "Rules checks for other markets",
} as const;

export type ToolGroup = keyof typeof toolGroups;

// Requests a minute per caller, by rate class (docs/api/SECURITY.md).
export const rates = {
  basic: 120,
  light: 20,
  heavy: 4,
  lookup: 30,
} as const;

export type RateClass = keyof typeof rates;

export type Tool = {
  name: string;
  group: ToolGroup;
  rate: RateClass;
  /** The REST route the tool runs. */
  rest: string;
  /** What it does, one sentence. */
  summary: string;
  /** When to reach for it. */
  useWhen: string;
  /** What usually comes next. */
  next?: string[];
  /** Inputs the call cannot do without. */
  required?: string[];
};

export const tools = [
  {
    name: "predict_origin", group: "check", rate: "light", rest: "POST /v1/cases/predict",
    summary: "Get the likely origin of a product. It also saves the product as a case, so other tools can use it.",
    useWhen: "You have a new product, or a product whose parts or factories changed.",
    next: ["plan_production_moves", "export_ruling_request_draft"], required: ["facts"],
  },
  {
    name: "extract_product", group: "check", rate: "light", rest: "POST /v1/products/extract",
    summary: "Turn a text description into a parts list you can check and edit. Nothing is saved.",
    useWhen: "You want to see the parts and factories the text describes before you check the product.",
    next: ["predict_origin"], required: ["facts"],
  },
  {
    name: "extract_product_from_media", group: "check", rate: "light", rest: "POST /v1/sources/{source}/extract",
    summary: "Read the minimized draft parts list of a file you uploaded in the application. Nothing new is saved.",
    useWhen: "The parts list is a picture or a PDF. Upload it at /cases/new first and copy its source ID.",
    next: ["predict_origin"], required: ["source_id"],
  },
  {
    name: "save_case_answers", group: "check", rate: "basic", rest: "PUT /v1/cases/{id}/family-facts",
    summary: "Save answers to a case’s follow-up questions, then check the case again.",
    useWhen: "A check came back asking for more information.",
    next: ["get_evidence_report"], required: ["case_id", "check"],
  },
  {
    name: "get_evidence_report", group: "check", rate: "basic", rest: "GET /v1/cases/{id}/evidence-report",
    summary: "See every check on a case, each one on its own, with what is still missing.",
    useWhen: "You want to show why the answer is what it is, or what to collect next.",
    required: ["case_id"],
  },
  {
    name: "get_case", group: "check", rate: "basic", rest: "GET /v1/cases/{id}",
    summary: "Open one saved case with its answer and its latest plan.",
    useWhen: "You saved a case earlier and need its answer again.",
    required: ["case_id"],
  },
  {
    name: "list_cases", group: "check", rate: "basic", rest: "GET /v1/cases",
    summary: "List the cases your API key can see, with the demo cases first.",
    useWhen: "You need a case ID and do not have it.",
    next: ["get_case"],
  },
  {
    name: "search_rulings", group: "rulings", rate: "lookup", rest: "GET /v1/rulings",
    summary: "Find past U.S. Customs (CBP) decisions by keyword.",
    useWhen: "You want to read decisions about products like yours.",
    next: ["get_ruling"], required: ["query"],
  },
  {
    name: "get_ruling", group: "rulings", rate: "basic", rest: "GET /v1/rulings/{id}",
    summary: "Read the full text of one past decision, with its public link.",
    useWhen: "An answer cites a decision and you want to read it.",
    required: ["ruling_id"],
  },
  {
    name: "plan_production_moves", group: "planning", rate: "heavy", rest: "POST /v1/cases/{id}/plan",
    summary: "Find which production steps to move so the likely origin becomes a target country.",
    useWhen: "You checked a product and want to know what it would take to change its origin. It can take a few minutes.",
    next: ["compare_target_countries", "export_ruling_request_draft"], required: ["case_id", "target_country"],
  },
  {
    name: "compare_target_countries", group: "planning", rate: "heavy", rest: "POST /v1/cases/{id}/compare-targets",
    summary: "Run a plan for 2 to 4 target countries and rank them.",
    useWhen: "You are choosing between several countries for a production move.",
    required: ["case_id", "targets"],
  },
  {
    name: "suggest_part_hts", group: "tariff", rate: "light", rest: "POST /v1/products/parts-hts-suggest",
    summary: "Suggest up to 3 tariff codes for each part of a product.",
    useWhen: "You need tariff codes for the parts and do not have them yet.",
    next: ["get_duty_rates"], required: ["product"],
  },
  {
    name: "get_duty_rates", group: "tariff", rate: "basic", rest: "GET /v1/duty-rates",
    summary: "Get the U.S. import tax rates for a tariff code, with their sources.",
    useWhen: "You want to know how much import tax a code pays from a country.",
    required: ["hts"],
  },
  {
    name: "export_ruling_request_draft", group: "broker", rate: "basic", rest: "POST /v1/cases/{id}/export",
    summary: "Write a draft request for an official origin ruling from U.S. Customs.",
    useWhen: "You want a broker or U.S. Customs to confirm the answer.",
    next: ["get_broker_review_status"], required: ["case_id"],
  },
  {
    name: "get_broker_review_status", group: "broker", rate: "basic", rest: "GET /v1/cases/{id}/reviews",
    summary: "See what the broker decided and what they wrote.",
    useWhen: "A broker was sent the draft and you want the result.",
    required: ["case_id"],
  },
  {
    name: "check_eu_origin", group: "rules", rate: "basic", rest: "POST /v1/rules/eu-origin",
    summary: "Check the EU origin rules for a good and its parts’ tariff codes. No model call.",
    useWhen: "The goods go to the EU. There is no accuracy figure for this check yet.",
  },
  {
    name: "check_uk_origin", group: "rules", rate: "basic", rest: "POST /v1/rules/uk-origin",
    summary: "Check the UK origin rules for a good and its parts’ tariff codes. No model call.",
    useWhen: "The goods go to the UK. There is no accuracy figure for this check yet.",
  },
  {
    name: "check_canada_marking", group: "rules", rate: "basic", rest: "POST /v1/rules/canada-marking",
    summary: "Check Canada’s “made in” marking rules from tariff codes. No model call.",
    useWhen: "The goods go to Canada. There is no accuracy figure for this check yet.",
  },
  {
    name: "check_usmca_origin_rule", group: "rules", rate: "basic", rest: "POST /v1/usmca/check",
    summary: "Check the USMCA (U.S., Mexico, Canada) trade deal rule for a good. No model call.",
    useWhen: "The goods move between the U.S., Mexico and Canada.",
  },
  {
    name: "check_rcep_preference", group: "rules", rate: "basic", rest: "POST /v1/rcep/check",
    summary: "Check whether a good can use the RCEP (Asia-Pacific) trade deal’s lower tax. No model call.",
    useWhen: "The goods move between RCEP countries.",
  },
  {
    name: "check_atiga_preference", group: "rules", rate: "basic", rest: "POST /v1/atiga/check",
    summary: "Check whether a good can use the ATIGA (ASEAN) trade deal’s lower tax. No model call.",
    useWhen: "The goods move between ASEAN countries.",
  },
  {
    name: "check_adcvd_exposure", group: "tariff", rate: "light", rest: "POST /v1/adcvd/check",
    summary: "See whether parts may fall under a U.S. antidumping or countervailing duty order. Nothing is saved.",
    useWhen: "A part comes from a country with such orders, like steel or aluminium parts from China.",
    required: ["parts"],
  },
] as const satisfies readonly Tool[];

export type ToolName = (typeof tools)[number]["name"];

export function filterTools(query: string, group: ToolGroup | "" = "") {
  const terms = query.toLowerCase().trim().split(/\s+/).filter(Boolean);
  return tools.filter((tool) => {
    if (group && group !== tool.group) return false;
    const searchable = [tool.name.replaceAll("_", " "), tool.name, tool.summary, toolGroups[tool.group]].join(" ").toLowerCase();
    return terms.every((term) => searchable.includes(term));
  });
}
