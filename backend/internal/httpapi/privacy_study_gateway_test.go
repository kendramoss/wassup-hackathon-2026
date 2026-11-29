package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type recordingProgramme struct {
	mu         sync.Mutex
	available  int64
	reserved   map[string]int64
	settled    map[string]int64
	deny       bool
	failSettle bool
}

func (b *recordingProgramme) Reserve(_ context.Context, r studyReserveRequest) (studyReservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.deny || r.WorstNanos <= 0 || r.WorstNanos > b.available || b.reserved[r.ID] != 0 {
		return studyReservation{}, errors.New("reservation denied")
	}
	b.available -= r.WorstNanos
	b.reserved[r.ID] = r.WorstNanos
	return studyReservation{ID: r.ID, WorstNanos: r.WorstNanos}, nil
}
func (b *recordingProgramme) MarkSent(_ context.Context, r studyReservation) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.deny || b.reserved[r.ID] != r.WorstNanos {
		return errors.New("sent transition refused")
	}
	return nil
}
func (b *recordingProgramme) Incident(_ context.Context, r studyReservation, amount int64, reason string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failSettle || b.reserved[r.ID] != r.WorstNanos || amount < r.WorstNanos {
		return errors.New("incident refused")
	}
	b.available += r.WorstNanos - amount
	delete(b.reserved, r.ID)
	b.settled[r.ID] = amount
	b.deny = true
	return nil
}
func (b *recordingProgramme) Settle(_ context.Context, r studyReservation, amount int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failSettle || b.reserved[r.ID] != r.WorstNanos || amount < 0 || amount > r.WorstNanos {
		return errors.New("settlement refused")
	}
	b.available += r.WorstNanos - amount
	delete(b.reserved, r.ID)
	b.settled[r.ID] = amount
	return nil
}

func gatewayFixture(t *testing.T, handler http.HandlerFunc) (*studyGateway, *recordingProgramme, *httptest.Server) {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	b := &recordingProgramme{available: 1_000_000_000, reserved: map[string]int64{}, settled: map[string]int64{}}
	var receipts []studyWireAttempt
	m, e := newStudyGateway(studyGatewayConfig{BaseURL: s.URL, Key: "synthetic-study-key", Model: "fixture-model", AllowedResolved: []string{"fixture-model"},
		Coordinator: b, AllowLoopback: true, MaxInputTokens: 40000, MaxOutputTokens: 1024, MaxCellAttempts: 2,
		InputNanosPerMillion: 1_000_000_000, OutputNanosPerMillion: 2_000_000_000,
		Capture: func(a studyWireAttempt) error { receipts = append(receipts, a); return nil }})
	if e != nil {
		t.Fatal(e)
	}
	m.captureForTest = &receipts
	return m, b, s
}
func answerGateway(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"model":"fixture-model","choices":[{"message":{"role":"assistant","content":"{\"origin_country\":\"Mexico\",\"essential_character\":\"motor\",\"decisive_step\":\"assembly\",\"confidence\":0.7,\"reasoning\":\"manufacturing\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":125,"completion_tokens_details":{"reasoning_tokens":25}}}`))
}
func studyRequest() llm.Request {
	return llm.Request{Model: "fixture-model", System: "Use only manufacturing facts.", Messages: []llm.Message{{Role: llm.RoleUser, Content: "Assembly occurs in Mexico."}}, MaxOutputTokens: 512}
}

func TestPrivacyGatewayReservationBeforeActualSDKWire(t *testing.T) {
	var body map[string]any
	m, b, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		bAuth := r.Header.Get("Authorization")
		if bAuth != "Bearer synthetic-study-key" {
			t.Error("missing synthetic authorization")
		}
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
			t.Error(e)
		}
		answerGateway(w)
	})
	r, e := m.Generate(studyCellContext(context.Background(), "U-D-fixture/automatic_tokenization/0"), studyRequest())
	if e != nil {
		t.Fatal(e)
	}
	if r.Usage.OutputTokens != 25 || r.ModelID != "fixture-model" {
		t.Fatalf("usage/model not materialized: %+v", r)
	}
	if body["temperature"] != float64(0) || body["seed"] != float64(llm.Seed) || body["max_tokens"] != float64(512) {
		t.Fatalf("not actual SDK request: %+v", body)
	}
	cache, _ := body["cache"].(map[string]any)
	if cache["no-cache"] != true {
		t.Fatal("gateway response cache is not bypassed")
	}
	if len(b.reserved) != 0 || len(b.settled) != 1 {
		t.Fatal("attempt not settled exactly once")
	}
	if len(*m.captureForTest) != 1 {
		t.Fatal("wire receipt missing")
	}
	a := (*m.captureForTest)[0]
	if a.Status != "answered" || !a.Sent || a.InputTokens != 100 || a.OutputTokens != 25 || a.CostNanos <= 0 {
		t.Fatalf("invalid attempt: %+v", a)
	}
	encoded, _ := json.Marshal(a)
	if strings.Contains(string(encoded), "synthetic-study-key") || strings.Contains(string(encoded), "127.0.0.1") {
		t.Fatal("credential or endpoint in receipt")
	}
}

func TestPrivacyGatewayBudgetAndUnknownContextRefuseBeforeWire(t *testing.T) {
	calls := 0
	m, b, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls++; answerGateway(w) })
	if _, e := m.Generate(context.Background(), studyRequest()); e == nil {
		t.Fatal("unbound request admitted")
	}
	b.deny = true
	if _, e := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest()); e == nil {
		t.Fatal("unreserved request admitted")
	}
	if calls != 0 || len(*m.captureForTest) != 0 {
		t.Fatal("budget refusal reached wire")
	}
}

func TestPrivacyGatewayNeverFollowsRedirectOrLeaksBackendError(t *testing.T) {
	redirected := 0
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected++; answerGateway(w) }))
	defer dest.Close()
	m, b, s := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", dest.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
		_, _ = w.Write([]byte("synthetic-study-key " + dest.URL))
	})
	_, e := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
	if e == nil || strings.Contains(e.Error(), s.URL) || strings.Contains(e.Error(), "synthetic-study-key") || redirected != 0 {
		t.Fatalf("unsafe redirect: %v", e)
	}
	if len(b.reserved) != 0 || len(*m.captureForTest) != 1 {
		t.Fatal("redirect settlement/receipt missing")
	}
	a := (*m.captureForTest)[0]
	if a.CostNanos != a.ReservedNanos || a.Status != "error" {
		t.Fatal("uncertain HTTP request was not charged conservatively")
	}
}

func TestPrivacyGatewayRefusesBinaryAndAttemptReplay(t *testing.T) {
	calls := 0
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls++; answerGateway(w) })
	ctx := studyCellContext(context.Background(), "U-D-test/automatic_tokenization/0")
	r := studyRequest()
	r.Messages[0].Parts = []llm.Part{{MIMEType: "image/png", Data: []byte("original")}}
	if _, e := m.Generate(ctx, r); e == nil || calls != 0 {
		t.Fatal("original media reached wire")
	}
	for i := 0; i < 2; i++ {
		if _, e := m.Generate(ctx, studyRequest()); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := m.Generate(ctx, studyRequest()); e == nil || calls != 2 {
		t.Fatal("attempt bound bypassed")
	}
}

func TestPrivacyGatewayClosedWithoutProgrammeCoordinator(t *testing.T) {
	_, e := newStudyGateway(studyGatewayConfig{BaseURL: "https://example.invalid", Key: "synthetic", Model: "fixture-model"})
	if !errors.Is(e, errStudyCoordinatorUnavailable) {
		t.Fatalf("missing shared coordinator not explicit: %v", e)
	}
}

func TestPrivacyGatewayRecordingFactoryCannotEnableRealEndpoint(t *testing.T) {
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("factory validation sent a request") })
	for _, base := range []string{"https://example.invalid", "http://192.0.2.1", "http://127.0.0.1:9/other", "http://127.0.0.1:9?key=synthetic", "http://user@127.0.0.1:9"} {
		cfg := m.cfg
		cfg.BaseURL = base
		if _, err := newStudyGateway(cfg); err == nil {
			t.Fatalf("recording factory admitted non-recording endpoint")
		}
	}
}

func TestPrivacyGatewaySettlementFailureLatchesClosed(t *testing.T) {
	calls := 0
	m, b, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls++; answerGateway(w) })
	b.failSettle = true
	ctx := studyCellContext(context.Background(), "U-D-test/original/0")
	if _, e := m.Generate(ctx, studyRequest()); e == nil {
		t.Fatal("settlement failure accepted")
	}
	if _, e := m.Generate(ctx, studyRequest()); e == nil || calls != 1 || len(b.reserved) != 1 {
		t.Fatal("unsettled reservation not retained/latched")
	}
}

func TestPrivacyGatewayMissingOrInconsistentUsageIsNotFree(t *testing.T) {
	for _, usage := range []string{`{}`, `{"prompt_tokens":100,"completion_tokens":20}`, `{"prompt_tokens":100,"completion_tokens":20,"total_tokens":5}`} {
		t.Run(usage, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"model":"fixture-model","choices":[{"message":{"content":"answer"}}],"usage":` + usage + `}`))
			})
			if _, err := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest()); err == nil {
				t.Fatal("missing or contradictory usage accepted as known actual cost")
			}
			a := (*m.captureForTest)[0]
			if a.CostNanos != a.ReservedNanos || a.Status != "error" {
				t.Fatal("unknown usage treated as free")
			}
		})
	}
}

func TestPrivacyGatewayUsesHigherReportedCostAndHaltsOnPriceViolation(t *testing.T) {
	for _, reported := range []string{"0.001", "0.9", "NaN"} {
		t.Run(reported, func(t *testing.T) {
			calls := 0
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("X-Litellm-Response-Cost", reported)
				answerGateway(w)
			})
			ctx := studyCellContext(context.Background(), "U-D-test/original/0")
			_, err := m.Generate(ctx, studyRequest())
			if reported == "0.001" {
				if err != nil || (*m.captureForTest)[0].CostNanos != 1_000_000 {
					t.Fatal("higher actual reported charge was discarded")
				}
				return
			}
			if err == nil {
				t.Fatal("invalid or over-reservation actual cost accepted")
			}
			if _, err = m.Generate(ctx, studyRequest()); err == nil || calls != 1 {
				t.Fatal("price inconsistency did not halt future sends")
			}
		})
	}
}

func TestPrivacyGatewayTimeoutRetainsWorstCaseCharge(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	m, b, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	m.client.Timeout = 30 * time.Millisecond
	_, e := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
	if e == nil || len(b.reserved) != 0 || len(b.settled) != 1 {
		t.Fatal("timeout not conservatively settled")
	}
	if a := (*m.captureForTest)[0]; a.CostNanos != a.ReservedNanos || !a.Sent {
		t.Fatal("timeout treated as free")
	}
}
