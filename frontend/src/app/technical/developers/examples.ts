import type { CaseResponse, Ruling } from "@/lib/api/client";
import type { components } from "@/lib/api/schema";
import type { ToolName } from "./catalog";
import type { Endpoint } from "./rest";

type PlanResponse = components["schemas"]["PlanResponse"];

export const mcpEndpoint = "https://undelabs.dev/mcp";
export const keyHeader = "X-API-Key: op_...";
const caseId = "case_0123456789ab";
const accessKey = "mcp_example_not_a_real_key";
const rulingId = "N328954";
const facts = "A heat gun is assembled in Thailand from a motor and control board made in China.";
const disclaimer = "Not a ruling. Confirm with a licensed customs broker or a CBP binding ruling.";

export const keyPlaceholder = "op_...";

// One entry per MCP client tab. `code` uses an API key; `anonymous` is the
// same setup without one. Both follow docs/MCP.md word for word.
export const setupExamples = {
  gemini: {
    label: "Gemini CLI",
    where: "Terminal",
    code: `gemini mcp add --transport http --header "Authorization: Bearer ${keyPlaceholder}" unde ${mcpEndpoint}`,
    anonymous: `gemini mcp add --transport http unde ${mcpEndpoint}`,
    note: "Gemini CLI turns MCP servers off in folders it does not trust. Trust the folder first.",
  },
  claudeCode: {
    label: "Claude Code",
    where: "Terminal",
    code: `claude mcp add --transport http unde ${mcpEndpoint} --header "Authorization: Bearer ${keyPlaceholder}"`,
    anonymous: `claude mcp add --transport http unde ${mcpEndpoint}`,
    note: "Check it with claude mcp get unde, or /mcp inside Claude Code.",
  },
  claude: {
    label: "Claude Desktop",
    where: "claude_desktop_config.json",
    code: JSON.stringify({
      mcpServers: {
        unde: {
          command: "npx",
          args: ["-y", "@undelabs/mcp"],
          env: { UNDE_API_KEY: keyPlaceholder },
        },
      },
    }, null, 2),
    anonymous: JSON.stringify({ mcpServers: { unde: { command: "npx", args: ["-y", "@undelabs/mcp"] } } }, null, 2),
    note: "This runs our small relay with npx. You can also add the address as a custom connector in Claude’s settings.",
  },
  adk: {
    label: "Google ADK",
    where: "agent.py",
    code: `from google.adk.agents import LlmAgent
from google.adk.tools.mcp_tool import McpToolset
from google.adk.tools.mcp_tool.mcp_session_manager import StreamableHTTPConnectionParams

root_agent = LlmAgent(
    model="gemini-flash-latest",
    name="origin_planner",
    instruction="Use the Unde tools to find the likely US origin.",
    tools=[McpToolset(connection_params=StreamableHTTPConnectionParams(
        url="${mcpEndpoint}",
        headers={"Authorization": "Bearer ${keyPlaceholder}"},
        sse_read_timeout=900,
    ))],
)`,
    anonymous: "",
    note: "Python, for Google’s Agent Development Kit (ADK). Install it with pip install google-adk mcp. Leave out headers to use it without a key.",
  },
} as const;

const caseRequest = { date: "2026-06-01", facts, jurisdiction: "us" };
const casePreview = {
  id: caseId,
  prediction: { origin_country: "China", confidence: 0.96, calibrated_confidence: 0.96, cited_rulings: [rulingId] },
  disclaimer,
} satisfies Pick<CaseResponse, "id" | "prediction" | "disclaimer">;
const planPreview = {
  case_id: caseId,
  plan: {
    target: "Thailand",
    plans: [{
      description: "Move motor-fan assembly to Thailand",
      prediction: { origin_country: "Thailand", confidence: 0.96, cited_rulings: ["N345938"] },
      verdict: { precedent_supported: true, supporting_ruling: "N345938", confidence: 0.96 },
    }],
  },
  disclaimer,
} satisfies Pick<PlanResponse, "case_id" | "plan" | "disclaimer">;
const rulingPreview = {
  id: rulingId,
  origin: "China",
  url: `https://rulings.cbp.gov/ruling/${rulingId}`,
} satisfies Ruling;
const product = {
  name: "Heat gun",
  components: [{ name: "Motor", made_in: "China" }, { name: "Control board", made_in: "China" }],
};

type Example = {
  input: Record<string, unknown>;
  output: Record<string, unknown>;
  note?: string;
};

// Illustrative excerpts use the field names returned by the MCP server.
// API tool schemas: backend/internal/mcpserver. REST response shapes: OpenAPI.
export const toolExamples: Record<ToolName, Example> = {
  predict_origin: {
    input: caseRequest,
    output: { ...casePreview, case_access_key: accessKey },
    note: "Without an API key, pass the returned case_access_key on later calls. Keep it private.",
  },
  extract_product: { input: { facts }, output: { product, warnings: [] } },
  extract_product_from_media: {
    input: { files: [{ data: "iVBORw0KGgo=", mime_type: "image/png" }] },
    output: { product, warnings: [] },
    note: "Replace the sample data with the complete base64 of your file.",
  },
  plan_production_moves: {
    input: { case_id: caseId, case_access_key: accessKey, target_country: "Thailand" },
    output: planPreview,
    note: "Use a U.S. case with structured parts and a product family.",
  },
  compare_target_countries: {
    input: { case_id: caseId, case_access_key: accessKey, targets: ["Thailand", "Vietnam"] },
    output: { targets: [{ target: "Thailand", rank: 1 }, { target: "Vietnam", rank: 2 }], disclaimer },
  },
  search_rulings: {
    input: { query: "heat gun", before: "2026-06-01", limit: 3 },
    output: { rulings: [{ id: rulingId, origin: "China" }] },
  },
  get_ruling: { input: { ruling_id: rulingId }, output: rulingPreview },
  get_duty_rates: {
    input: { hts: "8516.79.0000", country: "Thailand" },
    output: { hts: "8516.79.0000", rates: [{ origin: "Thailand", unverified: true }] },
  },
  get_case: { input: { case_id: caseId, case_access_key: accessKey }, output: casePreview },
  list_cases: {
    input: { case_access_key: accessKey },
    output: { cases: [{ id: caseId, display_name: "Heat gun", predicted_origin: "China", step: "origin" }] },
  },
  export_ruling_request_draft: {
    input: { case_id: caseId, case_access_key: accessKey, format: "markdown" },
    output: { format: "markdown", content: "Draft request for a country-of-origin ruling.", disclaimer },
  },
  create_broker_review_link: {
    input: { case_id: caseId, case_access_key: accessKey, expires_in_days: 7 },
    output: { review_path: "/review#sample-token", review: { status: "pending" } },
  },
  get_broker_review_status: {
    input: { case_id: caseId, case_access_key: accessKey },
    output: { reviews: [{ status: "pending", decisions: [] }] },
  },
  suggest_part_hts: {
    input: { product },
    output: { parts: [{ name: "Motor", candidates: [{ hts: "8501.10", source: "model" }] }] },
  },
  check_rcep_preference: {
    input: { hs: "4412.31", produced_in: "Vietnam" },
    output: { outcome: "undetermined", regime: "rcep_preferential", reasons: ["Material details are needed."] },
  },
  check_atiga_preference: {
    input: { hs: "8516.79", produced_in: "Thailand" },
    output: { outcome: "undetermined", regime: "atiga_preferential", reasons: ["Material details are needed."] },
  },
  check_canada_marking: {
    input: { good_hts: "6301.30", country: "Mexico", materials: [{ hts: "5205.11", origin: "United States" }] },
    output: {
      jurisdiction: "ca",
      label: "Rules check only — no accuracy figure yet (too few published rulings to test against)",
      result: { status: "undetermined" },
      note: "Canada marking review. Not a ruling.",
    },
  },
  check_usmca_origin_rule: {
    input: { destination: "US", regime: "usmca", good_hs: "8202.31", rvc_method: "transaction_value", transaction_value: "100", vnm: "40" },
    output: { status: "needs_information", regime: "usmca", missing_facts: [{ field: "profile.simple_goods_confirmed" }] },
  },
  check_eu_origin: {
    input: { good_hts: "8527.13", country: "Malaysia", materials: [{ hts: "8534.00", origin: "China" }] },
    output: {
      jurisdiction: "eu",
      label: "Rules check only — no accuracy figure (no published origin decisions with their facts to test against)",
      result: { status: "decided", origin: "Malaysia", basis: "Art. 32 DA; Delegated Regulation (EU) 2015/2446, Annex 22-01, 8527" },
    },
  },
  check_uk_origin: {
    input: { good_hts: "8471.30", country: "Vietnam", materials: [{ hts: "8473.30", origin: "China" }] },
    output: {
      jurisdiction: "uk",
      label: "Rules check only — no accuracy figure (no published origin rulings to test against)",
      result: { status: "needs_judgement", basis: "Taxation (Cross-border Trade) Act 2018 s. 17(3)" },
    },
  },
  get_evidence_report: {
    input: { case_id: caseId },
    output: {
      separate: "These checks answer different legal questions. Each stands on its own; they are not combined into one answer or score.",
      checks: [
        { id: "us_origin", status: "answered", outcome: "Likely origin: Malaysia", method: "model" },
        { id: "eu_origin", status: "needs_information", outcome: "Not decided", missing: [{ label: "Value share of tuner", evidence: "The supplier's bill of materials with values, and the good's ex-works price" }] },
        { id: "uk_origin", status: "needs_judgement", outcome: "Rule not modelled: needs a substantial-transformation judgement" },
      ],
    },
  },
  save_case_answers: {
    input: { case_id: caseId, check: "family", expected_updated_at: "", family_answers: { cells_made: { country: "South Korea" } } },
    output: {
      family_facts: { source: "user-supplied", family: "power_supplies_chargers", answers: { cells_made: { country: "South Korea" } } },
      family_intake: {
        status: "missing_information",
        questions: [{ id: "pack_work", kind: "yes_no", state: "missing", question: "Is the pack's work only welding the cells and fitting the BMS?", evidence: "Production routing or traveller for pack assembly" }],
      },
    },
  },
};

export const apiBase = "https://undelabs.dev/api";
const api = apiBase;

function curl(method: "GET" | "POST", path: string, body?: Record<string, unknown>, needsKey = true) {
  const args = [`curl -X ${method} "${api}${path}"`];
  if (needsKey) args.push(`  -H "${keyHeader}"`);
  if (body) {
    args.push('  -H "Content-Type: application/json"', `  -d '${JSON.stringify(body)}'`);
  }
  return args.join(" \\\n");
}

export const endpoints = {
  predict: {
    label: "POST /v1/cases/predict",
    status: "201",
    command: curl("POST", "/v1/cases/predict", caseRequest),
    output: casePreview,
    note: "",
  },
  plan: {
    label: "POST /v1/cases/{id}/plan",
    status: "200",
    command: curl("POST", "/v1/cases/$CASE_ID/plan", { target: "Thailand" }),
    output: planPreview,
    note: "Set CASE_ID to your structured U.S. case.",
  },
  ruling: {
    label: "GET /v1/rulings/{id}",
    status: "200",
    command: curl("GET", `/v1/rulings/${rulingId}`, undefined, false),
    output: rulingPreview,
    note: "Public CBP ruling lookup. API key optional.",
  },
} as const;

// What each input field means, in plain words, for the "What you send"
// tables. Keyed by the field name the API uses.
export const fieldInfo: Record<string, string> = {
  facts: "What the product is, each part, where each part is made, and where it is put together. 20 to 12,000 characters.",
  date: "Only decisions from before this date are used. YYYY-MM-DD. Default: today.",
  jurisdiction: "The market the goods enter. Default: us.",
  product: "A parts list: the product name and each part with where it is made.",
  files: "Photos or scanned PDFs, as base64 with their type. Up to about 8 MB in total.",
  case_id: "The case ID you got back from predict_origin.",
  case_access_key: "Only without an API key: the key predict_origin gave you for this case. Keep it private.",
  target_country: "The country you want the likely origin to become.",
  target: "The country you want the likely origin to become.",
  targets: "2 to 4 countries to compare.",
  query: "Words to search for, like a product name.",
  q: "Words to search for, like a product name.",
  before: "Only decisions from before this date. YYYY-MM-DD.",
  limit: "How many results to return at most.",
  ruling_id: "The decision number, like N328954.",
  hts: "A U.S. tariff code (HTS), like 8516.79.0000.",
  hs: "The good’s tariff code (HS), like 4412.31.",
  country: "The country the goods come from.",
  produced_in: "The country where the good is made.",
  format: "The draft’s format, for example markdown.",
  expires_in_days: "How many days the link works.",
  good_hts: "The finished good’s tariff code.",
  good_hs: "The finished good’s tariff code.",
  materials: "The parts, each with its tariff code and where it comes from.",
  destination: "The country the goods go to.",
  regime: "The trade deal to check, for example usmca.",
  rvc_method: "How to count the regional value: transaction_value or net_cost.",
  transaction_value: "The good’s price, for the value count.",
  vnm: "The value of parts that do not come from the trade deal’s countries.",
  check: "Which check the answers are for, for example family.",
  expected_updated_at: "The case’s last change time you read. Leave empty on a first save.",
  family_answers: "Your answers to the case’s follow-up questions.",
};

// The route's request, built from the MCP tool's example. IDs move into the
// path; the anonymous case access key is an MCP detail and is left out.
export function restExample(e: Endpoint) {
  const example = e.tool ? toolExamples[e.tool] : undefined;
  const { case_id: _id, case_access_key: _key, ...rest } = (e.body ?? example?.input ?? {}) as Record<string, unknown>;
  void _id;
  void _key;
  const path = e.path.replace("{id}", e.path.startsWith("/v1/rulings") ? "N328954" : "$CASE_ID");
  const lines = [`curl -X ${e.method} "${apiBase}${path}${e.method === "GET" && Object.keys(rest).length ? "?" + new URLSearchParams(Object.entries(rest).map(([k, v]) => [k, String(v)])).toString() : ""}"`];
  if (e.needsKey !== false) lines.push(`  -H "${keyHeader}"`);
  const body = e.method === "POST" || e.method === "PUT" ? rest : undefined;
  if (body && Object.keys(body).length) {
    lines.push('  -H "Content-Type: application/json"', `  -d '${JSON.stringify(body)}'`);
  }
  return {
    command: lines.join(" \\\n"),
    body,
    // MCP-only fields (the anonymous case access key) are not in REST answers.
    output: example?.output && Object.fromEntries(Object.entries(example.output).filter(([k]) => k !== "case_access_key")),
    status: e.status ?? (e.method === "DELETE" ? "204" : "200"),
  };
}
