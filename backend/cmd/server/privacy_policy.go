package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
)

func configuredPrivacyPolicy(cfg config.Config, getenv func(string) string) (confidential.Policy, error) {
	if cfg.LLMProvider != config.ProviderFake && cfg.LLMProvider != config.ProviderVertex {
		return confidential.Policy{}, confidential.ErrUntrustedPolicy
	}
	version := uint64(1)
	if v := strings.TrimSpace(getenv("PRIVACY_POLICY_VERSION")); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n == 0 {
			return confidential.Policy{}, confidential.ErrUntrustedPolicy
		}
		version = n
	}
	if cfg.LLMProvider == config.ProviderVertex && (cfg.GCPProject == "" || cfg.GCPLocation == "") {
		return confidential.Policy{}, confidential.ErrUntrustedPolicy
	}
	b, err := json.Marshal(struct {
		Provider, Project, Location, FallbackModel, FallbackLocation, JapanURL string
		Japan                                                                  bool
	}{cfg.LLMProvider, cfg.GCPProject, cfg.GCPLocation, cfg.FallbackEngineModel, cfg.FallbackEngineLocation, strings.TrimRight(strings.TrimSpace(getenv("JAPAN_LITELLM_BASE_URL")), "/"), cfg.JapanEngine})
	if err != nil {
		return confidential.Policy{}, confidential.ErrUntrustedPolicy
	}
	h := sha256.Sum256(b)
	return confidential.NewPolicy("product-default", uint32(version), "processors_"+hex.EncodeToString(h[:]), 30*time.Minute)
}

type privacyPinger struct {
	store     enforce.Pinger
	authority *workflow.Authority
}

func (p privacyPinger) Ping(ctx context.Context, id string) error {
	if err := p.authority.Current(ctx); err != nil {
		return err
	}
	return p.store.Ping(ctx, id)
}
