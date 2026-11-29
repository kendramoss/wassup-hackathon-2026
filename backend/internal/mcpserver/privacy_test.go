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
func TestProtectedValueOverlapDoesNotManufacturePrivateURLFragments(t *testing.T) {
	p := &protectedCall{values: []string{"N350001", "https://rulings.cbp.gov/ruling/N350001"}}
	if strings.TrimSpace(p.untrusted("https://rulings.cbp.gov/ruling/N350001")) != "" {
		t.Fatal("short protected atom masked a longer protected value")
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
func TestFinalPrivacyDetectorAllowsFixedToolDisclaimer(t *testing.T) {
	d, e := finalDetector().Detect(context.Background(), Disclaimer, confidential.NewInventory())
	if e != nil || len(d.Spans) > 0 {
		t.Fatalf("fixed disclaimer flagged: %+v %v", d, e)
	}
}
func TestPrivateMediaSchemaAcceptsOnlyUploadReference(t *testing.T) {
	s := tools{privateViews: true}.mediaSchema()
	if s.Properties["files"] != nil || s.Properties["source_id"] == nil {
		t.Fatal("private media tool still accepts original files")
	}
}
