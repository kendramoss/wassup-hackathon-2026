package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type protectedCallKey struct{}
type protectedCall struct {
	verified atomic.Bool
	mu       sync.Mutex
	leaves   map[string]bool
	snapshot []byte
}

func (p *protectedCall) record(v any) {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > 1<<20 {
		return
	}
	stable, ok := canonical(raw)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.leaves == nil {
		p.leaves = map[string]bool{"k:disclaimer": true}
		literal, _ := json.Marshal(Disclaimer)
		p.leaves["v:"+string(literal)] = true
	}
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			for k, y := range x {
				p.leaves["k:"+k] = true
				walk(y)
			}
		default:
			scalar, _ := json.Marshal(x)
			p.leaves["v:"+string(scalar)] = true
		}
	}
	walk(stable)
	p.snapshot = append(p.snapshot[:0], raw...)
	p.verified.Store(true)
}

// canonical decodes one serialization exactly (numbers keep their literal text).
func canonical(raw []byte) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil || dec.More() {
		return nil, false
	}
	return v, true
}

// derived serializes v exactly once, validates that detached canonical value
// and returns it; callers must publish only the returned value.
func (p *protectedCall) derived(v any) (any, bool) {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > 1<<20 {
		return nil, false
	}
	stable, ok := canonical(raw)
	if !ok {
		return nil, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var walk func(any) bool
	walk = func(x any) bool {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				if !walk(y) {
					return false
				}
			}
			return true
		case map[string]any:
			for k, y := range x {
				if !p.leaves["k:"+k] || !walk(y) {
					return false
				}
			}
			return true
		default:
			scalar, _ := json.Marshal(x)
			return p.leaves["v:"+string(scalar)]
		}
	}
	return stable, walk(stable)
}

// tabularRefusal is the one refusal that names its cause: the fixed, value-free
// text for pasted table text that names a supplier or contact.
func tabularRefusal() *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: confidential.TabularPartyMessage}}, StructuredContent: map[string]any{"error": map[string]any{"code": "privacy_blocked", "message": confidential.TabularPartyMessage}}}
}

func isTabularRefusal(result mcp.Result) bool {
	tool, ok := result.(*mcp.CallToolResult)
	if !ok || tool == nil || !tool.IsError || len(tool.Content) != 1 {
		return false
	}
	tc, ok := tool.Content[0].(*mcp.TextContent)
	return ok && strings.TrimSpace(tc.Text) == "Unde API error 422 privacy_blocked: "+confidential.TabularPartyMessage
}

func privateRefusal() *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Privacy protection could not safely prepare this result."}}, StructuredContent: map[string]any{"error": map[string]any{"code": "privacy_blocked", "message": "Privacy protection could not safely prepare this result."}}}
}
func protectMethods(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		refuse := func() (mcp.Result, error) {
			if method == "tools/call" {
				return privateRefusal(), nil
			}
			return nil, errors.New("privacy protection could not safely prepare this resource")
		}
		var proof protectedCall
		if method == "tools/call" || method == "resources/read" {
			ctx = context.WithValue(ctx, protectedCallKey{}, &proof)
		}
		result, err := next(ctx, method, req)
		if err == nil && method == "tools/call" && isTabularRefusal(result) {
			return tabularRefusal(), nil
		}
		if err != nil {
			if method == "tools/call" {
				return refuse()
			}
			return nil, errors.New("the request could not be completed safely")
		}
		if method != "tools/call" && method != "resources/read" {
			return result, nil
		}
		if !proof.verified.Load() {
			return refuse()
		}
		if method == "tools/call" {
			tool, ok := result.(*mcp.CallToolResult)
			if !ok || tool.IsError {
				return refuse()
			}
			snapshot, ok := proof.derived(tool.StructuredContent)
			if !ok {
				return refuse()
			}
			call, ok := req.(*mcp.CallToolRequest)
			if !ok || call == nil || call.Params == nil {
				return refuse()
			}
			rebuilt, ok := renderProtectedTool(call.Params.Name, snapshot)
			if !ok {
				return refuse()
			}
			return rebuilt, nil
		}
		resource, ok := req.(*mcp.ReadResourceRequest)
		if !ok || resource == nil || resource.Params == nil {
			return refuse()
		}
		proof.mu.Lock()
		snapshot := append([]byte(nil), proof.snapshot...)
		proof.mu.Unlock()
		rebuilt, ok := renderProtectedResource(resource.Params.URI, snapshot)
		if !ok {
			return refuse()
		}
		return rebuilt, nil
	}
}
