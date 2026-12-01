package main

import (
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/spend"
)

func TestJapanAuthorityReusedConfiguredFallbackRetainsPrivacy(t *testing.T) {
	t.Setenv("JAPAN_LITELLM_BASE_URL", "")
	t.Setenv("JAPAN_LITELLM_API_KEY", "")
	privacy := newTestPrivacy(t)
	primary := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) { return llm.Response{}, &llm.APIError{StatusCode: 503} }}
	fallback := llm.FakeText(`{"outcome":"undetermined","criterion":"NONE","origin_country":"","deciding_rule":"Missing materials","confidence":0.5,"reasoning":"Offline compatibility response.","cited_rulings":[]}`)
	stack := llm.WithFallback(privacy.rt.GuardModel(primary, "primary"), privacy.rt.GuardModel(fallback, "fallback"), "configured-fallback")
	// The production-provider branch reuses the supplied already-built stack;
	// no Vertex or other external provider client is constructed by this test.
	authority, err := japanAuthority(config.Config{LLMProvider: config.ProviderVertex, JapanEngine: true, EngineModel: "configured-primary"}, stack, spend.New(spend.NewMemory(), 100), privacy.rt, quiet())
	if err != nil {
		t.Fatal(err)
	}
	ctx := privacy.ctx(t, "japan-fallback-production")
	c := domain.Case{Date: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), Japan: &domain.JapanInput{Agreement: "JP-UK CEPA", HS: "9113.90"}, Facts: "Contact: Tarquin Oddleigh at person@example.test. Assembly in Vietnam; material origins are missing."}
	result, err := authority.Engine.Predict(ctx, c)
	if err != nil || len(primary.Calls()) != 1 || len(fallback.Calls()) != 1 || result.Prediction.Trace.ModelID != "configured-fallback" {
		t.Fatalf("production composition did not fall back: error%v primary%d fallback%d", err, len(primary.Calls()), len(fallback.Calls()))
	}
	for _, request := range []llm.Request{primary.Calls()[0], fallback.Calls()[0]} {
		body := request.Messages[0].Content
		if strings.Contains(body, "Oddleigh") || strings.Contains(body, "person@example.test") || !strings.Contains(body, "TRADE AGREEMENT: JP-UK CEPA") || !strings.Contains(body, "[JP-UK CEPA Annex") {
			t.Fatal("private fallback or public legal boundary changed")
		}
	}
}
