package mcpserver

import (
	"context"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"strings"
	"testing"
)

func TestPrivateToolsRequireModelViewAndIsolatedAuthority(t *testing.T) {
	type authorityKey struct{}
	ctx := context.WithValue(context.Background(), authorityKey{}, "outer-admin")
	marked := false
	t0 := tools{privateViews: true, api: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(authorityKey{}) != nil {
			t.Fatal("outer privilege inherited")
		}
		marked = confidential.ModelAudience(r.Context())
		_, _ = w.Write([]byte(`{"name":"Wendell Quillfeather"}`))
	})}
	if _, e := t0.call(ctx, nil, apiCall{method: "GET", path: "/v1/cases"}); e == nil {
		t.Fatal("unmarked raw REST result accepted")
	}
	if !marked {
		t.Fatal("model marker absent after isolation")
	}
	t0.api = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Unde-Privacy-View", "model")
		_, _ = w.Write([]byte(`{"name":"[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]"}`))
	})
	if _, e := t0.call(ctx, nil, apiCall{method: "GET", path: "/v1/cases"}); e != nil {
		t.Fatal(e)
	}
}
func TestNewToolWithoutProtectedAPICallCannotReturnRawChannels(t *testing.T) {
	h := protectMethods(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Wendell Quillfeather"}}, StructuredContent: map[string]any{"name": "Wendell Quillfeather"}}, nil
	})
	result, err := h(context.Background(), "tools/call", nil)
	if err != nil {
		t.Fatal(err)
	}
	r := result.(*mcp.CallToolResult)
	if !r.IsError {
		t.Fatal("new raw tool output accepted")
	}
	if len(r.Content) != 1 || r.StructuredContent == nil {
		t.Fatal("both refusal channels required")
	}
}
func TestTrustedRendererKeepsWholePublicCitationValues(t *testing.T) {
	result, ok := renderProtectedTool("get_ruling", map[string]any{"id": "N350001", "url": "https://rulings.cbp.gov/ruling/N350001"})
	if !ok || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "https://rulings.cbp.gov/ruling/N350001") {
		t.Fatal("protected citation was fragmented")
	}
}
func TestProtectedAPICallDoesNotAuthorizeNewRawStructuredFields(t *testing.T) {
	h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		proof := ctx.Value(protectedCallKey{}).(*protectedCall)
		proof.record(map[string]any{"ok": true})
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Done."}}, StructuredContent: map[string]any{"new_field": "quietcopper"}}, nil
	})
	r, e := h(context.Background(), "tools/call", nil)
	if e != nil {
		t.Fatal(e)
	}
	if !r.(*mcp.CallToolResult).IsError {
		t.Fatal("new unprojected structured field escaped")
	}
}
func TestUnsafeResourceReturnsProtocolErrorNotAToolResult(t *testing.T) {
	h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		proof := ctx.Value(protectedCallKey{}).(*protectedCall)
		proof.record(map[string]any{"public": "ok"})
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "unde://case", Text: "Contact: Tarquin Oddleigh"}}}, nil
	})
	if result, e := h(context.Background(), "resources/read", nil); e == nil || result != nil {
		t.Fatal("unsafe resource returned non-resource success")
	}
}
func TestTrustedToolRendererRetainsFixedDisclaimer(t *testing.T) {
	result, ok := renderProtectedTool("predict_origin", map[string]any{"id": "case_opaque", "prediction": map[string]any{"origin_country": "Thailand"}})
	if !ok || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, Disclaimer) {
		t.Fatal("fixed disclaimer absent")
	}
}
func TestPrivateMediaSchemaAcceptsOnlyUploadReference(t *testing.T) {
	s := tools{privateViews: true}.mediaSchema()
	if s.Properties["files"] != nil || s.Properties["source_id"] == nil {
		t.Fatal("private media tool still accepts original files")
	}
}
