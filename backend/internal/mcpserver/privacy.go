package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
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
	values   []string
	leaves   map[string]bool
}

func (p *protectedCall) record(v any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.leaves == nil {
		p.leaves = map[string]bool{"k:disclaimer": true}
		raw, _ := json.Marshal(Disclaimer)
		p.leaves["v:"+string(raw)] = true
	}
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case string:
			raw, _ := json.Marshal(x)
			p.leaves["v:"+string(raw)] = true
			if len(x) >= 3 {
				p.values = append(p.values, x)
			}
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
			raw, _ := json.Marshal(x)
			p.leaves["v:"+string(raw)] = true
		}
	}
	walk(v)
	p.verified.Store(true)
}
func (p *protectedCall) derived(v any) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	raw, e := json.Marshal(v)
	if e != nil {
		return false
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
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
			raw, _ := json.Marshal(x)
			return p.leaves["v:"+string(raw)]
		}
	}
	return walk(value)
}
func (p *protectedCall) untrusted(text string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	sort.Slice(p.values, func(i, j int) bool { return len(p.values[i]) > len(p.values[j]) })
	for _, v := range p.values {
		text = strings.ReplaceAll(text, v, " ")
	}
	return text
}

var finalDetector = sync.OnceValue(func() *confidential.Detector { return confidential.NewDetector(confidential.NewNER()) })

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
			if method == "tools/call" {
				return refuse()
			}
			return nil, errors.New("a protected resource view is unavailable")
		}
		if tool, ok := result.(*mcp.CallToolResult); ok {
			if tool.IsError || !proof.derived(tool.StructuredContent) {
				return refuse()
			}
		}
		raw, e := json.Marshal(result)
		if e != nil || len(raw) > 1<<20 {
			return refuse()
		}
		var v any
		if json.Unmarshal(raw, &v) != nil {
			return refuse()
		}
		var safe func(any) bool
		safe = func(x any) bool {
			switch x := x.(type) {
			case string:
				d, e := finalDetector().Detect(ctx, proof.untrusted(x), confidential.NewInventory())
				return e == nil && len(d.Spans) == 0
			case []any:
				for _, y := range x {
					if !safe(y) {
						return false
					}
				}
			case map[string]any:
				for k, y := range x {
					if !safe(k) || !safe(y) {
						return false
					}
				}
			}
			return true
		}
		if !safe(v) {
			return refuse()
		}
		return result, nil
	}
}
