package enforce

import (
	"encoding"
	"encoding/json"
	"math"
	"reflect"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type snapshotBudget struct{ nodes, bytes int }

var jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
var textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
var rawMessageType = reflect.TypeOf(json.RawMessage(nil))
var jsonNumberType = reflect.TypeOf(json.Number(""))

func hasSchemaSerializer(t reflect.Type) bool {
	pointer := reflect.PointerTo(t)
	return t.Implements(jsonMarshalerType) || t.Implements(textMarshalerType) || pointer.Implements(jsonMarshalerType) || pointer.Implements(textMarshalerType)
}

func (b *snapshotBudget) json(v reflect.Value, canonical bool, depth int) (reflect.Value, error) {
	b.nodes++
	if depth > 64 || b.nodes > 100000 || b.bytes > maxRequestBytes {
		return reflect.Value{}, errTooLarge
	}
	if !v.IsValid() {
		return reflect.Zero(reflect.TypeOf((*any)(nil)).Elem()), nil
	}
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return reflect.Zero(v.Type()), nil
		}
		return b.json(v.Elem(), canonical, depth+1)
	}
	if v.Type() == rawMessageType {
		raw := append(json.RawMessage(nil), v.Bytes()...)
		b.bytes += len(raw)
		if b.bytes > maxRequestBytes {
			return reflect.Value{}, errTooLarge
		}
		if canonical {
			decoded, e := decodeJSON(raw)
			if e != nil {
				return reflect.Value{}, errProtocol
			}
			return b.json(reflect.ValueOf(decoded), true, depth+1)
		}
		return reflect.ValueOf(raw), nil
	}
	if v.Type() == jsonNumberType {
		b.bytes += v.Len()
		if b.bytes > maxRequestBytes {
			return reflect.Value{}, errTooLarge
		}
		return v, nil
	}
	if hasSchemaSerializer(v.Type()) {
		return reflect.Value{}, errProtocol
	}
	switch v.Kind() {
	case reflect.String:
		b.bytes += v.Len()
		if b.bytes > maxRequestBytes {
			return reflect.Value{}, errTooLarge
		}
		if canonical {
			return reflect.ValueOf(v.String()), nil
		}
		return v, nil
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v, nil
	case reflect.Float32, reflect.Float64:
		if math.IsNaN(v.Float()) || math.IsInf(v.Float(), 0) {
			return reflect.Value{}, errProtocol
		}
		return v, nil
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String || hasSchemaSerializer(v.Type().Key()) {
			return reflect.Value{}, errProtocol
		}
		if v.IsNil() {
			if canonical {
				return reflect.ValueOf(map[string]any(nil)), nil
			}
			return reflect.Zero(v.Type()), nil
		}
		if canonical {
			out := make(map[string]any, v.Len())
			it := v.MapRange()
			for it.Next() {
				b.bytes += len(it.Key().String())
				child, e := b.json(it.Value(), true, depth+1)
				if e != nil {
					return reflect.Value{}, e
				}
				out[it.Key().String()] = child.Interface()
			}
			return reflect.ValueOf(out), nil
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		it := v.MapRange()
		for it.Next() {
			b.bytes += len(it.Key().String())
			child, e := b.json(it.Value(), false, depth+1)
			if e != nil {
				return reflect.Value{}, e
			}
			out.SetMapIndex(it.Key(), child)
		}
		return out, nil
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
			return reflect.Value{}, errProtocol
		}
		if v.Kind() == reflect.Slice && v.IsNil() {
			if canonical {
				return reflect.ValueOf([]any(nil)), nil
			}
			return reflect.Zero(v.Type()), nil
		}
		if canonical {
			out := make([]any, v.Len())
			for i := 0; i < v.Len(); i++ {
				child, e := b.json(v.Index(i), true, depth+1)
				if e != nil {
					return reflect.Value{}, e
				}
				out[i] = child.Interface()
			}
			return reflect.ValueOf(out), nil
		}
		var out reflect.Value
		if v.Kind() == reflect.Array {
			out = reflect.New(v.Type()).Elem()
		} else {
			out = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		}
		for i := 0; i < v.Len(); i++ {
			child, e := b.json(v.Index(i), false, depth+1)
			if e != nil {
				return reflect.Value{}, e
			}
			out.Index(i).Set(child)
		}
		return out, nil
	default:
		return reflect.Value{}, errProtocol
	}
}

func snapshotMap(m map[string]any, canonical bool, b *snapshotBudget) (map[string]any, error) {
	if m == nil {
		return nil, nil
	}
	v, e := b.json(reflect.ValueOf(m), canonical, 0)
	if e != nil {
		return nil, e
	}
	out, ok := v.Interface().(map[string]any)
	if !ok {
		return nil, errProtocol
	}
	return out, nil
}

func snapshotRequest(req llm.Request) (llm.Request, error) {
	out := req
	b := &snapshotBudget{}
	copyBytes := func(src []byte) []byte {
		if src == nil {
			return nil
		}
		b.bytes += len(src)
		return append([]byte{}, src...)
	}
	if req.Messages != nil {
		out.Messages = make([]llm.Message, len(req.Messages))
		for i, m := range req.Messages {
			out.Messages[i] = m
			if m.Parts != nil {
				out.Messages[i].Parts = make([]llm.Part, len(m.Parts))
				for j, p := range m.Parts {
					out.Messages[i].Parts[j] = llm.Part{MIMEType: p.MIMEType, Data: copyBytes(p.Data)}
				}
			}
			if m.ToolCalls != nil {
				out.Messages[i].ToolCalls = make([]llm.ToolCall, len(m.ToolCalls))
				for j, c := range m.ToolCalls {
					out.Messages[i].ToolCalls[j] = c
					out.Messages[i].ToolCalls[j].Args = copyBytes(c.Args)
					out.Messages[i].ToolCalls[j].Signature = copyBytes(c.Signature)
				}
			}
		}
	}
	var e error
	if req.Tools != nil {
		out.Tools = make([]llm.Tool, len(req.Tools))
		for i, t := range req.Tools {
			out.Tools[i] = t
			out.Tools[i].Parameters, e = snapshotMap(t.Parameters, false, b)
			if e != nil {
				return llm.Request{}, e
			}
		}
	}
	out.JSONSchema, e = snapshotMap(req.JSONSchema, false, b)
	if e != nil {
		return llm.Request{}, e
	}
	if b.bytes > maxRequestBytes {
		return llm.Request{}, errTooLarge
	}
	return out, nil
}
