package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/workflow"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/httpapi"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/store"
)

// Default-on privacy composition. Startup is DELIBERATELY fail-closed: with no
// dedicated privacy key, or no transactional store the key may seal into, the
// server does not start (a candidate revision therefore never takes traffic),
// and there is no switch that turns protection off. The shared case/source
// authority and processor policy are mandatory. Readiness also requires the
// authenticated HTTP workflow bindings; unknown callers still fail closed.

// privacyHint is the operator-facing fix for a missing privacy key, printed
// to stderr beside the safe fatal log line. It names no secret value.
func privacyHint(err error) string {
	switch {
	case errors.Is(err, enforce.ErrNotProvisioned):
		return "\nNo dedicated privacy key is provisioned, so the server refuses to start (default-on privacy has no off switch).\n" +
			"On Cloud Run create the Secret Manager secret `" + enforce.DefaultSecretName + "` (a base64 key of at least 32 bytes, or a keyring JSON) and grant the service account roles/secretmanager.secretAccessor on it;\n" +
			"for local runs set PRIVACY_KEY to a base64 key of at least 32 bytes."
	case errors.Is(err, enforce.ErrBadKey):
		return "\nThe privacy key material is invalid (needs base64 of at least 32 bytes, or a keyring JSON naming a current key)."
	}
	return ""
}

// requiredGuards are the raw clients and caches the configuration builds; the
// readiness probe fails until every one of them has been wrapped.
func requiredGuards(cfg config.Config, getenv func(string) string) []string {
	roles := []string{"model:primary"}
	if cfg.FallbackEngineModel != "" && cfg.LLMProvider == config.ProviderVertex {
		roles = append(roles, "model:fallback")
	}
	if cfg.JapanEngine && (cfg.LLMProvider == config.ProviderFake ||
		strings.TrimSpace(getenv("JAPAN_LITELLM_BASE_URL")) != "" || strings.TrimSpace(getenv("JAPAN_LITELLM_API_KEY")) != "") {
		roles = append(roles, "model:japan")
	}
	if cfg.VerifierCacheStore != config.VerdictsOff {
		roles = append(roles, "cache:verdicts", "cache:engine")
	}
	if cfg.ADCVDCheck && cfg.ADCVDScopeReader {
		roles = append(roles, "cache:scope-reader")
	}
	return roles
}

// newPrivacy builds the runtime. In smoke mode only a constant-probe runtime
// exists. Otherwise the key and a transactional store are required; a store is
// Firestore when cases are there, durable local FileKV beside File cases, or
// process-local KV for Memory cases. Cloud Run permits only Firestore.
func newPrivacy(ctx context.Context, cfg config.Config, cases store.Cases, smoke bool, getenv func(string) string, logger *slog.Logger) (*enforce.Runtime, error) {
	if smoke {
		return enforce.NewConstantOnly(time.Now), nil
	}
	keys, err := enforce.KeySource{Getenv: getenv}.ResolveKeyring(ctx)
	if err != nil {
		return nil, err
	}
	st, ping, kind, err := newPrivacyStore(cases, getenv)
	if err != nil {
		return nil, err
	}
	policy, err := configuredPrivacyPolicy(cfg, getenv)
	if err != nil {
		return nil, err
	}
	var kv txstore.KV
	if fs, ok := cases.(*store.Firestore); ok {
		kv = fs.PrivacyKV()
	} else if file, ok := cases.(*store.File); ok {
		kv, err = file.PrivacyKV()
		if err != nil {
			return nil, err
		}
	} else {
		kv = txstore.NewMemKV()
	}
	authority, err := workflow.NewAuthority(kv, cases, policy, time.Now)
	if err != nil {
		return nil, err
	}
	if err = authority.Activate(ctx); err != nil {
		return nil, err
	}
	rt, err := enforce.New(enforce.Config{
		Keys: keys, Store: st, Pinger: privacyPinger{ping, authority}, Authorizer: authority,
		Detector: confidential.NewDetector(confidential.NewNER()), Now: time.Now, Policy: policy,
	})
	if err != nil {
		return nil, err
	}
	hooks, ok := cases.(store.PrivacyDeleteHooks)
	if !ok {
		return nil, confidential.ErrInvalidScope
	}
	authority.SetPendingCleanup(st.DeleteCase)
	hooks.SetPrivacyDeleteHook(func(ctx context.Context, id string) error {
		tenant, err := authority.Tenant(ctx, id)
		if err != nil {
			return err
		}
		if err = authority.Tombstone(ctx, id); err != nil {
			return err
		}
		if tenant != "" {
			if err := st.DeleteCase(ctx, tenant, id); err != nil {
				return err
			}
		}
		return authority.FinishDeletion(ctx, id)
	})
	rt.Require(requiredGuards(cfg, getenv)...)
	rt.Require("workflow:bindings")
	logger.Info("privacy runtime on", "store", kind)
	return rt, nil
}

func newPrivacyStore(cases store.Cases, getenv func(string) string) (confidential.Store, enforce.Pinger, string, error) {
	if fs, ok := cases.(*store.Firestore); ok {
		s, err := txstore.New(fs.PrivacyKV())
		if err != nil {
			return nil, nil, "", err
		}
		return s, s, config.CasesFirestore, nil
	}
	if getenv("K_SERVICE") != "" {
		return nil, nil, "", errors.New("privacy: Cloud Run needs CASES_STORE=firestore for the shared privacy store; a process-local store loses every token map on restart")
	}
	if file, ok := cases.(*store.File); ok {
		kv, err := file.PrivacyKV()
		if err != nil {
			return nil, nil, "", err
		}
		s, err := txstore.New(kv)
		if err != nil {
			return nil, nil, "", err
		}
		return s, s, config.CasesFile, nil
	}
	s, err := txstore.New(txstore.NewMemKV())
	if err != nil {
		return nil, nil, "", err
	}
	return s, s, config.CasesMemory, nil
}

// healthChecks are the dependency probes of GET /health?deep=1. The model
// probe is the one registered constant request; the privacy probe covers key,
// store transactions, policy, authorizer wiring and every guard.
func healthChecks(cases store.Cases, model llm.Model, routerModel string, rt *enforce.Runtime) []httpapi.HealthCheck {
	probe := httpapi.ModelProbeRequest(routerModel)
	return []httpapi.HealthCheck{
		httpapi.StoreCheck(cases),
		httpapi.ModelCheck("model", rt.ProbeModel(model, probe), routerModel),
		{Name: "privacy", Run: rt.Check},
	}
}
