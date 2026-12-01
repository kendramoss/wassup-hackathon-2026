package enforce_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// Server-authored text (system prompt, fixed tool definitions) is not subject
// to the untyped-tabular refusal; every message, tool result and tool call
// argument is.
func TestTabularRefusalCoversEveryCarrierOfCaseOrModelContent(t *testing.T) {
	csv := "Part,Approved Supplier,Qty\nHousing,Bellweather Ostrander,4\nGasket,Tarquin Oddleigh,5\n"
	system := "List the parts, one per entry. A supplier, a contact, a vendor: never copy them."
	cases := map[string]llm.Request{
		"user message":   {Model: "fixture", Messages: []llm.Message{{Role: llm.RoleUser, Content: csv}}},
		"tool result":    {Model: "fixture", Messages: []llm.Message{{Role: llm.RoleUser, Content: "go"}, {Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call_1", Name: "lookup"}}}, {Role: llm.RoleTool, Name: "lookup", ToolCallID: "call_1", Content: csv}}},
		"model reply":    {Model: "fixture", Messages: []llm.Message{{Role: llm.RoleUser, Content: "go"}, {Role: llm.RoleAssistant, Content: csv}, {Role: llm.RoleUser, Content: "again"}}},
		"tool arguments": {Model: "fixture", Messages: []llm.Message{{Role: llm.RoleUser, Content: "go"}, {Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call_1", Name: "lookup", Args: []byte(`{"table":` + jsonString(csv) + `}`)}}}}},
	}
	for name, req := range cases {
		f := newFixture(t)
		ctx, _ := f.bind(t, "tenant-a", "tabular-"+name[:4])
		_, err := f.model.Generate(ctx, req)
		if err == nil || !errors.Is(err, confidential.ErrTabularParty) {
			t.Errorf("%s: not refused as party table text: %v", name, err)
		}
		if n := len(f.raw.Calls()); n != 0 {
			t.Errorf("%s: %d provider calls", name, n)
		}
	}
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "tabular-sys")
	if _, err := f.model.Generate(ctx, llm.Request{Model: "fixture", System: system, Messages: []llm.Message{{Role: llm.RoleUser, Content: "Cotton from Vietnam."}}}); err != nil {
		t.Fatalf("a server-authored system prompt was refused: %v", err)
	}
	if n := len(f.raw.Calls()); n != 1 {
		t.Fatalf("expected one provider call, got %d", n)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
