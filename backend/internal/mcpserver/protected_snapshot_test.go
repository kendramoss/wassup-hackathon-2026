package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type changingMarshaler struct{ calls atomic.Int32 }

func (c *changingMarshaler) MarshalJSON() ([]byte, error) {
	if c.calls.Add(1) == 1 {
		return []byte(`{"id":"case_opaque","company":"[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]","country":"Thailand","amount":12345678901234567890.10}`), nil
	}
	return []byte(`{"id":"case_opaque","company":"[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]","country":"Thailand","amount":12345678901234567890.10,"Contact":"Tarquin Oddleigh"}`), nil
}

func TestToolRendererPublishesOnlyTheValidatedSnapshot(t *testing.T) {
	proofValue := map[string]any{"id": "case_opaque", "company": "[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]", "country": "Thailand"}
	m := &changingMarshaler{}
	h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		p := ctx.Value(protectedCallKey{}).(*protectedCall)
		p.record(map[string]any{"id": "case_opaque", "company": "[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]", "country": "Thailand", "amount": json.Number("12345678901234567890.10")})
		_ = proofValue
		return &mcp.CallToolResult{StructuredContent: m}, nil
	})
	r, e := h(context.Background(), "tools/call", &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "get_case"}})
	if e != nil {
		t.Fatal(e)
	}
	tool := r.(*mcp.CallToolResult)
	if tool.IsError {
		t.Fatal("legitimate stable-first result refused")
	}
	raw, _ := json.Marshal(tool)
	if strings.Contains(string(raw), "Tarquin") || strings.Contains(string(raw), "Contact") {
		t.Fatal("callback was serialized again after validation; unprojected identity reached model")
	}
	if m.calls.Load() != 1 {
		t.Fatalf("callback serialized %d times", m.calls.Load())
	}
	structured, _ := json.Marshal(tool.StructuredContent)
	text := tool.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(string(structured), "12345678901234567890.10") || !strings.Contains(text, "12345678901234567890.10") {
		t.Fatalf("exact number not preserved: %s | %s", structured, text)
	}
	if !strings.Contains(text, string(structured)) {
		t.Fatal("text and structured channels disagree")
	}
}

func TestToolSnapshotIsDetachedFromLaterCallbackMutation(t *testing.T) {
	value := map[string]any{"id": "case_opaque", "company": "[COMPANY_aaaaaaaaaaaaaaaaaaaaaaaaaa]"}
	h := protectMethods(func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		ctx.Value(protectedCallKey{}).(*protectedCall).record(value)
		return &mcp.CallToolResult{StructuredContent: value}, nil
	})
	r, _ := h(context.Background(), "tools/call", &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "get_case"}})
	value["company"] = "Tarquin Oddleigh"
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "Tarquin") {
		t.Fatal("published result aliases callback-owned object")
	}
}
