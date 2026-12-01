package enforce

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestRequestSnapshotPreservesPartsBytesAndTypedContainers(t *testing.T) {
	raw := json.RawMessage(`{"value":12345678901234567890.10}`)
	typed := map[string][]string{"labels": {"Output", "Value"}}
	req := llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Parts: []llm.Part{{MIMEType: "image/png", Data: []byte("original pixels")}}, ToolCalls: []llm.ToolCall{{ID: "call", Name: "read", Args: []byte(`{"a":1}`), Signature: []byte{1, 2, 3}}}}}, JSONSchema: map[string]any{"default": typed, "enum": []int64{1234567890123456789, 2}, "examples": raw}}
	copy, e := snapshotRequest(req)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(copy, req) {
		t.Fatal("snapshot changed request types/bytes or omitted Parts")
	}
	typed["labels"][0] = "mutated"
	req.Messages[0].Parts[0].Data[0] = 'x'
	req.Messages[0].ToolCalls[0].Args[0] = 'x'
	req.Messages[0].ToolCalls[0].Signature[0] = 9
	raw[0] = 'x'
	if copy.JSONSchema["default"].(map[string][]string)["labels"][0] != "Output" || string(copy.Messages[0].Parts[0].Data) != "original pixels" || string(copy.Messages[0].ToolCalls[0].Args) != `{"a":1}` || copy.Messages[0].ToolCalls[0].Signature[0] != 1 || copy.JSONSchema["examples"].(json.RawMessage)[0] != '{' {
		t.Fatal("typed map/slice, raw data or protocol bytes retained alias")
	}
}

func TestRequestSnapshotRejectsUnsupportedAndBoundedShapes(t *testing.T) {
	cycle := map[string]any{}
	cycle["self"] = cycle
	for _, value := range []any{new(string), func() {}, make(chan string), complex(1, 2), map[int]string{1: "x"}, []byte("opaque"), math.NaN(), cycle} {
		req := llm.Request{JSONSchema: map[string]any{"default": value}}
		if _, e := snapshotRequest(req); e == nil {
			t.Fatalf("unsupported mutable/invalid value accepted: %T", value)
		}
	}
}
