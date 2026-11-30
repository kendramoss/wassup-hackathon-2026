package retrieval

import "context"

type queryProjectionKey struct{}
type queryProjection func(context.Context, string) (string, error)

// WithQueryProjection installs the authenticated workflow's semantic query view.
// Only the privacy operation binder may install this in production.
func WithQueryProjection(ctx context.Context, project func(context.Context, string) (string, error)) context.Context {
	return context.WithValue(ctx, queryProjectionKey{}, queryProjection(project))
}

// SemanticQuery preserves public queries and applies an operation's authoritative
// projection before private query text reaches lexical or vector retrieval.
func SemanticQuery(ctx context.Context, text string) (string, error) {
	if project, ok := ctx.Value(queryProjectionKey{}).(queryProjection); ok {
		return project(ctx, text)
	}
	return text, nil
}
