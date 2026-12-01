package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	readinessgateway "github.com/kendramoss/wassup-hackathon-2026/backend/internal/readiness/gateway"
)

// Test-only recording adapter. No live constructor is enabled.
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
	MarkSent(context.Context, studyReservation) error
	Settle(context.Context, studyReservation, int64) error
	Incident(context.Context, studyReservation, int64, string) error
}
type studyWireAttempt struct {
	EvidenceKind                    string            `json:"evidence_kind,omitempty"`
	AdmissionSHA256                 string            `json:"admission_sha256,omitempty"`
	ID                              string            `json:"id"`
	CellID                          string            `json:"cell_id"`
	ProgrammeReservationID          string            `json:"programme_reservation_id,omitempty"`
	Status                          string            `json:"status"`
	ErrorClass                      string            `json:"error_class,omitempty"`
	RequestBody                     string            `json:"request_body"`
	ResponseBody                    string            `json:"response_body,omitempty"`
	HTTPStatus                      int               `json:"http_status,omitempty"`
	InputTokens                     int               `json:"input_tokens"`
	OutputTokens                    int               `json:"output_tokens"`
	ReservedNanos                   int64             `json:"reserved_nanos"`
	ReservedInputTokens             int64             `json:"reserved_input_tokens"`
	ReservedOutputAndThinkingTokens int64             `json:"reserved_output_and_thinking_tokens"`
	RequestedOutputTokens           int               `json:"requested_output_tokens"`
	CostNanos                       int64             `json:"cost_nanos"`
	ReportedCostNanos               *int64            `json:"reported_cost_nanos,omitempty"`
	EstimatedUsageNanos             int64             `json:"estimated_usage_nanos"`
	ChargeBasis                     string            `json:"charge_basis"`
	LatencyMS                       int64             `json:"latency_ms"`
	Sent                            bool              `json:"sent"`
	Settlement                      *studyHelperTrace `json:"settlement_diagnostic,omitempty"`
}
type studyGatewayConfig struct {
	BaseURL, Key, Model                              string
	AllowedResolved                                  []string
	Coordinator                                      studyProgrammeCoordinator
	AllowLoopback                                    bool
	MaxInputTokens, MaxOutputTokens, MaxCellAttempts int
	BillingMaxInputTokens, BillingMaxOutputTokens    int
	ProfileAttemptCeiling                            bool
	InputNanosPerMillion, OutputNanosPerMillion      int64
	ChargeInputNanosPerMillion                       int64
	ChargeOutputNanosPerMillion                      int64
	RequireExplicitChargeRates                       bool
	Capture                                          func(studyWireAttempt) error
}
type studyGateway struct {
	cfg            studyGatewayConfig
	endpoint       string
	host           string
	client         *http.Client
	mu             sync.Mutex
	captureMu      sync.Mutex
	attempts       map[string]int
	halted         bool
	captureForTest *[]studyWireAttempt
	admissionSHA   string
	admissionUntil time.Time
}
type studyCellKey struct{}

func studyCellContext(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, studyCellKey{}, id)
}

var studyCellPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/(original|automatic_tokenization|stronger_minimization)/[012]$`)

func studyCellAttemptCeiling(c studyGatewayConfig) int {
	if c.ProfileAttemptCeiling {
		return 4096
	}
	return 64
}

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
	return newStudyGatewayTransport(c, u)
}

func newStudyGatewayTransport(c studyGatewayConfig, u *url.URL) (*studyGateway, error) {
	if c.Coordinator == nil {
		return nil, errStudyCoordinatorUnavailable
	}
	if c.Key == "" || strings.ContainsAny(c.Key, "\r\n\x00 ") || c.Model == "" || c.Capture == nil || len(c.AllowedResolved) == 0 || c.MaxInputTokens <= 0 || c.MaxInputTokens > 1_048_576 || c.MaxOutputTokens <= 0 || c.MaxOutputTokens > 32768 || c.MaxCellAttempts <= 0 || c.MaxCellAttempts > studyCellAttemptCeiling(c) || c.InputNanosPerMillion <= 0 || c.OutputNanosPerMillion <= 0 || c.InputNanosPerMillion > 1_000_000_000_000 || c.OutputNanosPerMillion > 1_000_000_000_000 {
		return nil, errStudyGateway
	}
	if (c.BillingMaxInputTokens != 0 || c.BillingMaxOutputTokens != 0) && (c.BillingMaxInputTokens < c.MaxInputTokens || c.BillingMaxOutputTokens < c.MaxOutputTokens || c.BillingMaxInputTokens > 1_048_576 || c.BillingMaxOutputTokens > 1_048_576) {
		return nil, errStudyGateway
	}
	if c.ChargeInputNanosPerMillion == 0 && c.ChargeOutputNanosPerMillion == 0 && !c.RequireExplicitChargeRates {
		c.ChargeInputNanosPerMillion, c.ChargeOutputNanosPerMillion = c.InputNanosPerMillion, c.OutputNanosPerMillion
	}
	if c.ChargeInputNanosPerMillion <= 0 || c.ChargeOutputNanosPerMillion <= 0 || c.ChargeInputNanosPerMillion > c.InputNanosPerMillion || c.ChargeOutputNanosPerMillion > c.OutputNanosPerMillion {
		return nil, errStudyGateway
	}
	c.AllowedResolved = append([]string(nil), c.AllowedResolved...)
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true, ForceAttemptHTTP2: false, TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	return &studyGateway{cfg: c, endpoint: strings.TrimRight(c.BaseURL, "/") + "/v1/chat/completions", host: u.Hostname(), attempts: map[string]int{}, client: &http.Client{Transport: tr, Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (g *studyGateway) Provider() string {
	if g.admissionSHA != "" {
		return "litellm-privacy-study-admitted"
	}
	return "litellm-privacy-study-recording"
}

var studyJSONEscapes = regexp.MustCompile(`(?:\\u[0-9a-fA-F]{4}|\\["\\/])+`)
var studyPercentEscapes = regexp.MustCompile(`(?:%[0-9a-fA-F]{2})+`)

func (g *studyGateway) containsOperational(s string) bool {
	for layer := 0; layer < 8; layer++ {
		if strings.Contains(s, g.cfg.Key) {
			return true
		}
		lower := strings.ToLower(s)
		for _, v := range []string{g.cfg.BaseURL, g.endpoint, g.host} {
			if v != "" && strings.Contains(lower, strings.ToLower(v)) {
				return true
			}
		}
		next := html.UnescapeString(s)
		next = studyPercentEscapes.ReplaceAllStringFunc(next, func(escaped string) string {
			decoded, _ := url.PathUnescape(escaped)
			return decoded
		})
		next = studyJSONEscapes.ReplaceAllStringFunc(next, func(escaped string) string {
			var decoded string
			if json.Unmarshal([]byte(`"`+escaped+`"`), &decoded) == nil {
				return decoded
			}
			return escaped
		})
		if next == s {
			return false
		}
		s = next
	}
	return true
}
func (g *studyGateway) scrub(s string) string {
	if g.containsOperational(s) {
		return "[redacted operational data]"
	}
	return s
}
func studyUsageCost(input, output, inputPrice, outputPrice int64) (int64, bool) {
	var total big.Int
	for _, pair := range [][2]int64{{input, inputPrice}, {output, outputPrice}} {
		var component big.Int
		component.Mul(big.NewInt(pair[0]), big.NewInt(pair[1]))
		component.Add(&component, big.NewInt(999999))
		component.Div(&component, big.NewInt(1_000_000))
		total.Add(&total, &component)
	}
	return total.Int64(), total.IsInt64() && total.Sign() >= 0
}

// Receipt labels. CostNanos is the conservative amount booked, never a claimed
// provider bill unless ChargeBasis is studyBasisReported.
const (
	studyBasisReserveUncertain           = "reserve_bound_uncertain"
	studyBasisNotSent                    = "not_sent_zero"
	studyBasisUsageEstimate              = "usage_estimate_charge_tariff"
	studyBasisUsageEstimateAboveReported = "usage_estimate_exceeds_reported"
	studyBasisReported                   = "reported_bill"
	studyBasisReportedOverReserve        = "reported_bill_exceeds_reserve"
	studyBasisEstimateOverReserve        = "usage_estimate_exceeds_reserve"
	studyBasisTokenOverrun               = "reserve_bound_token_overrun"
)

func studyOverReserveBasis(actual string) string {
	if actual == studyBasisReported {
		return studyBasisReportedOverReserve
	}
	return studyBasisEstimateOverReserve
}

type studyGatewayTimeout struct{}

func (studyGatewayTimeout) Error() string        { return errStudyGateway.Error() }
func (studyGatewayTimeout) Timeout() bool        { return true }
func (studyGatewayTimeout) Temporary() bool      { return true }
func (studyGatewayTimeout) Is(target error) bool { return target == context.DeadlineExceeded }

func (g *studyGateway) latch() { g.mu.Lock(); g.halted = true; g.mu.Unlock() }
func (g *studyGateway) Generate(ctx context.Context, req llm.Request) (response llm.Response, retErr error) {
	if g.admissionSHA != "" && !time.Now().Before(g.admissionUntil) {
		g.latch()
		return response, errStudyGateway
	}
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
	billedInput, billedOutput := upper, int64(req.MaxOutputTokens)
	if g.cfg.BillingMaxInputTokens > 0 {
		billedInput = int64(g.cfg.BillingMaxInputTokens)
		billedOutput = int64(g.cfg.BillingMaxOutputTokens)
	}
	worst := cost(billedInput, billedOutput) + 1_000_000
	reservation, e := g.cfg.Coordinator.Reserve(ctx, studyReserveRequest{ID: id, CellID: cell, WorstNanos: worst, InputUpper: billedInput, MaxOutput: billedOutput})
	if e != nil {
		return response, errStudyGateway
	}
	if reservation.ID != id || reservation.WorstNanos != worst {
		g.latch()
		return response, errStudyGateway
	}
	a := studyWireAttempt{ID: id, CellID: cell, ProgrammeReservationID: reservation.LedgerID, Status: "error", RequestBody: g.scrub(string(body)), ReservedNanos: worst, CostNanos: worst, ReservedInputTokens: billedInput, ReservedOutputAndThinkingTokens: billedOutput, RequestedOutputTokens: req.MaxOutputTokens, ChargeBasis: studyBasisReserveUncertain}
	if g.admissionSHA != "" {
		a.EvidenceKind, a.AdmissionSHA256 = "gateway_model_receipt", g.admissionSHA
	}
	started := time.Now()
	incidentReason := ""
	defer func() {
		a.LatencyMS = time.Since(started).Milliseconds()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), studyCleanupTotal)
		defer cancel()
		var settleErr error
		if incidentReason != "" {
			settleErr = g.cfg.Coordinator.Incident(cleanup, reservation, a.CostNanos, incidentReason)
		} else {
			settleErr = g.cfg.Coordinator.Settle(cleanup, reservation, a.CostNanos)
		}
		var failure *studyHelperFailure
		if errors.As(settleErr, &failure) {
			trace := failure.studyHelperTrace
			a.Settlement = &trace
		} else if tracer, ok := g.cfg.Coordinator.(interface {
			settlementTrace(string) (studyHelperTrace, bool)
		}); ok && settleErr == nil {
			if trace, found := tracer.settlementTrace(reservation.ID); found {
				a.Settlement = &trace
			}
		}
		if settleErr != nil {
			g.latch()
			a.Status = "error"
			a.ErrorClass = "settlement_failed"
			if a.CostNanos < worst {
				a.CostNanos = worst
			}
			a.ChargeBasis = studyBasisReserveUncertain
			retErr = errStudyGateway
		}
		g.captureMu.Lock()
		captureErr := g.cfg.Capture(a)
		g.captureMu.Unlock()
		if captureErr != nil {
			g.latch()
			retErr = errStudyGateway
		}
	}()
	if ctx.Err() != nil {
		a.CostNanos = 0
		a.ChargeBasis = studyBasisNotSent
		a.ErrorClass = "canceled_before_send"
		return response, errStudyGateway
	}
	callCtx := ctx
	if g.admissionSHA != "" {
		if !time.Now().Before(g.admissionUntil) {
			a.CostNanos, a.ChargeBasis, a.ErrorClass = 0, studyBasisNotSent, "authority_expired"
			g.latch()
			return response, errStudyGateway
		}
		var cancelAdmission context.CancelFunc
		callCtx, cancelAdmission = context.WithDeadline(callCtx, g.admissionUntil)
		defer cancelAdmission()
	}
	if role, ok := ctx.Value(studyRequestTimeoutKey{}).(time.Duration); ok && role > 0 && role <= g.client.Timeout {
		var cancelRole context.CancelFunc
		callCtx, cancelRole = context.WithTimeout(callCtx, role)
		defer cancelRole()
	}
	hr, e := http.NewRequestWithContext(callCtx, http.MethodPost, g.endpoint, bytes.NewReader(body))
	if e != nil {
		a.CostNanos = 0
		a.ChargeBasis = studyBasisNotSent
		a.ErrorClass = "request_rejected"
		return response, errStudyGateway
	}
	hr.GetBody = nil
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+g.cfg.Key)
	if callCtx.Err() != nil {
		a.CostNanos, a.ChargeBasis, a.ErrorClass = 0, studyBasisNotSent, "canceled_before_send"
		return response, errStudyGateway
	}
	if err := g.cfg.Coordinator.MarkSent(ctx, reservation); err != nil {
		a.ErrorClass = "sent_transition_unknown"
		g.latch()
		return response, errStudyGateway
	}
	a.Sent = true
	r, e := g.client.Do(hr)
	if e != nil {
		a.ErrorClass = "transport_unknown"
		var timed net.Error
		if ctx.Err() == nil && errors.As(e, &timed) && timed.Timeout() {
			a.ErrorClass = "transport_timeout"
			return response, studyGatewayTimeout{}
		}
		return response, errStudyGateway
	}
	defer r.Body.Close()
	a.HTTPStatus = r.StatusCode
	if reported := r.Header.Get("X-Litellm-Response-Cost"); reported != "" {
		value, err := studyReportedCostNanos(reported)
		if err != nil || value < 0 {
			a.ErrorClass = "billing_metadata_invalid"
			incidentReason = a.ErrorClass
			g.latch()
			return response, errStudyGateway
		}
		a.ReportedCostNanos = &value
		if value > worst {
			a.CostNanos = value
			a.ChargeBasis = studyBasisReportedOverReserve
			a.ErrorClass = "cost_bound_exceeded"
			incidentReason = a.ErrorClass
			g.latch()
			return response, errStudyGateway
		}
	}
	raw, e := io.ReadAll(io.LimitReader(r.Body, (8<<20)+1))
	if e != nil && ctx.Err() == nil {
		var timed net.Error
		if errors.Is(e, context.DeadlineExceeded) || errors.As(e, &timed) && timed.Timeout() {
			a.ErrorClass = "transport_timeout"
			return response, studyGatewayTimeout{}
		}
	}
	if e != nil || len(raw) > 8<<20 {
		a.ErrorClass = "response_unreadable"
		return response, errStudyGateway
	}
	if r.StatusCode/100 != 2 {
		a.ErrorClass = "provider_http_error"
		return response, &llm.APIError{Provider: "litellm-study", StatusCode: r.StatusCode}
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
	estimate, costOK := studyUsageCost(int64(a.InputTokens), int64(a.OutputTokens), g.cfg.ChargeInputNanosPerMillion, g.cfg.ChargeOutputNanosPerMillion)
	if costOK {
		a.EstimatedUsageNanos = estimate
	}
	actual := estimate
	actualBasis := studyBasisUsageEstimate
	if a.ReportedCostNanos != nil {
		actualBasis = studyBasisUsageEstimateAboveReported
		if *a.ReportedCostNanos >= actual {
			actual = *a.ReportedCostNanos
			actualBasis = studyBasisReported
		}
	}
	if !costOK || int64(a.InputTokens) > billedInput || int64(a.OutputTokens) > billedOutput {
		a.ErrorClass = "token_bound_exceeded"
		incidentReason = a.ErrorClass
		if costOK && actual > worst {
			a.CostNanos = actual
			a.ChargeBasis = studyOverReserveBasis(actualBasis)
		} else {
			a.ChargeBasis = studyBasisTokenOverrun
		}
		g.latch()
		return response, errStudyGateway
	}
	if actual < 0 || actual > worst {
		a.ErrorClass = "cost_bound_exceeded"
		incidentReason = a.ErrorClass
		if actual > worst {
			a.CostNanos = actual
			a.ChargeBasis = studyOverReserveBasis(actualBasis)
		}
		g.latch()
		return response, errStudyGateway
	}
	a.CostNanos = actual
	a.ChargeBasis = actualBasis
	capture, captureErr := json.Marshal(out)
	if captureErr != nil || g.containsOperational(string(capture)) {
		a.ErrorClass = "operational_data_in_answer"
		return response, errStudyGateway
	}
	response = llm.Response{Text: out.Choices[0].Message.Content, ModelID: out.Model, RequestedModel: req.Model, Provider: g.Provider(), Usage: llm.Usage{InputTokens: a.InputTokens, OutputTokens: a.OutputTokens, TotalTokens: out.Usage.Total}, FinishReason: out.Choices[0].FinishReason, Latency: time.Since(started)}
	for _, tc := range out.Choices[0].Message.ToolCalls {
		if !json.Valid([]byte(tc.Function.Arguments)) {
			a.ErrorClass = "tool_arguments_invalid"
			return llm.Response{}, errStudyGateway
		}
		response.ToolCalls = append(response.ToolCalls, llm.ToolCall{ID: tc.ID, Name: tc.Function.Name, Args: json.RawMessage(g.scrub(tc.Function.Arguments))})
	}
	a.ResponseBody = string(capture)
	a.Status = "answered"
	return response, nil
}
