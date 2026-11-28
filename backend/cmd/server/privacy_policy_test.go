package main

import (
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
	"testing"
)

func TestConfiguredPrivacyPolicyBindsEveryActualProcessorWithoutPublishingLocations(t *testing.T) {
	cfg := config.Config{LLMProvider: config.ProviderVertex, GCPProject: "demo-privacy-test", GCPLocation: "region-a", FallbackEngineModel: "fallback", FallbackEngineLocation: "region-b", JapanEngine: true}
	env := getenvOf(map[string]string{"JAPAN_LITELLM_BASE_URL": "https://processor.example.test/v1"})
	first, err := configuredPrivacyPolicy(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	cfg.FallbackEngineLocation = "region-c"
	second, err := configuredPrivacyPolicy(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	if first.Recipient == second.Recipient {
		t.Fatal("fallback recipient change not bound")
	}
	third, err := configuredPrivacyPolicy(cfg, getenvOf(map[string]string{"JAPAN_LITELLM_BASE_URL": "https://other.example.test/v1", "PRIVACY_POLICY_VERSION": "2"}))
	if err != nil {
		t.Fatal(err)
	}
	if third.Recipient == second.Recipient || third.Version != 2 {
		t.Fatal("Japan recipient/version not bound")
	}
	if _, err := configuredPrivacyPolicy(config.Config{}, getenvOf(nil)); err == nil {
		t.Fatal("unknown processor accepted")
	}
}
