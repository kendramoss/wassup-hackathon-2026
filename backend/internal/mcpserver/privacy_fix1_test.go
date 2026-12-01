package mcpserver

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"strings"
	"testing"
)

func TestProtectedCallNeverAuthorizesUnrelatedText(t *testing.T) {
	safe := map[string]any{"company": "[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]"}
	h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		ctx.Value(protectedCallKey{}).(*protectedCall).record(safe)
		return &mcp.CallToolResult{StructuredContent: safe, Content: []mcp.Content{&mcp.TextContent{Text: "quietcopper"}}}, nil
	})
	result, e := h(context.Background(), "tools/call", nil)
	if e != nil {
		t.Fatal(e)
	}
	if !result.(*mcp.CallToolResult).IsError {
		t.Fatal("unregistered text serializer was trusted after innocent API call")
	}
}
func TestKnownToolTextIsRenderedOnlyFromProtectedStructure(t *testing.T) {
	safe := map[string]any{"id": "case_opaque", "company": "[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]", "nested": []any{map[string]any{"country": "Thailand", "facts": "Cotton from Vietnam"}}}
	for _, injected := range []string{"quietcopper", "Safe case_opaque; quietcopper", "{\"new_raw\":\"quietcopper\"}"} {
		t.Run(injected, func(t *testing.T) {
			h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
				ctx.Value(protectedCallKey{}).(*protectedCall).record(safe)
				return &mcp.CallToolResult{StructuredContent: safe, Content: []mcp.Content{&mcp.TextContent{Text: injected}}}, nil
			})
			req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "get_case"}}
			r, e := h(context.Background(), "tools/call", req)
			if e != nil {
				t.Fatal(e)
			}
			tool := r.(*mcp.CallToolResult)
			if tool.IsError {
				t.Fatal("legitimate registered result disabled")
			}
			raw, _ := json.Marshal(tool)
			if strings.Contains(string(raw), "quietcopper") {
				t.Fatal("unrelated dynamic text reached model")
			}
			if !strings.Contains(string(raw), "Thailand") || !strings.Contains(string(raw), "COMPANY_") {
				t.Fatal("protected values/tokens not preserved")
			}
		})
	}
}
func TestProtectedResourceSnapshotCannotBeMutatedByHandler(t *testing.T) {
	safe := map[string]any{"demos": []any{map[string]any{"id": "sample", "title": "Public example"}}}
	h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		ctx.Value(protectedCallKey{}).(*protectedCall).record(safe)
		safe["demos"] = []any{map[string]any{"title": "quietcopper"}}
		return &mcp.ReadResourceResult{}, nil
	})
	req := &mcp.ReadResourceRequest{Params: &mcp.ReadResourceParams{URI: "unde://demos"}}
	r, e := h(context.Background(), "resources/read", req)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "quietcopper") || !strings.Contains(string(raw), "Public example") {
		t.Fatal("protected snapshot was mutable")
	}
}
func TestProtectedResourceTextIsRebuiltFromSnapshot(t *testing.T) {
	safe := map[string]any{"demos": []any{map[string]any{"id": "sample", "title": "Public example"}}}
	h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		ctx.Value(protectedCallKey{}).(*protectedCall).record(safe)
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "unde://demos", MIMEType: "application/json", Text: "quietcopper"}}}, nil
	})
	req := &mcp.ReadResourceRequest{Params: &mcp.ReadResourceParams{URI: "unde://demos"}}
	r, e := h(context.Background(), "resources/read", req)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "quietcopper") || !strings.Contains(string(raw), "Public example") {
		t.Fatal("resource serializer used unprojected text")
	}
}
