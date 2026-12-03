package service

import "context"

type adminMonitorScopeKey struct{}

// WithAdminMonitorScope is set exclusively by authenticated administrator routes.
// Never infer this scope from a client query string or request body.
func WithAdminMonitorScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, adminMonitorScopeKey{}, true)
}
func IsAdminMonitorScope(ctx context.Context) bool {
	value, _ := ctx.Value(adminMonitorScopeKey{}).(bool)
	return value
}
