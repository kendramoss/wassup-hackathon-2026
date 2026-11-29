package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	readinessbudget "github.com/kendramoss/wassup-hackathon-2026/backend/internal/readiness/budget"
	readinessgateway "github.com/kendramoss/wassup-hackathon-2026/backend/internal/readiness/gateway"
)

// This adapter is compiled only into tests. Real programme coordination is not
// established by the legacy append-only spend helper; no live constructor is enabled.
var errStudyCoordinatorUnavailable = errors.New("privacy study: verified shared programme coordinator unavailable")
var errStudyGateway = errors.New("privacy study: gateway attempt refused or failed")

type studyReserveRequest struct {
	ID, CellID            string
	WorstNanos            int64
	InputUpper, MaxOutput int64
}
type studyReservation struct {
	ID         string
	LedgerID   string
	WorstNanos int64
}
type studyProgrammeCoordinator interface {
	Reserve(context.Context, studyReserveRequest) (studyReservation, error)
	Settle(context.Context, studyReservation, int64) error
}
type studyWireAttempt struct {
	ID                     string `json:"id"`
	CellID                 string `json:"cell_id"`
	ProgrammeReservationID string `json:"programme_reservation_id,omitempty"`
	Status                 string `json:"status"`
	ErrorClass             string `json:"error_class,omitempty"`
	RequestBody            string `json:"request_body"`
	ResponseBody           string `json:"response_body,omitempty"`
	HTTPStatus             int    `json:"http_status,omitempty"`
	InputTokens            int    `json:"input_tokens"`
	OutputTokens           int    `json:"output_tokens"`
	ReservedNanos          int64  `json:"reserved_nanos"`
	CostNanos              int64  `json:"cost_nanos"`
	ReportedCostNanos      *int64 `json:"reported_cost_nanos,omitempty"`
	LatencyMS              int64  `json:"latency_ms"`
	Sent                   bool   `json:"sent"`
}
type studyGatewayConfig struct {
	BaseURL, Key, Model                              string
	AllowedResolved                                  []string
	Coordinator                                      studyProgrammeCoordinator
	AllowLoopback                                    bool
	MaxInputTokens, MaxOutputTokens, MaxCellAttempts int
	InputNanosPerMillion, OutputNanosPerMillion      int64
	Capture                                          func(studyWireAttempt) error
}
type studyGateway struct {
	cfg            studyGatewayConfig
	endpoint       string
	host           string
	client         *http.Client
	mu             sync.Mutex
	attempts       map[string]int
	halted         bool
	captureForTest *[]studyWireAttempt
}
type studyCellKey struct{}

func studyCellContext(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, studyCellKey{}, id)
}

var studyCellPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/(original|automatic_tokenization|stronger_minimization)/[012]$`)

func newStudyGateway(c studyGatewayConfig) (*studyGateway, error) {
	if c.Coordinator == nil {
		return nil, errStudyCoordinatorUnavailable
	}
	u, e := url.Parse(c.BaseURL)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errStudyGateway
	}
	ip := net.ParseIP(u.Hostname())
	loop := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if !c.AllowLoopback || !loop || u.Scheme != "http" {
		return nil, errStudyCoordinatorUnavailable
	}
	if c.Key == "" || strings.ContainsAny(c.Key, "\r\n\x00 ") || c.Model == "" || c.Capture == nil || len(c.AllowedResolved) == 0 || c.MaxInputTokens <= 0 || c.MaxInputTokens > 1_000_000 || c.MaxOutputTokens <= 0 || c.MaxOutputTokens > 32768 || c.MaxCellAttempts <= 0 || c.MaxCellAttempts > 64 || c.InputNanosPerMillion <= 0 || c.OutputNanosPerMillion <= 0 || c.InputNanosPerMillion > 1_000_000_000_000 || c.OutputNanosPerMillion > 1_000_000_000_000 {
		return nil, errStudyGateway
	}
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true, ForceAttemptHTTP2: false, TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	return &studyGateway{cfg: c, endpoint: strings.TrimRight(c.BaseURL, "/") + "/v1/chat/completions", host: u.Hostname(), attempts: map[string]int{}, client: &http.Client{Transport: tr, Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (*studyGateway) Provider() string { return "litellm-privacy-study-recording" }
func (g *studyGateway) scrub(s string) string {
	for _, v := range []string{g.cfg.Key, g.cfg.BaseURL, g.endpoint, g.host} {
		if v != "" {
			s = strings.ReplaceAll(s, v, "[redacted]")
		}
	}
	return s
}
func (g *studyGateway) latch() { g.mu.Lock(); g.halted = true; g.mu.Unlock() }
func (g *studyGateway) Generate(ctx context.Context, req llm.Request) (response llm.Response, retErr error) {
	cell, _ := ctx.Value(studyCellKey{}).(string)
	if !studyCellPattern.MatchString(cell) || req.Model != g.cfg.Model || req.MaxOutputTokens <= 0 || req.MaxOutputTokens > g.cfg.MaxOutputTokens {
		return response, errStudyGateway
	}
	for _, m := range req.Messages {
		if len(m.Parts) > 0 {
			return response, errStudyGateway
		}
		for _, tc := range m.ToolCalls {
			if len(tc.Signature) > 0 {
				return response, errStudyGateway
			}
		}
	}
	encoder := llm.NewLiteLLM("https://example.invalid", "not-a-real-key", time.Second)
	encoder.SkipCache(true)
	body, e := encoder.RequestBody(req)
	if e != nil {
		return response, errStudyGateway
	}
	upper := int64(len(body) + 1024 + 128*(len(req.Messages)+len(req.Tools)+1))
	if upper > int64(g.cfg.MaxInputTokens) {
		return response, errStudyGateway
	}
	if e = ctx.Err(); e != nil {
		return response, errStudyGateway
	}
	g.mu.Lock()
	if g.halted || g.attempts[cell] >= g.cfg.MaxCellAttempts {
		g.mu.Unlock()
		return response, errStudyGateway
	}
	g.attempts[cell]++
	g.mu.Unlock()
	idBytes := make([]byte, 16)
	if _, e = rand.Read(idBytes); e != nil {
		return response, errStudyGateway
	}
	id := "attempt_" + hex.EncodeToString(idBytes)
	cost := func(in, out int64) int64 {
		return (in*g.cfg.InputNanosPerMillion+999999)/1_000_000 + (out*g.cfg.OutputNanosPerMillion+999999)/1_000_000
	}
	worst := cost(upper, int64(req.MaxOutputTokens)) + 1_000_000
	reservation, e := g.cfg.Coordinator.Reserve(ctx, studyReserveRequest{ID: id, CellID: cell, WorstNanos: worst, InputUpper: upper, MaxOutput: int64(req.MaxOutputTokens)})
	if e != nil {
		return response, errStudyGateway
	}
	if reservation.ID != id || reservation.WorstNanos != worst {
		g.latch()
		return response, errStudyGateway
	}
	a := studyWireAttempt{ID: id, CellID: cell, ProgrammeReservationID: reservation.LedgerID, Status: "error", RequestBody: g.scrub(string(body)), ReservedNanos: worst, CostNanos: worst}
	started := time.Now()
	defer func() {
		a.LatencyMS = time.Since(started).Milliseconds()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if e := g.cfg.Coordinator.Settle(cleanup, reservation, a.CostNanos); e != nil {
			g.latch()
			a.Status = "error"
			a.ErrorClass = "settlement_failed"
			retErr = errStudyGateway
		}
		if e := g.cfg.Capture(a); e != nil {
			g.latch()
			retErr = errStudyGateway
		}
	}()
	if ctx.Err() != nil {
		a.CostNanos = 0
		a.ErrorClass = "canceled_before_send"
		return response, errStudyGateway
	}
	hr, e := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(body))
	if e != nil {
		a.CostNanos = 0
		a.ErrorClass = "request_rejected"
		return response, errStudyGateway
	}
	hr.GetBody = nil
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+g.cfg.Key)
	if programme, ok := g.cfg.Coordinator.(interface {
		MarkSent(context.Context, studyReservation) error
	}); ok {
		if err := programme.MarkSent(ctx, reservation); err != nil {
			a.ErrorClass = "sent_transition_unknown"
			g.latch()
			return response, errStudyGateway
		}
	}
	a.Sent = true
	r, e := g.client.Do(hr)
	if e != nil {
		a.ErrorClass = "transport_unknown"
		return response, errStudyGateway
	}
	defer r.Body.Close()
	a.HTTPStatus = r.StatusCode
	raw, e := io.ReadAll(io.LimitReader(r.Body, (8<<20)+1))
	if e != nil || len(raw) > 8<<20 {
		a.ErrorClass = "response_unreadable"
		return response, errStudyGateway
	}
	a.ResponseBody = g.scrub(string(raw))
	if r.StatusCode/100 != 2 {
		a.ErrorClass = "provider_http_error"
		return response, errStudyGateway
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			Prompt     int `json:"prompt_tokens"`
			Completion int `json:"completion_tokens"`
			Total      int `json:"total_tokens"`
			Details    struct {
				Reasoning int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) != 1 || out.Usage == nil || out.Usage.Prompt < 0 || out.Usage.Completion < 0 || out.Usage.Total < 0 || out.Usage.Details.Reasoning < 0 {
		a.ErrorClass = "response_invalid"
		return response, errStudyGateway
	}
	var envelope map[string]json.RawMessage
	var usageFields map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || json.Unmarshal(envelope["usage"], &usageFields) != nil {
		a.ErrorClass = "usage_missing"
		return response, errStudyGateway
	}
	for _, name := range []string{"prompt_tokens", "completion_tokens", "total_tokens"} {
		v, ok := usageFields[name]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			a.ErrorClass = "usage_missing"
			return response, errStudyGateway
		}
	}
	if out.Usage.Total < out.Usage.Prompt || out.Usage.Total-out.Usage.Prompt < out.Usage.Completion {
		a.ErrorClass = "usage_inconsistent"
		return response, errStudyGateway
	}
	allowed := false
	for _, id := range g.cfg.AllowedResolved {
		allowed = allowed || out.Model == id
	}
	if !allowed {
		a.ErrorClass = "resolved_model_mismatch"
		g.latch()
		return response, errStudyGateway
	}
	a.InputTokens = out.Usage.Prompt
	a.OutputTokens = readinessgateway.BilledOutput(out.Usage.Prompt, out.Usage.Completion, out.Usage.Total, out.Usage.Details.Reasoning)
	if int64(a.InputTokens) > upper || a.OutputTokens > req.MaxOutputTokens {
		a.ErrorClass = "token_bound_exceeded"
		g.latch()
		return response, errStudyGateway
	}
	actual := cost(int64(a.InputTokens), int64(a.OutputTokens))
	if reported := r.Header.Get("X-Litellm-Response-Cost"); reported != "" {
		value, err := readinessbudget.ParseDecimalNanos(reported, 9)
		if err != nil || value < 0 {
			a.ErrorClass = "billing_metadata_invalid"
			g.latch()
			return response, errStudyGateway
		}
		a.ReportedCostNanos = &value
		if value > actual {
			actual = value
		}
	}
	if actual < 0 || actual > worst {
		a.ErrorClass = "cost_bound_exceeded"
		g.latch()
		return response, errStudyGateway
	}
	response = llm.Response{Text: g.scrub(out.Choices[0].Message.Content), ModelID: out.Model, RequestedModel: req.Model, Provider: g.Provider(), Usage: llm.Usage{InputTokens: a.InputTokens, OutputTokens: a.OutputTokens, TotalTokens: out.Usage.Total}, FinishReason: out.Choices[0].FinishReason, Latency: time.Since(started)}
	for _, tc := range out.Choices[0].Message.ToolCalls {
		if !json.Valid([]byte(tc.Function.Arguments)) {
			a.ErrorClass = "tool_arguments_invalid"
			return llm.Response{}, errStudyGateway
		}
		response.ToolCalls = append(response.ToolCalls, llm.ToolCall{ID: tc.ID, Name: tc.Function.Name, Args: json.RawMessage(g.scrub(tc.Function.Arguments))})
	}
	a.CostNanos = actual
	a.Status = "answered"
	return response, nil
}
