package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Model generates one model turn.
type Model interface {
	Generate(ctx context.Context, req Request) (Response, error)
	// Provider is the provider name recorded in every output ("vertex",
	// "fake"; "litellm" for offline eval runs through the gateway, D151, and
	// for runs recorded before D49).
	Provider() string
}

// Role of a message in a conversation.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one conversation turn. Assistant turns may carry ToolCalls;
// tool turns answer one call (ToolCallID, Name) with Content. User turns may
// also carry Parts: inline media (an image, a scanned PDF) sent after the
// text. A message without Parts is sent exactly as before.
type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content,omitempty"`
	Parts      []Part     `json:"-"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// Part is one inline media part of a user message. Data is the raw bytes;
// it is held in memory for the call only. It is never serialised (the JSON
// tag on Message.Parts is "-"), never logged and never cached: a part may be
// a user's scanned bill of materials.
type Part struct {
	MIMEType string
	Data     []byte
}

// ToolCall is a function call requested by the model. Signature is opaque
// provider data (Gemini thought signatures) that must be sent back unchanged
// with the call on the next turn.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	Signature []byte          `json:"signature,omitempty"`
}

// Tool declares a function the model may call. Parameters is a JSON schema.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Seed is sent with every model call (D76). Temperature 0 alone did not make
// Gemini repeatable: the same verifier request returned different tool calls
// on 5 of 5 tries, and a fixed seed made all 5 identical. The seed is best
// effort on Google's side, so the verdict cache stays the repeatability
// guarantee; the seed makes fresh runs agree far more often.
const Seed = 20261017

// Request is one model call. Temperature is always 0: implementations must
// not expose a way to change it.
type Request struct {
	Model    string
	System   string
	Messages []Message
	Tools    []Tool
	// JSONSchema, when set, constrains the answer to JSON matching it.
	// SchemaName names it for providers that require a name.
	JSONSchema      map[string]any
	SchemaName      string
	MaxOutputTokens int
	// Thinking sets the model's thinking effort: a level ("minimal", "low",
	// "medium", "high") or a token budget ("512"). Empty leaves the provider
	// default. Set by WithThinking only; see ParseThinking.
	Thinking string
}

// Usage is token accounting for one call.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// Response is one model turn.
type Response struct {
	Text      string
	ToolCalls []ToolCall
	Usage     Usage
	// ModelID is the model that answered, as reported by the provider when
	// available, else the requested model.
	ModelID string
	// RequestedModel is the configured model name this call was sent to (the
	// primary alias, or the fallback model after a fallback). Unlike ModelID
	// it never changes with the provider's resolved version, so it names the
	// role that answered: callers key caches and fallback review on it (#344).
	RequestedModel string
	Provider       string
	Latency        time.Duration
	FinishReason   string
}

// DecodeJSON unmarshals the response text into v. Models occasionally wrap
// JSON in prose or code fences, so the outermost {...} is used.
func (r Response) DecodeJSON(v any) error {
	s := r.Text
	start, end := -1, -1
	for i := 0; i < len(s); i++ {
		if s[i] == '{' {
			start = i
			break
		}
	}
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '}' {
			end = i
			break
		}
	}
	if start < 0 || end < start {
		return fmt.Errorf("llm: %w: no JSON object in response (%d chars)", ErrBadResponse, len(s))
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), v); err != nil {
		return fmt.Errorf("llm: %w: %v", ErrBadResponse, err)
	}
	return nil
}

// Sentinel errors for callers and the HTTP layer.
var (
	// ErrBadResponse means the provider answered but the answer was unusable.
	ErrBadResponse error = classedError{"unusable model response", "model_bad_response"}
	// ErrUnavailable means the provider could not be reached or kept failing
	// with retryable errors (429, 5xx, timeouts).
	ErrUnavailable error = classedError{"model provider unavailable", "model_unavailable"}
)

// classedError is a sentinel that also names its own log class (see
// APIError.LogClass). It is comparable, so errors.Is works as before.
type classedError struct{ msg, class string }

func (e classedError) Error() string    { return e.msg }
func (e classedError) LogClass() string { return e.class }

// APIError is a non-2xx answer from a provider. Body is truncated and never
// contains request headers.
type APIError struct {
	Provider   string
	StatusCode int
	Body       string
}

// LogClass and LogStatus describe the error to a log sanitiser WITHOUT its
// text: Body is provider output and may echo the request, so it is never part
// of either answer (#285).
func (e *APIError) LogClass() string {
	switch {
	case e.StatusCode == 429:
		return "provider_http_429"
	case e.StatusCode >= 500:
		return "provider_http_5xx"
	case e.StatusCode >= 400:
		return "provider_http_4xx"
	}
	return "model_unavailable"
}

// LogStatus returns the provider's HTTP status number.
func (e *APIError) LogStatus() int { return e.StatusCode }

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: HTTP %d: %s", e.Provider, e.StatusCode, e.Body)
}

// Retryable reports whether the call may succeed if repeated.
func (e *APIError) Retryable() bool {
	return e.StatusCode == 429 || e.StatusCode >= 500
}
