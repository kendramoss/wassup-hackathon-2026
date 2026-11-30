// The REST endpoints shown on /technical/developers/rest. Paths, methods and
// rate classes follow docs/api/openapi.yaml and docs/api/SECURITY.md; the
// test in scripts/developers-copy.test.mjs checks every path is in OpenAPI.
import type { RateClass, ToolName } from "./catalog";

export type Method = "GET" | "POST" | "PUT" | "DELETE";

export type Endpoint = {
  method: Method;
  path: string;
  group: string;
  rate: RateClass;
  summary: string;
  /** The MCP tool that runs this route, when there is one. */
  tool?: ToolName;
  /** False for public lookups that work without a key. */
  needsKey?: boolean;
  /** Request body or query, when it differs from the tool's example. */
  body?: Record<string, unknown>;
  status?: string;
};

export const restGroups = ["Cases", "Plans and drafts", "Products", "Decisions and tax", "Rules checks", "Account"] as const;

export const restEndpoints: Endpoint[] = [
  { method: "POST", path: "/v1/cases/predict", group: "Cases", rate: "light", tool: "predict_origin", status: "201",
    summary: "Check a product. You get the likely origin back, and the product is saved as a case." },
  { method: "GET", path: "/v1/cases", group: "Cases", rate: "basic", tool: "list_cases", summary: "List the cases you can see, with the demo cases first." },
  { method: "GET", path: "/v1/cases/{id}", group: "Cases", rate: "basic", tool: "get_case", summary: "Open one case with its answer and its latest plan." },
  { method: "DELETE", path: "/v1/cases/{id}", group: "Cases", rate: "basic", summary: "Delete a case you own." },
  { method: "POST", path: "/v1/cases/{id}/answers", group: "Cases", rate: "light", summary: "Answer the case’s follow-up questions. The case is checked again." },
  { method: "GET", path: "/v1/cases/{id}/evidence-report", group: "Cases", rate: "basic", tool: "get_evidence_report", summary: "Every check on the case, each one on its own." },
  { method: "POST", path: "/v1/cases/{id}/ask", group: "Cases", rate: "light", summary: "Ask a question about the case in plain words." },
  { method: "POST", path: "/v1/cases/{id}/watch", group: "Cases", rate: "light", summary: "Check the case again with every past decision known today." },

  { method: "POST", path: "/v1/cases/{id}/plan", group: "Plans and drafts", rate: "heavy", tool: "plan_production_moves", body: { target: "Thailand" },
    summary: "Find which production steps to move so the likely origin becomes the target. It can take a few minutes." },
  { method: "POST", path: "/v1/cases/{id}/plan/estimate", group: "Plans and drafts", rate: "light", summary: "See the time and cost of a plan before you run it. No model call." },
  { method: "POST", path: "/v1/cases/{id}/compare-targets", group: "Plans and drafts", rate: "heavy", tool: "compare_target_countries", summary: "Run a plan for 2 to 4 target countries and rank them." },
  { method: "POST", path: "/v1/cases/{id}/scenarios", group: "Plans and drafts", rate: "light", summary: "Check 1 to 3 other production setups side by side." },
  { method: "POST", path: "/v1/cases/{id}/export", group: "Plans and drafts", rate: "basic", tool: "export_ruling_request_draft", summary: "Write a draft request for an official origin ruling." },

  { method: "POST", path: "/v1/products/extract", group: "Products", rate: "light", tool: "extract_product", summary: "Turn a text description into a parts list. Nothing is saved." },
  { method: "POST", path: "/v1/sources/{source}/extract", group: "Products", rate: "light", tool: "extract_product_from_media", summary: "Read the draft parts list of a file you uploaded in the application. The source ID goes in the path." },
  { method: "POST", path: "/v1/products/import", group: "Products", rate: "light", summary: "Turn a CSV or Excel parts list into a product." },
  { method: "POST", path: "/v1/products/parts-hts-suggest", group: "Products", rate: "light", tool: "suggest_part_hts", summary: "Suggest up to 3 tariff codes for each part." },

  { method: "GET", path: "/v1/rulings", group: "Decisions and tax", rate: "lookup", tool: "search_rulings", needsKey: false, body: { q: "heat gun", before: "2026-06-01", limit: 3 }, summary: "Search past U.S. Customs (CBP) decisions by keyword." },
  { method: "GET", path: "/v1/rulings/{id}", group: "Decisions and tax", rate: "basic", tool: "get_ruling", needsKey: false, body: {}, summary: "Read one past decision, with its public link." },
  { method: "GET", path: "/v1/duty-rates", group: "Decisions and tax", rate: "basic", tool: "get_duty_rates", needsKey: false, body: { hts: "8516.79.0000" }, summary: "Get the U.S. import tax rates for a tariff code." },
  { method: "GET", path: "/v1/jurisdictions", group: "Decisions and tax", rate: "basic", summary: "List the markets a case can name, and which ones get a full answer." },

  { method: "POST", path: "/v1/rules/eu-origin", group: "Rules checks", rate: "basic", tool: "check_eu_origin", summary: "Check the EU origin rules. No model call." },
  { method: "POST", path: "/v1/rules/uk-origin", group: "Rules checks", rate: "basic", tool: "check_uk_origin", summary: "Check the UK origin rules. No model call." },
  { method: "POST", path: "/v1/rules/canada-marking", group: "Rules checks", rate: "basic", tool: "check_canada_marking", summary: "Check Canada’s “made in” marking rules. No model call." },
  { method: "POST", path: "/v1/usmca/check", group: "Rules checks", rate: "basic", tool: "check_usmca_origin_rule", needsKey: false, summary: "Check the USMCA trade deal rule. No model call." },
  { method: "POST", path: "/v1/rcep/check", group: "Rules checks", rate: "basic", tool: "check_rcep_preference", needsKey: false, summary: "Check the RCEP trade deal rule. No model call." },
  { method: "POST", path: "/v1/atiga/check", group: "Rules checks", rate: "basic", tool: "check_atiga_preference", summary: "Check the ATIGA (ASEAN) trade deal rule. No model call." },

  { method: "POST", path: "/v1/api-keys", group: "Account", rate: "basic", summary: "Make an API key. Needs a signed-in Google account, not a key." },
  { method: "GET", path: "/v1/api-keys", group: "Account", rate: "basic", summary: "List your API keys, without their secrets." },
  { method: "DELETE", path: "/v1/api-keys/{id}", group: "Account", rate: "basic", summary: "Turn one of your keys off for good." },
  { method: "GET", path: "/v1/status", group: "Account", rate: "basic", summary: "See whether the service is working." },
];

export const endpointId = (e: Pick<Endpoint, "method" | "path">) =>
  `${e.method.toLowerCase()}-${e.path.replace(/^\/v1\//, "").replace(/[{}]/g, "").replace(/[^a-z0-9]+/gi, "-")}`;

/** The short name shown as the title, such as /predict or /watch. The full
 *  path stays underneath. Keeps /cases/{id} whole so it never reads "/{id}". */
export function shortPath(path: string) {
  const p = path.replace(/^\/v1/, "");
  const rest = p.replace(/^\/(cases(\/\{id\})?|products|rules)(?=\/)/, "").replace(/\/check$/, "");
  return rest && rest !== "/{id}" ? rest : p;
}
