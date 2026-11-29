package confidential

import "context"

type modelAudienceKey struct{}

// WithModelAudience is used by the trusted in-process MCP adapter after
// discarding outer context values. It conveys no authentication or case access.
func WithModelAudience(ctx context.Context) context.Context {
	return context.WithValue(ctx, modelAudienceKey{}, true)
}
func ModelAudience(ctx context.Context) bool { v, _ := ctx.Value(modelAudienceKey{}).(bool); return v }
