package llm

import (
	"context"
	"testing"
)

type untrustedFallbackClaim struct{}

func (untrustedFallbackClaim) Provider() string { return "fake" }
func (untrustedFallbackClaim) Generate(context.Context, Request) (Response, error) {
	return Response{}, nil
}
func (untrustedFallbackClaim) ConfiguredFallbackModel() string { return "unapproved-model" }

func TestConfiguredFallbackSelectionComesOnlyFromConcreteWrapper(t *testing.T) {
	primary, fallback := FakeText("primary"), FakeText("fallback")
	if got := ConfiguredFallbackModel(WithFallback(primary, fallback, "configured-model")); got != "configured-model" {
		t.Fatal("actual configured target missing")
	}
	for _, model := range []Model{nil, primary, untrustedFallbackClaim{}, WithFallback(primary, fallback, "")} {
		if got := ConfiguredFallbackModel(model); got != "" {
			t.Fatal("unconfigured or caller-implemented selection accepted")
		}
	}
}
