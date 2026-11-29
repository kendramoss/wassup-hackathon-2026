package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

const chargeUsageBody = `{"model":"fixture-model","choices":[{"message":{"content":"manufacturing answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":2100,"completion_tokens_details":{"reasoning_tokens":2000}}}`

// Reserve at the conservative Argon-class tariff 7.2/36 USD per million while
// the usage charge tariff is the Flash-class .75/3.75. JSON keeps the RED a
// behavioural failure: old code ignores the charge fields and prices usage at
// the hold tariff.
const splitRateProfile = `{"InputNanosPerMillion":7200000000,"OutputNanosPerMillion":36000000000,"ChargeInputNanosPerMillion":750000000,"ChargeOutputNanosPerMillion":3750000000,"BillingMaxInputTokens":40000,"BillingMaxOutputTokens":4096}`

func splitRateGateway(t *testing.T, header string, body string) (*studyGateway, *recordingProgramme) {
	t.Helper()
	m, b, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if header != "" {
			w.Header().Set("X-Litellm-Response-Cost", header)
		}
		_, _ = w.Write([]byte(body))
	})
	if json.Unmarshal([]byte(splitRateProfile), &m.cfg) != nil {
		t.Fatal("synthetic profile invalid")
	}
	return m, b
}

func receiptFields(t *testing.T, m *studyGateway) (studyWireAttempt, map[string]any) {
	t.Helper()
	if len(*m.captureForTest) != 1 {
		t.Fatalf("expected one receipt, got %d", len(*m.captureForTest))
	}
	a := (*m.captureForTest)[0]
	encoded, _ := json.Marshal(a)
	var fields map[string]any
	if json.Unmarshal(encoded, &fields) != nil {
		t.Fatal("receipt not JSON")
	}
	return a, fields
}

func TestPrivacyGatewayUsageIsChargedAtChargeTariffNotHoldTariff(t *testing.T) {
	m, b := splitRateGateway(t, "", chargeUsageBody)
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err != nil {
		t.Fatal(err)
	}
	a, fields := receiptFields(t, m)
	// hold: 40000*7.2 + 4096*36 USD/M + 0.001 margin; usage: 100*.75 + 2000*3.75 USD/M.
	if a.ReservedNanos != 436_456_000 || a.CostNanos != 7_575_000 || b.settled[a.ID] != 7_575_000 {
		t.Fatalf("usage priced at hold tariff or hold not conservative: %+v settled %v", a, b.settled)
	}
	if fields["estimated_usage_nanos"] != float64(7_575_000) || fields["charge_basis"] != "usage_estimate_charge_tariff" {
		t.Fatalf("receipt does not label usage estimate: %v %v", fields["estimated_usage_nanos"], fields["charge_basis"])
	}
	if _, present := fields["reported_cost_nanos"]; present {
		t.Fatal("estimate presented as a reported bill")
	}
}

func TestPrivacyGatewayLegacyEqualTariffReceiptLabelsEstimate(t *testing.T) {
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { answerGateway(w) })
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-legacy/original/0"), studyRequest()); err != nil {
		t.Fatal(err)
	}
	a, fields := receiptFields(t, m)
	if a.CostNanos != 150_000 || fields["estimated_usage_nanos"] != float64(150_000) || fields["charge_basis"] != "usage_estimate_charge_tariff" {
		t.Fatalf("legacy default tariff changed or unlabeled: %+v %v", a, fields)
	}
}

func TestPrivacyGatewayKnownHigherReportedBillIsBookedAndLabeled(t *testing.T) {
	m, _ := splitRateGateway(t, "0.01", chargeUsageBody)
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err != nil {
		t.Fatal(err)
	}
	a, fields := receiptFields(t, m)
	if a.CostNanos != 10_000_000 || a.ReportedCostNanos == nil || *a.ReportedCostNanos != 10_000_000 || fields["estimated_usage_nanos"] != float64(7_575_000) || fields["charge_basis"] != "reported_bill" {
		t.Fatalf("higher reported bill undercounted or mislabeled: %+v %v", a, fields)
	}
}

func TestPrivacyGatewayLowerReportedBillDoesNotReduceConservativeEstimate(t *testing.T) {
	m, _ := splitRateGateway(t, "0.001", chargeUsageBody)
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err != nil {
		t.Fatal(err)
	}
	a, fields := receiptFields(t, m)
	if a.CostNanos != 7_575_000 || a.ReportedCostNanos == nil || *a.ReportedCostNanos != 1_000_000 || fields["charge_basis"] != "usage_estimate_exceeds_reported" {
		t.Fatalf("conservative estimate called a bill or discarded: %+v %v", a, fields)
	}
}

func TestPrivacyGatewayUnknownUsageKeepsReserveAndNeverLabelsItABill(t *testing.T) {
	for _, header := range []string{"", "0.001"} {
		m, b := splitRateGateway(t, header, `{"model":"fixture-model","choices":[{"message":{"content":"answer"}}],"usage":{}}`)
		if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err == nil {
			t.Fatal("missing usage accepted")
		}
		a, fields := receiptFields(t, m)
		if !a.Sent || a.CostNanos != a.ReservedNanos || b.settled[a.ID] != a.ReservedNanos || fields["charge_basis"] != "reserve_bound_uncertain" || fields["estimated_usage_nanos"] != float64(0) {
			t.Fatalf("uncertain SENT attempt released or mislabeled (header %q): %+v %v", header, a, fields)
		}
	}
}

func TestPrivacyGatewayTransportUncertaintyIsLabeledReserveBound(t *testing.T) {
	m, _ := splitRateGateway(t, "", "")
	m.endpoint = "http://127.0.0.1:1/v1/chat/completions"
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err == nil {
		t.Fatal("transport failure accepted")
	}
	a, fields := receiptFields(t, m)
	if !a.Sent || a.CostNanos != a.ReservedNanos || fields["charge_basis"] != "reserve_bound_uncertain" {
		t.Fatalf("uncertain transport mislabeled: %+v %v", a, fields)
	}
}

func TestPrivacyGatewayNotSentCancellationIsLabeledZero(t *testing.T) {
	m, _ := splitRateGateway(t, "", chargeUsageBody)
	ctx, cancel := context.WithCancel(studyCellContext(context.Background(), "U-D-charge/original/0"))
	m.cfg.Coordinator = cancelOnReserve{m.cfg.Coordinator, cancel}
	if _, err := m.Generate(ctx, studyRequest()); err == nil {
		t.Fatal("canceled request accepted")
	}
	a, fields := receiptFields(t, m)
	if a.Sent || a.CostNanos != 0 || fields["charge_basis"] != "not_sent_zero" {
		t.Fatalf("unsent attempt mislabeled: %+v %v", a, fields)
	}
}

type cancelOnReserve struct {
	studyProgrammeCoordinator
	cancel context.CancelFunc
}

func (c cancelOnReserve) Reserve(ctx context.Context, r studyReserveRequest) (studyReservation, error) {
	res, err := c.studyProgrammeCoordinator.Reserve(ctx, r)
	c.cancel()
	return res, err
}

func TestPrivacyGatewayReportedOverReserveStillRecordsFullKnownChargeIncident(t *testing.T) {
	m, b := splitRateGateway(t, "0.5", chargeUsageBody)
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err == nil {
		t.Fatal("over-reservation bill accepted")
	}
	a, fields := receiptFields(t, m)
	if a.CostNanos != 500_000_000 || b.settled[a.ID] != 500_000_000 || !b.deny || a.ErrorClass != "cost_bound_exceeded" || fields["charge_basis"] != "reported_bill_exceeds_reserve" {
		t.Fatalf("overrun incident undercounted or mislabeled: %+v %v", a, fields)
	}
}

func TestPrivacyGatewayTokenOverrunUsesChargeTariffEstimateAndHalts(t *testing.T) {
	over := `{"model":"fixture-model","choices":[{"message":{"content":"answer"}}],"usage":{"prompt_tokens":50000,"completion_tokens":20,"total_tokens":50020}}`
	m, b := splitRateGateway(t, "", over)
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err == nil {
		t.Fatal("token overrun accepted")
	}
	a, fields := receiptFields(t, m)
	// 50000*.75 + 20*3.75 USD/M is below the hold, so the hold stays booked.
	if a.CostNanos != a.ReservedNanos || fields["estimated_usage_nanos"] != float64(37_575_000) || fields["charge_basis"] != "reserve_bound_token_overrun" || !b.deny {
		t.Fatalf("token overrun not accounted: %+v %v", a, fields)
	}
}

func TestPrivacyGatewayChargeRatePairIsIndependentlyValidated(t *testing.T) {
	m, _ := splitRateGateway(t, "", chargeUsageBody)
	for _, encoded := range []string{
		`{"ChargeInputNanosPerMillion":0,"ChargeOutputNanosPerMillion":3750000000}`,
		`{"ChargeInputNanosPerMillion":750000000,"ChargeOutputNanosPerMillion":0}`,
		`{"ChargeInputNanosPerMillion":-1,"ChargeOutputNanosPerMillion":3750000000}`,
		`{"ChargeInputNanosPerMillion":7200000001,"ChargeOutputNanosPerMillion":3750000000}`,
		`{"ChargeInputNanosPerMillion":750000000,"ChargeOutputNanosPerMillion":36000000001}`,
		`{"ChargeInputNanosPerMillion":1000000000001,"ChargeOutputNanosPerMillion":3750000000}`,
	} {
		cfg := m.cfg
		if json.Unmarshal([]byte(encoded), &cfg) != nil {
			t.Fatal("test profile invalid")
		}
		if _, err := newStudyGateway(cfg); err == nil {
			t.Fatalf("partial, invalid or hold-undercutting charge pair admitted: %s", encoded)
		}
	}
	cfg := m.cfg
	if _, err := newStudyGateway(cfg); err != nil {
		t.Fatalf("valid split pair refused: %v", err)
	}
}

func TestPrivacyGatewayAdmittedConstructionRequiresExplicitChargePair(t *testing.T) {
	m, _ := splitRateGateway(t, "", chargeUsageBody)
	cfg := m.cfg
	if json.Unmarshal([]byte(`{"RequireExplicitChargeRates":true,"ChargeInputNanosPerMillion":0,"ChargeOutputNanosPerMillion":0}`), &cfg) != nil {
		t.Fatal("test profile invalid")
	}
	if _, err := newStudyGateway(cfg); err == nil {
		t.Fatal("admitted construction defaulted charge tariff to the hold tariff")
	}
	if json.Unmarshal([]byte(`{"RequireExplicitChargeRates":true,"ChargeInputNanosPerMillion":750000000,"ChargeOutputNanosPerMillion":3750000000}`), &cfg) != nil {
		t.Fatal("test profile invalid")
	}
	if _, err := newStudyGateway(cfg); err != nil {
		t.Fatalf("explicit pair refused: %v", err)
	}
}

func TestPrivacyGatewaySettleFailureReceiptKeepsReserveAndEvidence(t *testing.T) {
	m, b := splitRateGateway(t, "0.01", chargeUsageBody)
	b.failSettle = true
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err == nil {
		t.Fatal("settlement failure accepted")
	}
	a, fields := receiptFields(t, m)
	if a.Status != "error" || a.ErrorClass != "settlement_failed" || a.CostNanos != a.ReservedNanos || fields["charge_basis"] != "reserve_bound_uncertain" {
		t.Fatalf("unsettled receipt claims a booked estimate/bill: %+v %v", a, fields)
	}
	if a.ReportedCostNanos == nil || *a.ReportedCostNanos != 10_000_000 || fields["estimated_usage_nanos"] != float64(7_575_000) || len(b.reserved) != 1 {
		t.Fatalf("evidence lost or reservation released: %+v", a)
	}
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/1"), studyRequest()); err == nil {
		t.Fatal("latch not retained")
	}
}

func TestPrivacyGatewayIncidentFailureReceiptKeepsKnownHigherCharge(t *testing.T) {
	m, b := splitRateGateway(t, "0.5", chargeUsageBody)
	b.failSettle = true
	if _, err := m.Generate(studyCellContext(context.Background(), "U-D-charge/original/0"), studyRequest()); err == nil {
		t.Fatal("incident failure accepted")
	}
	a, fields := receiptFields(t, m)
	if a.Status != "error" || a.ErrorClass != "settlement_failed" || a.CostNanos != 500_000_000 || fields["charge_basis"] != "reserve_bound_uncertain" {
		t.Fatalf("known higher charge lowered or ledger completion claimed: %+v %v", a, fields)
	}
	if a.ReportedCostNanos == nil || *a.ReportedCostNanos != 500_000_000 || len(b.reserved) != 1 {
		t.Fatalf("evidence lost or reservation released: %+v", a)
	}
}
