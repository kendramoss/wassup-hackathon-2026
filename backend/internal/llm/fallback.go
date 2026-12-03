package llm

import (
	"context"
	"errors"
	"net"
)

// WithFallback returns a Model that calls primary, and, when primary's final
// error (after whatever retries primary already applied) is a 429, a 503 or
// 504, or a deadline, calls fallback once with the same request and Model set
// to fallbackModel. A 400 or an unusable response is returned as-is. An empty
// fallbackModel leaves primary unchanged, which is the default (D56).
func WithFallback(primary, fallback Model, fallbackModel string) Model {
	if fallbackModel == "" {
		return primary
	}
	return &fallingBack{primary: primary, next: fallback, model: fallbackModel}
}

// ConfiguredFallbackModel exposes only the immutable target of this package's
// concrete configured fallback wrapper, not a caller-implemented interface.
func ConfiguredFallbackModel(model Model) string {
	if configured, ok := model.(*fallingBack); ok {
		return configured.model
	}
	return ""
}

// WithFallbackOnUnavailable is WithFallback that also falls back when the
// primary ends in any provider-unavailable error (Unavailable), such as a
// transport failure or retries exhausted on a 500.
func WithFallbackOnUnavailable(primary, fallback Model, fallbackModel string) Model {
	if fallbackModel == "" {
		return primary
	}
	return &fallingBack{primary: primary, next: fallback, model: fallbackModel, onUnavailable: true}
}

type fallingBack struct {
	primary       Model
	next          Model
	model         string
	onUnavailable bool
}

func (f *fallingBack) Provider() string { return f.primary.Provider() }

func (f *fallingBack) Generate(ctx context.Context, req Request) (Response, error) {
	resp, err := f.primary.Generate(ctx, req)
	if err == nil || !(fallbackEligible(err) || f.onUnavailable && Unavailable(err)) {
		if err == nil && resp.RequestedModel == "" {
			resp.RequestedModel = req.Model
		}
		return resp, err
	}
	alt := req
	alt.Model = f.model
	resp, err = f.next.Generate(ctx, alt)
	if err != nil {
		return Response{}, err
	}
	// RequestedModel names the fallback role, whatever version the provider
	// reports; ModelID keeps that resolved version for diagnostics (#344).
	resp.RequestedModel = f.model
	if resp.ModelID == "" {
		resp.ModelID = f.model
	}
	return resp, nil
}

// fallbackEligible is the set of final primary errors that may be answered
// by the fallback model. Other 4xx and bad responses are not.
func fallbackEligible(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var api *APIError
	if errors.As(err, &api) {
		switch api.StatusCode {
		case 429, 503, 504:
			return true
		}
	}
	return false
}
