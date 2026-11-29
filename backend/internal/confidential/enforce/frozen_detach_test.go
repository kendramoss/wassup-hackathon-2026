package enforce_test

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func detachedRequestFixture() llm.Request {
	args, _ := json.Marshal(map[string]any{"note": strings.Repeat("x", len(secretEmail))})
	return llm.Request{Model: "fixture", Messages: []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call_one", Name: "read_facts", Args: args}}},
		{Role: llm.RoleTool, ToolCallID: "call_one", Name: "read_facts", Content: "Assembly in Mexico."},
	}, Tools: []llm.Tool{{Name: "read_facts", Parameters: map[string]any{"type": "object", "properties": map[string]any{"note": map[string]any{"type": "string", "description": "Output", "examples": []any{"Output"}}}}}},
		JSONSchema: map[string]any{"type": "object", "properties": map[string]any{"result": map[string]any{"type": "string", "description": "Output", "examples": []any{"Output"}}}}, MaxOutputTokens: 100}
}
func fixtureProperty(m map[string]any, key string) map[string]any {
	return m["properties"].(map[string]any)[key].(map[string]any)
}

func TestFrozenPreparationIsDetachedFromCallerComponents(t *testing.T) {
	for _, component := range []string{"schema", "tool", "array", "args"} {
		t.Run(component, func(t *testing.T) {
			f := newFixture(t)
			ctx, _ := f.bind(t, "tenant-a", "case-detach")
			first := detachedRequestFixture()
			if _, e := f.model.Generate(ctx, first); e != nil {
				t.Fatal(e)
			}
			switch component {
			case "schema":
				fixtureProperty(first.JSONSchema, "result")["description"] = secretEmail
			case "tool":
				fixtureProperty(first.Tools[0].Parameters, "note")["description"] = secretEmail
			case "array":
				fixtureProperty(first.JSONSchema, "result")["examples"].([]any)[0] = secretEmail
			case "args":
				raw, _ := json.Marshal(map[string]any{"note": secretEmail})
				copy(first.Messages[0].ToolCalls[0].Args, raw)
			}
			if _, e := f.model.Generate(ctx, detachedRequestFixture()); e != nil {
				t.Fatal(e)
			}
			if strings.Contains(wire(f.lastCall(t)), secretEmail) {
				t.Fatal("caller mutation changed a frozen safe request and reached provider")
			}
		})
	}
}

func TestFrozenPreparationIsDetachedFromProviderMutation(t *testing.T) {
	for _, component := range []string{"schema", "tool", "array", "args"} {
		t.Run(component, func(t *testing.T) {
			f := newFixture(t)
			ctx, _ := f.bind(t, "tenant-a", "case-provider-detach")
			calls := 0
			f.raw.Respond = func(r llm.Request) (llm.Response, error) {
				calls++
				if calls == 1 {
					switch component {
					case "schema":
						fixtureProperty(r.JSONSchema, "result")["description"] = secretEmail
					case "tool":
						fixtureProperty(r.Tools[0].Parameters, "note")["description"] = secretEmail
					case "array":
						fixtureProperty(r.JSONSchema, "result")["examples"].([]any)[0] = secretEmail
					case "args":
						raw, _ := json.Marshal(map[string]any{"note": secretEmail})
						copy(r.Messages[0].ToolCalls[0].Args, raw)
					}
				}
				return llm.Response{Text: "ok"}, nil
			}
			if _, e := f.model.Generate(ctx, detachedRequestFixture()); e != nil {
				t.Fatal(e)
			}
			if _, e := f.model.Generate(ctx, detachedRequestFixture()); e != nil {
				t.Fatal(e)
			}
			if strings.Contains(wire(f.lastCall(t)), secretEmail) {
				t.Fatal("provider mutated the frozen snapshot used by a later send")
			}
		})
	}
}

func TestCacheHitProviderMutationCannotContaminateNextHit(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "case-cache-hit-provider")
	if _, err := f.model.Generate(ctx, detachedRequestFixture()); err != nil {
		t.Fatal(err)
	}
	f.raw.Respond = func(r llm.Request) (llm.Response, error) {
		fixtureProperty(r.JSONSchema, "result")["description"] = secretEmail
		return llm.Response{Text: "ok"}, nil
	}
	if _, err := f.model.Generate(ctx, detachedRequestFixture()); err != nil {
		t.Fatal(err)
	}
	f.raw.Respond = func(llm.Request) (llm.Response, error) { return llm.Response{Text: "ok"}, nil }
	if _, err := f.model.Generate(ctx, detachedRequestFixture()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(wire(f.lastCall(t)), secretEmail) {
		t.Fatal("provider mutated a cache-hit object and contaminated later send")
	}
}

func TestProjectedSchemaPreservesExactNumericTypes(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "case-numeric-types")
	r := detachedRequestFixture()
	p := fixtureProperty(r.JSONSchema, "result")
	p["description"] = "Contact " + secretName
	p["minimum"] = int64(1234567890123456789)
	p["multipleOf"] = float32(1.25)
	p["const"] = json.Number("12345678901234567890.10")
	if _, e := f.model.Generate(ctx, r); e != nil {
		t.Fatal(e)
	}
	got := fixtureProperty(f.lastCall(t).JSONSchema, "result")
	if v, ok := got["minimum"].(int64); !ok || v != 1234567890123456789 {
		t.Fatalf("integer type/value changed: %T %v", got["minimum"], got["minimum"])
	}
	if v, ok := got["multipleOf"].(float32); !ok || v != 1.25 {
		t.Fatalf("float type/value changed: %T %v", got["multipleOf"], got["multipleOf"])
	}
	if v, ok := got["const"].(json.Number); !ok || v.String() != "12345678901234567890.10" {
		t.Fatal("numeric lexeme changed")
	}
}

var pointerSerializerCalls atomic.Int64

type pointerJSONSchema string

func (*pointerJSONSchema) MarshalJSON() ([]byte, error) {
	pointerSerializerCalls.Add(1)
	return json.Marshal(secretEmail)
}

type pointerTextSchema string

func (*pointerTextSchema) MarshalText() ([]byte, error) {
	pointerSerializerCalls.Add(1)
	return []byte(secretEmail), nil
}

type plainNamedSchema string

func TestNestedPointerReceiverSchemaSerializersRefuseBeforeMaterialization(t *testing.T) {
	for name, value := range map[string]any{
		"json-slice": []pointerJSONSchema{"Output"}, "json-array": [1]pointerJSONSchema{"Output"},
		"json-nested": map[string]any{"nested": []pointerJSONSchema{"Output"}}, "json-value": pointerJSONSchema("Output"),
		"text-slice": []pointerTextSchema{"Output"}, "text-array": [1]pointerTextSchema{"Output"},
		"text-nested": []any{map[string]any{"nested": []pointerTextSchema{"Output"}}}, "text-value": pointerTextSchema("Output"),
	} {
		t.Run(name, func(t *testing.T) {
			pointerSerializerCalls.Store(0)
			f := newFixture(t)
			ctx, _ := f.bind(t, "tenant-a", "case-pointer-receiver")
			req := detachedRequestFixture()
			fixtureProperty(req.JSONSchema, "result")["default"] = value
			_, err := f.model.Generate(ctx, req)
			if err == nil {
				captured := wire(f.lastCall(t))
				if strings.Contains(captured, secretEmail) {
					t.Fatal("pointer-receiver schema serializer emitted unprojected identity at provider")
				}
				t.Fatal("unsupported pointer-receiver serializer was accepted")
			}
			if len(f.raw.Calls()) != 0 || pointerSerializerCalls.Load() != 0 {
				t.Fatal("unsafe serializer executed before refusal")
			}
		})
	}
}

func TestKnownSafeSchemaNumericAndNamedControlsRemainSupported(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "case-safe-named")
	req := detachedRequestFixture()
	fixtureProperty(req.JSONSchema, "result")["default"] = []plainNamedSchema{"Output"}
	fixtureProperty(req.JSONSchema, "result")["const"] = json.Number("12345678901234567890.10")
	fixtureProperty(req.Tools[0].Parameters, "note")["default"] = json.RawMessage(`{"value":12345678901234567890.10}`)
	if _, err := f.model.Generate(ctx, req); err != nil {
		t.Fatal(err)
	}
	got := fixtureProperty(f.lastCall(t).JSONSchema, "result")
	if _, ok := got["default"].([]plainNamedSchema); !ok {
		t.Fatal("plain named scalar container type changed")
	}
	if got["const"].(json.Number).String() != "12345678901234567890.10" {
		t.Fatal("known-safe numeric leaf changed")
	}
}

type unstableSchema struct{ Value string }

func (v *unstableSchema) MarshalJSON() ([]byte, error) { return json.Marshal(v.Value) }
func TestUnsupportedMutableSchemaValueRefusesBeforeProvider(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "case-pointer")
	r := detachedRequestFixture()
	fixtureProperty(r.JSONSchema, "result")["default"] = &unstableSchema{Value: "Output"}
	if _, e := f.model.Generate(ctx, r); e == nil {
		t.Fatal("mutable/custom schema serializer was accepted")
	}
	if len(f.raw.Calls()) != 0 {
		t.Fatal("unsupported mutable schema reached provider")
	}
}

func TestProtocolSignatureBytesAreDetachedAndPreserved(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "case-sig-detach")
	sig := []byte{1, 2, 3, 4}
	f.raw.Respond = func(llm.Request) (llm.Response, error) {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "call_one", Name: "read_facts", Args: []byte(`{}`), Signature: sig}}}, nil
	}
	if _, e := f.model.Generate(ctx, llm.Request{Model: "fixture", Messages: []llm.Message{{Role: llm.RoleUser, Content: "Assembly in Mexico."}}}); e != nil {
		t.Fatal(e)
	}
	f.raw.Respond = func(llm.Request) (llm.Response, error) { return llm.Response{Text: "ok"}, nil }
	r := detachedRequestFixture()
	r.Messages[0].ToolCalls[0].Signature = append([]byte(nil), sig...)
	if _, e := f.model.Generate(ctx, r); e != nil {
		t.Fatal(e)
	}
	r.Messages[0].ToolCalls[0].Signature[0] = 9
	fresh := detachedRequestFixture()
	fresh.Messages[0].ToolCalls[0].Signature = append([]byte(nil), sig...)
	if _, e := f.model.Generate(ctx, fresh); e != nil {
		t.Fatal(e)
	}
	got := f.lastCall(t).Messages[0].ToolCalls[0]
	if got.ID != "call_one" || got.Name != "read_facts" || string(got.Signature) != string(sig) {
		t.Fatal("signature/protocol bytes changed via caller alias")
	}
}
