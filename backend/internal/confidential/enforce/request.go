package enforce

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"regexp"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// Shapes of trusted protocol identifiers. They are validated, never rewritten:
// a tool call ID or name that does not look like a generated identifier is a
// refusal, not something to tokenize (the provider needs it byte-exact).
var (
	idShape    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:\-]{0,127}$`)
	nameShape  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]{0,127}$`)
	modelShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/\-]{0,191}$`)
	// structural JSON-schema keyword values (type, format, $ref, ...): schema
	// vocabulary, not data. Anything outside this alphabet is treated as text.
	structShape = regexp.MustCompile(`^[A-Za-z0-9_$#/.\-:*\[\]()+?^|\\{}, ]{0,256}$`)
)

// maxRequestBytes bounds everything one request may carry for checking.
const maxRequestBytes = 8 << 20

// structuralKeys hold schema vocabulary; their string values are validated by
// shape instead of being projected as prose.
var structuralKeys = map[string]bool{"type": true, "format": true, "$ref": true, "$schema": true, "required": true}

// freeFormKeys hold free-form strings (a regular expression, an identifier URI,
// an anchor name). They are not vocabulary: each must pass the alphabet check
// AND survive projection unchanged, or the request is refused. Nothing is
// rewritten, so the schema's meaning never changes.
var freeFormKeys = map[string]bool{"pattern": true, "$id": true, "$anchor": true}

// nameMapKeys hold maps of name -> schema; their keys are identifiers.
var nameMapKeys = map[string]bool{"properties": true, "patternProperties": true, "definitions": true, "$defs": true, "dependentSchemas": true}

// dataKeys hold data values: they are projected as text.
var dataKeys = map[string]bool{"description": true, "title": true, "default": true, "const": true, "enum": true, "example": true, "examples": true}

type textFn func(string) (string, error)

// rewriter produces a deep copy of a request in which every free-text field is
// passed through text. It has no access to originals other than what text
// returns, and it never mutates its input.
type rewriter struct {
	text      textFn
	memo      map[string]string
	trusted   textFn // server-authored text (instructions, tool and schema text): no untyped-tabular refusal
	trustMemo map[string]string
	server    bool
	prov      *provenance
	ns        string
	bytes     int
	literals  promptLiterals
	projected promptLiterals
}

func newRewriter(text textFn, prov *provenance, ns string) *rewriter {
	return &rewriter{text: text, memo: map[string]string{}, trustMemo: map[string]string{}, prov: prov, ns: ns}
}

func (w *rewriter) str(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	text, memo := w.text, w.memo
	if w.server && w.trusted != nil {
		text, memo = w.trusted, w.trustMemo
	}
	if out, ok := memo[s]; ok {
		return out, nil
	}
	w.bytes += len(s)
	if w.bytes > maxRequestBytes {
		return "", errTooLarge
	}
	out, err := text(s)
	if err != nil {
		return "", fromCore(err)
	}
	memo[s] = out
	return out, nil
}

// unchanged requires the projection of s to be s itself.
func (w *rewriter) unchanged(s string) error {
	out, err := w.str(s)
	if err != nil {
		return err
	}
	if out != s {
		return errProtocol
	}
	return nil
}

func (w *rewriter) literalString(location int, s string) (string, error) {
	spans := w.literals[location]
	if len(spans) == 0 {
		if location == -1 {
			w.server = true
			defer func() { w.server = false }()
		}
		return w.str(s)
	}
	for _, span := range spans {
		w.bytes += span.end - span.start
	}
	if w.bytes > maxRequestBytes {
		return "", errTooLarge
	}
	out, protected, err := projectLiteralSegments(s, spans, w.str)
	if w.projected == nil {
		w.projected = promptLiterals{}
	}
	w.projected[location] = protected
	return out, err
}
func (w *rewriter) request(req llm.Request) (llm.Request, error) {
	out := req
	if req.Model != "" && !modelShape.MatchString(req.Model) {
		return llm.Request{}, errProtocol
	}
	if req.SchemaName != "" && !nameShape.MatchString(req.SchemaName) {
		return llm.Request{}, errProtocol
	}
	var err error
	if out.System, err = w.literalString(-1, req.System); err != nil {
		return llm.Request{}, err
	}
	if len(req.Messages) > 0 {
		out.Messages = make([]llm.Message, len(req.Messages))
		for i, m := range req.Messages {
			if out.Messages[i], err = w.message(m, i); err != nil {
				return llm.Request{}, err
			}
		}
	}
	w.server = true
	defer func() { w.server = false }()
	if len(req.Tools) > 0 {
		out.Tools = make([]llm.Tool, len(req.Tools))
		for i, t := range req.Tools {
			if !nameShape.MatchString(t.Name) {
				return llm.Request{}, errProtocol
			}
			nt := t
			if nt.Description, err = w.str(t.Description); err != nil {
				return llm.Request{}, err
			}
			if t.Parameters != nil {
				if nt.Parameters, err = w.schemaMap(t.Parameters); err != nil {
					return llm.Request{}, err
				}
			}
			out.Tools[i] = nt
		}
	}
	if req.JSONSchema != nil {
		if out.JSONSchema, err = w.schemaMap(req.JSONSchema); err != nil {
			return llm.Request{}, err
		}
	}
	return out, nil
}

func (w *rewriter) message(m llm.Message, location int) (llm.Message, error) {
	switch m.Role {
	case llm.RoleUser, llm.RoleAssistant, llm.RoleTool:
	default:
		return llm.Message{}, errProtocol
	}
	if len(m.Parts) > 0 {
		return llm.Message{}, errMedia
	}
	out := m
	var err error
	if out.Content, err = w.literalString(location, m.Content); err != nil {
		return llm.Message{}, err
	}
	if m.Name != "" {
		if !nameShape.MatchString(m.Name) {
			return llm.Message{}, errProtocol
		}
		if err := w.unchanged(m.Name); err != nil {
			return llm.Message{}, err
		}
	}
	if m.ToolCallID != "" {
		if !idShape.MatchString(m.ToolCallID) {
			return llm.Message{}, errProtocol
		}
		if err := w.unchanged(m.ToolCallID); err != nil {
			return llm.Message{}, err
		}
	}
	if len(m.ToolCalls) > 0 {
		out.ToolCalls = make([]llm.ToolCall, len(m.ToolCalls))
		for i, c := range m.ToolCalls {
			if out.ToolCalls[i], err = w.toolCall(c); err != nil {
				return llm.Message{}, err
			}
		}
	}
	return out, nil
}

func (w *rewriter) toolCall(c llm.ToolCall) (llm.ToolCall, error) {
	if !nameShape.MatchString(c.Name) {
		return llm.ToolCall{}, errProtocol
	}
	proven := w.prov != nil && w.prov.has(w.ns, c.Name, c.ID, c.Signature)
	if len(c.Signature) > 0 && !proven {
		return llm.ToolCall{}, errSignature
	}
	if c.ID != "" && !proven {
		if !idShape.MatchString(c.ID) {
			return llm.ToolCall{}, errProtocol
		}
		if err := w.unchanged(c.ID); err != nil {
			return llm.ToolCall{}, err
		}
	}
	out := c // ID, Name and Signature stay byte-exact.
	out.Signature = append([]byte(nil), c.Signature...)
	if len(c.Args) > 0 {
		args, err := w.rawJSON(c.Args)
		if err != nil {
			return llm.ToolCall{}, err
		}
		out.Args = args
	}
	return out, nil
}

func decodeJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errProtocol
	}
	return v, nil
}

func encodeJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// rawJSON projects every string (and key) while preserving unchanged JSON bytes.
func (w *rewriter) rawJSON(raw json.RawMessage) (json.RawMessage, error) {
	v, err := decodeJSON(raw)
	if err != nil {
		return nil, blocked("sanitization_failed", "tool arguments are not valid JSON", nil)
	}
	nv, changed, err := w.data(v)
	if err != nil {
		return nil, err
	}
	if !changed {
		return append(json.RawMessage(nil), raw...), nil
	}
	b, err := encodeJSON(nv)
	if err != nil {
		return nil, errProtocol
	}
	return b, nil
}

// data projects arbitrary JSON data: every string value is text; every object
// key must survive projection unchanged (a key that would be rewritten is a
// refusal, because renaming it would change the call).
func (w *rewriter) data(v any) (any, bool, error) {
	switch x := v.(type) {
	case string:
		out, err := w.str(x)
		return out, out != x, err
	case []any:
		var out []any
		changed := false
		for i, e := range x {
			ne, c, err := w.data(e)
			if err != nil {
				return nil, false, err
			}
			if c && out == nil {
				out = append([]any(nil), x[:i]...)
			}
			if out != nil {
				out = append(out, ne)
			}
			changed = changed || c
		}
		if !changed {
			return v, false, nil
		}
		return out, true, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		changed := false
		for k, e := range x {
			if err := w.unchanged(k); err != nil {
				return nil, false, err
			}
			ne, c, err := w.data(e)
			if err != nil {
				return nil, false, err
			}
			out[k] = ne
			changed = changed || c
		}
		if !changed {
			return v, false, nil
		}
		return out, true, nil
	}
	return v, false, nil
}

// schemaMap projects a detached schema view without converting numeric types.
func (w *rewriter) schemaMap(m map[string]any) (map[string]any, error) {
	v, err := snapshotMap(m, true, &snapshotBudget{})
	if err != nil {
		return nil, err
	}
	nv, changed, err := w.schema(v, "")
	if err != nil {
		return nil, err
	}
	if !changed {
		return snapshotMap(m, false, &snapshotBudget{})
	}
	out, ok := nv.(map[string]any)
	if !ok {
		return nil, errProtocol
	}
	return out, nil
}

func (w *rewriter) schema(v any, key string) (any, bool, error) {
	switch x := v.(type) {
	case string:
		if freeFormKeys[key] {
			if !structShape.MatchString(x) {
				return nil, false, errProtocol
			}
			if err := w.unchanged(x); err != nil {
				return nil, false, err
			}
			return x, false, nil
		}
		if structuralKeys[key] {
			if !structShape.MatchString(x) {
				return nil, false, errProtocol
			}
			return x, false, nil
		}
		out, err := w.str(x)
		return out, out != x, err
	case []any:
		var out []any
		changed := false
		for i, e := range x {
			ne, c, err := w.schema(e, key)
			if err != nil {
				return nil, false, err
			}
			if c && out == nil {
				out = append([]any(nil), x[:i]...)
			}
			if out != nil {
				out = append(out, ne)
			}
			changed = changed || c
		}
		if !changed {
			return v, false, nil
		}
		return out, true, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		changed := false
		for k, e := range x {
			if err := w.unchanged(k); err != nil {
				return nil, false, err
			}
			childKey := k
			if nameMapKeys[key] {
				childKey = "" // k is a property name: its value is a schema
			}
			var ne any
			var c bool
			var err error
			if dataKeys[k] && !nameMapKeys[key] {
				ne, c, err = w.data(e)
			} else {
				ne, c, err = w.schema(e, childKey)
			}
			if err != nil {
				return nil, false, err
			}
			out[k] = ne
			changed = changed || c
		}
		if !changed {
			return v, false, nil
		}
		return out, true, nil
	}
	return v, false, nil
}

// strings calls fn on every string a request carries (text, arguments,
// schemas, descriptions) for the final backstop checks.
func requestStrings(req llm.Request, fn func(string) error) error {
	return requestStringsOutsideLiterals(req, nil, func(s string, _ bool) error { return fn(s) })
}

// requestStringsOutsideLiterals calls fn on every string a request carries;
// server is true for the instruction, tool and schema text the server wrote.
func requestStringsOutsideLiterals(req llm.Request, literals promptLiterals, fn func(s string, server bool) error) error {
	user := func(s string) error { return fn(s, false) }
	server := func(s string) error { return fn(s, true) }
	selective := func(location int, s string, f func(string) error) error {
		_, _, err := projectLiteralSegments(s, literals[location], func(part string) (string, error) { return part, f(part) })
		return err
	}
	walk := func(s string) error {
		if s == "" {
			return nil
		}
		return server(s)
	}
	if err := selective(-1, req.System, server); err != nil {
		return err
	}
	for i, m := range req.Messages {
		if err := selective(i, m.Content, user); err != nil {
			return err
		}
		for _, c := range m.ToolCalls {
			if err := jsonStrings(c.Args, user); err != nil {
				return err
			}
		}
	}
	for _, t := range req.Tools {
		if err := walk(t.Description); err != nil {
			return err
		}
		if t.Parameters != nil {
			b, _ := json.Marshal(t.Parameters)
			if err := jsonStrings(b, server); err != nil {
				return err
			}
		}
	}
	if req.JSONSchema != nil {
		b, _ := json.Marshal(req.JSONSchema)
		return jsonStrings(b, server)
	}
	return nil
}

func jsonStrings(raw []byte, fn func(string) error) error {
	if len(raw) == 0 {
		return nil
	}
	v, err := decodeJSON(raw)
	if err != nil {
		return fn(string(raw))
	}
	return walkStrings(v, fn)
}

func walkStrings(v any, fn func(string) error) error {
	switch x := v.(type) {
	case string:
		if x != "" {
			return fn(x)
		}
	case []any:
		for _, e := range x {
			if err := walkStrings(e, fn); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, e := range x {
			if err := fn(k); err != nil {
				return err
			}
			if err := walkStrings(e, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// digest is a stable fingerprint of everything in a request (including media
// bytes, which json omits), used to freeze one preparation per request and to
// match registered constant probes.
func digest(req llm.Request) ([32]byte, error) {
	h := sha256.New()
	b, err := json.Marshal(req)
	if err != nil {
		return [32]byte{}, err
	}
	h.Write(b)
	for i, m := range req.Messages {
		for _, p := range m.Parts {
			h.Write([]byte{byte(i)})
			h.Write([]byte(p.MIMEType))
			h.Write(p.Data)
		}
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out, nil
}
