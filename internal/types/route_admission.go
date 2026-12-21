package types

import "context"

// RouteAdmission marks a non-API-key principal that the API-key route gate
// should evaluate as a workspace full-access key for ROUTE ADMISSION ONLY.
//
// It exists to split two concepts that were previously conflated: "may this
// caller traverse this /api/v1 route" (route admission) and "may this caller
// read or write this data" (data authorization). A real TenantAPIKeyScope
// carries both; an NS-SK resolved user must be admitted to API routes like a
// full-access key, but every data decision must still follow the resolved
// user's workspace role and knowledge-base grants.
//
// RouteAdmission deliberately carries no knowledge-base allow-list, no
// capabilities and no data authority. It is written only by server-side
// authentication (never constructed from a request header/query/body) and read
// only by route-level middleware. Data layers keep reading
// TenantAPIKeyScopeFromContext, so a route-admitted principal appears to them
// as the ordinary user it authenticates as.
type RouteAdmission struct {
	// WorkspaceFullAccess makes the API-key route gate evaluate this principal
	// as a tenant-scoped full-access key. Platform-only routes remain closed:
	// the synthetic scope is always tenant-scoped.
	WorkspaceFullAccess bool
}

type routeAdmissionContextKey struct{}

// WithRouteAdmission records a route-admission marker on ctx. It uses an
// unexported key type so it never appears in the CloneContext key table and
// deliberately does not survive a context detach: route admission describes a
// single HTTP request, not background work.
func WithRouteAdmission(ctx context.Context, admission RouteAdmission) context.Context {
	return context.WithValue(ctx, routeAdmissionContextKey{}, admission)
}

// RouteAdmissionFromContext returns the route-admission marker, if any.
func RouteAdmissionFromContext(ctx context.Context) (RouteAdmission, bool) {
	if ctx == nil {
		return RouteAdmission{}, false
	}
	admission, ok := ctx.Value(routeAdmissionContextKey{}).(RouteAdmission)
	return admission, ok
}
