package tenancy

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
)

// ErrMembershipNotFound signals that no membership exists for (tenant_id, user_id).
var ErrMembershipNotFound = errors.New("tenant membership not found")

// TenantContext holds PostgreSQL-verified tenant scope and RBAC permissions for the active request.
type TenantContext struct {
	TenantID         uuid.UUID
	TenantName       string
	TenantStatus     string
	Timezone         string
	Currency         string
	MembershipStatus string
	Role             string
	Permissions      []string
}

// MembershipReader resolves tenant membership and role authorization from PostgreSQL.
type MembershipReader interface {
	GetTenantMembership(ctx context.Context, tenantID uuid.UUID, userID string) (TenantContext, error)
}

type tenantContextKey struct{}

// WithTenantContext stores a verified TenantContext on ctx.
func WithTenantContext(ctx context.Context, tc TenantContext) context.Context {
	return context.WithValue(ctx, tenantContextKey{}, tc)
}

// FromContext retrieves the verified TenantContext from ctx.
func FromContext(ctx context.Context) (TenantContext, bool) {
	tc, ok := ctx.Value(tenantContextKey{}).(TenantContext)
	return tc, ok
}

// RequireTenantAccess enforces server-side tenant membership, active status, and required RBAC permissions.
// Always queries PostgreSQL on every request and denies by default.
func RequireTenantAccess(
	reader MembershipReader,
	auditor audit.Writer,
	logger *slog.Logger,
	requiredPermissions ...string,
) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			identity, ok := auth.IdentityFromContext(r.Context())
			if !ok {
				httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
				return
			}

			rawTenantID := r.PathValue("tenant_id")
			tenantID, err := uuid.Parse(rawTenantID)
			if err != nil {
				httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid tenant_id format", httpx.ErrorDetail{
					Field:  "tenant_id",
					Reason: "must be a valid UUID",
				})
				return
			}

			tc, err := reader.GetTenantMembership(r.Context(), tenantID, identity.UserID)
			if err != nil {
				if errors.Is(err, ErrMembershipNotFound) {
					recordAudit(r.Context(), auditor, logger, audit.Event{
						// tenant_id left nil because the requested tenant may not exist or belong to this actor.
						ActorUserID:  identity.UserID,
						Action:       "authz.tenant_access",
						ResourceType: "tenant",
						ResourceID:   tenantID.String(),
						Outcome:      audit.OutcomeDenied,
						RequestID:    httpx.RequestIDFromContext(r.Context()),
						Metadata:     map[string]any{"reason": "membership_not_found"},
					})
					httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "access to the requested tenant is denied")
					return
				}

				logger.ErrorContext(r.Context(), "failed to resolve tenant membership",
					slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
					slog.String("error", err.Error()),
				)
				httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to verify tenant access")
				return
			}

			if tc.TenantStatus != "active" || tc.MembershipStatus != "active" {
				tid := tc.TenantID
				recordAudit(r.Context(), auditor, logger, audit.Event{
					TenantID:     &tid,
					ActorUserID:  identity.UserID,
					Action:       "authz.tenant_access",
					ResourceType: "tenant",
					ResourceID:   tc.TenantID.String(),
					Outcome:      audit.OutcomeDenied,
					RequestID:    httpx.RequestIDFromContext(r.Context()),
					Metadata: map[string]any{
						"reason":            "inactive_tenant_or_membership",
						"tenant_status":     tc.TenantStatus,
						"membership_status": tc.MembershipStatus,
					},
				})
				httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant or membership is not active")
				return
			}

			for _, perm := range requiredPermissions {
				if !slices.Contains(tc.Permissions, perm) {
					tid := tc.TenantID
					recordAudit(r.Context(), auditor, logger, audit.Event{
						TenantID:     &tid,
						ActorUserID:  identity.UserID,
						Action:       "authz.permission_check",
						ResourceType: "tenant",
						ResourceID:   tc.TenantID.String(),
						Outcome:      audit.OutcomeDenied,
						RequestID:    httpx.RequestIDFromContext(r.Context()),
						Metadata: map[string]any{
							"role":                tc.Role,
							"required_permission": perm,
						},
					})
					httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "insufficient permissions for this tenant")
					return
				}
			}

			ctx := WithTenantContext(r.Context(), tc)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func recordAudit(ctx context.Context, auditor audit.Writer, logger *slog.Logger, event audit.Event) {
	if auditor == nil {
		return
	}
	if err := auditor.Record(ctx, event); err != nil {
		logger.ErrorContext(ctx, "failed to record audit event",
			slog.String("request_id", event.RequestID),
			slog.String("action", event.Action),
			slog.String("error", err.Error()),
		)
	}
}
