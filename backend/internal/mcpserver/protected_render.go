package mcpserver

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Only this closed server-owned renderer constructs protected text. It never
// accepts handler text, request arguments, format strings or literals from users.
func renderProtectedTool(name string, value any) (*mcp.CallToolResult, bool) {
	switch name {
	case "predict_origin", "extract_product", "extract_product_from_media", "plan_production_moves", "compare_target_countries", "search_rulings", "get_ruling", "get_duty_rates", "get_case", "list_cases", "export_ruling_request_draft", "get_broker_review_status", "suggest_part_hts", "check_rcep_preference", "check_canada_marking", "check_usmca_origin_rule", "check_eu_origin", "check_uk_origin", "get_evidence_report", "save_case_answers", "check_atiga_preference", "check_akfta_preference", "check_acfta_preference", "check_adcvd_exposure":
	default:
		return nil, false
	}
	// value is the detached canonical snapshot already validated by the gate.
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > 1<<20 {
		return nil, false
	}
	projected := value
	object, _ := projected.(map[string]any)
	summary := "Prepared result."
	switch name {
	case "predict_origin":
		prediction, _ := object["prediction"].(map[string]any)
		origin, _ := prediction["origin_country"].(string)
		id, _ := object["id"].(string)
		if origin != "" {
			summary = fmt.Sprintf("Likely origin: %s. Case id: %s.", origin, id)
		} else {
			summary = "Prepared origin assessment."
		}
	case "get_case":
		if id, ok := object["id"].(string); ok {
			summary = "Saved case: " + id + "."
		}
	case "extract_product", "extract_product_from_media":
		summary = "Prepared product draft. Check the parts, countries and missing values."
	case "plan_production_moves", "compare_target_countries":
		summary = "Prepared production-move results."
	}
	// The compact JSON gives text-only clients the complete protected result,
	// without trusting a tool callback's independently formatted summary.
	text := summary + "\n" + string(raw) + "\n\n" + Disclaimer
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, StructuredContent: projected}, true
}
func renderProtectedResource(uri string, snapshot []byte) (*mcp.ReadResourceResult, bool) {
	var projected map[string]any
	if len(snapshot) > 1<<20 || json.Unmarshal(snapshot, &projected) != nil {
		return nil, false
	}
	if uri != "unde://demos" {
		id, ok := projected["id"].(string)
		if !ok || id == "" || len(id) > 64 || strings.ContainsAny(id, "/?!#") || uri != "unde://demos/"+id {
			return nil, false
		}
	}
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(snapshot)}}}, true
}
