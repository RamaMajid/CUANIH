package identity

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

// MeResponse matches the Phase 2 OpenAPI MeResponse schema.
type MeResponse struct {
	UserID      string              `json:"user_id"`
	Email       string              `json:"email"`
	DisplayName *string             `json:"display_name"`
	Memberships []MembershipSummary `json:"memberships"`
}

// TenantContextResponse matches the Phase 2 OpenAPI TenantContextResponse schema.
type TenantContextResponse struct {
	TenantID      uuid.UUID `json:"tenant_id"`
	TenantName    string    `json:"tenant_name"`
	Timezone      string    `json:"timezone"`
	Currency      string    `json:"currency"`
	Role          string    `json:"role"`
	Permissions   []string  `json:"permissions"`
	ServerTimeUTC string    `json:"server_time_utc"`
}

// Handler serves Phase 2 identity and tenant-context endpoints.
type Handler struct {
	repo   Repository
	logger *slog.Logger
	now    func() time.Time
}

// NewHandler creates an identity HTTP handler.
func NewHandler(repo Repository, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		repo:   repo,
		logger: logger,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// HandleMe serves GET /api/v1/me.
func (h *Handler) HandleMe(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	memberships, err := h.repo.ListUserMemberships(r.Context(), id.UserID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to list user memberships",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load user profile")
		return
	}
	if memberships == nil {
		memberships = []MembershipSummary{}
	}

	httpx.WriteJSON(w, http.StatusOK, MeResponse{
		UserID:      id.UserID,
		Email:       id.Email,
		DisplayName: id.DisplayName,
		Memberships: memberships,
	})
}

// HandleTenantContext serves GET /api/v1/tenants/{tenant_id}/context.
func (h *Handler) HandleTenantContext(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return
	}

	perms := tc.Permissions
	if perms == nil {
		perms = []string{}
	}

	httpx.WriteJSON(w, http.StatusOK, TenantContextResponse{
		TenantID:      tc.TenantID,
		TenantName:    tc.TenantName,
		Timezone:      tc.Timezone,
		Currency:      tc.Currency,
		Role:          tc.Role,
		Permissions:   perms,
		ServerTimeUTC: h.now().UTC().Format(time.RFC3339),
	})
}
