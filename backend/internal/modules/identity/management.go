package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

var (
	ErrUserNotFound   = errors.New("no registered user found with that email")
	ErrMemberNotFound = errors.New("tenant membership not found")
	ErrLastOwner      = errors.New("cannot remove or suspend the last active owner of this business")
	ErrInvalidRole    = errors.New("role must be owner, staff, or analyst")
	ErrInvalidStatus  = errors.New("status must be active or suspended")
)

const maxManageBodyBytes = 64 << 10 // 64 KiB

// TenantMember represents a user belonging to a tenant workspace.
type TenantMember struct {
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateTenantInput is the JSON payload for POST /api/v1/tenants.
type CreateTenantInput struct {
	Name         string `json:"name"`
	Timezone     string `json:"timezone"`
	CurrencyCode string `json:"currency_code"`
}

// AddMemberInput is the JSON payload for POST /api/v1/tenants/{tenant_id}/members.
type AddMemberInput struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

// UpdateMemberInput is the JSON payload for PATCH /api/v1/tenants/{tenant_id}/members/{member_user_id}.
type UpdateMemberInput struct {
	Role   string `json:"role,omitempty"`
	Status string `json:"status,omitempty"`
}

// ManagementRepository extends Repository with tenant onboarding and team member management.
type ManagementRepository interface {
	CreateTenantWithOwner(ctx context.Context, userID, name, timezone, currencyCode string) (MembershipSummary, error)
	ListTenantMembers(ctx context.Context, tenantID uuid.UUID) ([]TenantMember, error)
	AddTenantMemberByEmail(ctx context.Context, tenantID uuid.UUID, email, roleName string) (TenantMember, error)
	UpdateTenantMember(ctx context.Context, tenantID uuid.UUID, memberUserID, roleName, status string) (TenantMember, error)
}

func (r *PostgresRepository) CreateTenantWithOwner(ctx context.Context, userID, name, timezone, currencyCode string) (MembershipSummary, error) {
	tenantID := uuid.New()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return MembershipSummary{}, fmt.Errorf("starting tenant creation tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`INSERT INTO tenants (id, name, status, timezone, currency_code) VALUES ($1, $2, 'active', $3, $4)`,
		tenantID, name, timezone, currencyCode,
	); err != nil {
		return MembershipSummary{}, fmt.Errorf("creating tenant: %w", err)
	}

	var ownerRoleID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE name = 'owner'`).Scan(&ownerRoleID); err != nil {
		return MembershipSummary{}, fmt.Errorf("resolving owner role: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO memberships (id, tenant_id, user_id, role_id, status) VALUES ($1, $2, $3, $4, 'active')`,
		uuid.New(), tenantID, userID, ownerRoleID,
	); err != nil {
		return MembershipSummary{}, fmt.Errorf("creating owner membership: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return MembershipSummary{}, fmt.Errorf("committing tenant creation: %w", err)
	}

	return MembershipSummary{
		TenantID:   tenantID,
		TenantName: name,
		Role:       "owner",
		Status:     "active",
	}, nil
}

func (r *PostgresRepository) ListTenantMembers(ctx context.Context, tenantID uuid.UUID) ([]TenantMember, error) {
	items := make([]TenantMember, 0)
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		const q = `
			SELECT m.user_id, COALESCE(u.email, ''), COALESCE(u.name, ''), ro.name, m.status, m.created_at
			FROM memberships m
			INNER JOIN roles ro ON ro.id = m.role_id
			LEFT JOIN "user" u ON u.id = m.user_id
			WHERE m.tenant_id = $1
			ORDER BY m.created_at ASC, m.user_id ASC
		`
		rows, err := tx.Query(ctx, q, tenantID)
		if err != nil {
			return fmt.Errorf("listing tenant members: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var tm TenantMember
			if err := rows.Scan(&tm.UserID, &tm.Email, &tm.Name, &tm.Role, &tm.Status, &tm.CreatedAt); err != nil {
				return fmt.Errorf("scanning tenant member: %w", err)
			}
			items = append(items, tm)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (r *PostgresRepository) AddTenantMemberByEmail(ctx context.Context, tenantID uuid.UUID, email, roleName string) (TenantMember, error) {
	var member TenantMember
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var (
			targetUserID string
			targetEmail  string
			targetName   string
		)
		if err := tx.QueryRow(ctx,
			`SELECT id, email, COALESCE(name, '') FROM "user" WHERE LOWER(email) = LOWER($1) LIMIT 1`,
			email,
		).Scan(&targetUserID, &targetEmail, &targetName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrUserNotFound
			}
			return fmt.Errorf("looking up user by email: %w", err)
		}

		var roleID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE name = $1`, roleName).Scan(&roleID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidRole
			}
			return fmt.Errorf("looking up role: %w", err)
		}

		var createdAt time.Time
		if err := tx.QueryRow(ctx, `
			INSERT INTO memberships (id, tenant_id, user_id, role_id, status)
			VALUES ($1, $2, $3, $4, 'active')
			ON CONFLICT (tenant_id, user_id) DO UPDATE
			SET role_id = EXCLUDED.role_id, status = 'active', updated_at = NOW()
			RETURNING created_at
		`, uuid.New(), tenantID, targetUserID, roleID).Scan(&createdAt); err != nil {
			return fmt.Errorf("upserting membership: %w", err)
		}

		member = TenantMember{
			UserID:    targetUserID,
			Email:     targetEmail,
			Name:      targetName,
			Role:      roleName,
			Status:    "active",
			CreatedAt: createdAt,
		}
		return nil
	})
	if err != nil {
		return TenantMember{}, err
	}
	return member, nil
}

func (r *PostgresRepository) UpdateTenantMember(ctx context.Context, tenantID uuid.UUID, memberUserID, roleName, status string) (TenantMember, error) {
	var member TenantMember
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var (
			currentRole   string
			currentStatus string
			email         string
			name          string
			createdAt     time.Time
		)
		if err := tx.QueryRow(ctx, `
			SELECT ro.name, m.status, COALESCE(u.email, ''), COALESCE(u.name, ''), m.created_at
			FROM memberships m
			INNER JOIN roles ro ON ro.id = m.role_id
			LEFT JOIN "user" u ON u.id = m.user_id
			WHERE m.tenant_id = $1 AND m.user_id = $2
		`, tenantID, memberUserID).Scan(&currentRole, &currentStatus, &email, &name, &createdAt); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMemberNotFound
			}
			return fmt.Errorf("loading member: %w", err)
		}

		nextRole := currentRole
		if roleName != "" {
			nextRole = roleName
		}
		nextStatus := currentStatus
		if status != "" {
			nextStatus = status
		}

		// Prevent removing or suspending the final active owner of a business.
		if currentRole == "owner" && currentStatus == "active" && (nextRole != "owner" || nextStatus != "active") {
			var activeOwners int
			if err := tx.QueryRow(ctx, `
				SELECT count(*)
				FROM memberships m
				INNER JOIN roles ro ON ro.id = m.role_id
				WHERE m.tenant_id = $1 AND ro.name = 'owner' AND m.status = 'active'
			`, tenantID).Scan(&activeOwners); err != nil {
				return fmt.Errorf("counting active owners: %w", err)
			}
			if activeOwners <= 1 {
				return ErrLastOwner
			}
		}

		var roleID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE name = $1`, nextRole).Scan(&roleID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidRole
			}
			return fmt.Errorf("resolving role: %w", err)
		}

		if _, err := tx.Exec(ctx, `
			UPDATE memberships
			SET role_id = $1, status = $2, updated_at = NOW()
			WHERE tenant_id = $3 AND user_id = $4
		`, roleID, nextStatus, tenantID, memberUserID); err != nil {
			return fmt.Errorf("updating membership: %w", err)
		}

		member = TenantMember{
			UserID:    memberUserID,
			Email:     email,
			Name:      name,
			Role:      nextRole,
			Status:    nextStatus,
			CreatedAt: createdAt,
		}
		return nil
	})
	if err != nil {
		return TenantMember{}, err
	}
	return member, nil
}

// ManagementHandler exposes tenant onboarding and team member management endpoints.
type ManagementHandler struct {
	repo    ManagementRepository
	auditor audit.Writer
	logger  *slog.Logger
}

// NewManagementHandler builds a handler for tenant creation and team administration.
func NewManagementHandler(repo ManagementRepository, auditor audit.Writer, logger *slog.Logger) *ManagementHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &ManagementHandler{repo: repo, auditor: auditor, logger: logger}
}

// HandleCreateTenant serves POST /api/v1/tenants for authenticated users onboarding a new business.
func (h *ManagementHandler) HandleCreateTenant(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxManageBodyBytes)
	var in CreateTenantInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be valid JSON")
		return
	}

	name := strings.TrimSpace(in.Name)
	if len(name) < 2 || len(name) > 120 {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "business name must be between 2 and 120 characters")
		return
	}

	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = "Asia/Jakarta"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "timezone must be a valid IANA timezone")
		return
	}

	currency := strings.ToUpper(strings.TrimSpace(in.CurrencyCode))
	if currency == "" {
		currency = "IDR"
	}
	if len(currency) != 3 {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "currency_code must be a 3-letter ISO code")
		return
	}

	created, err := h.repo.CreateTenantWithOwner(r.Context(), id.UserID, name, tz, currency)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to create tenant", slog.String("error", err.Error()))
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to create business workspace")
		return
	}

	h.recordAudit(r.Context(), created.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "identity.tenant_created", created.TenantID.String(), map[string]any{
		"timezone":      tz,
		"currency_code": currency,
	})
	httpx.WriteJSON(w, http.StatusCreated, created)
}

// HandleListMembers serves GET /api/v1/tenants/{tenant_id}/members (owner only).
func (h *ManagementHandler) HandleListMembers(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return
	}
	items, err := h.repo.ListTenantMembers(r.Context(), tc.TenantID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to list tenant members", slog.String("error", err.Error()))
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load team members")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

// HandleAddMember serves POST /api/v1/tenants/{tenant_id}/members (owner only).
func (h *ManagementHandler) HandleAddMember(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxManageBodyBytes)
	var in AddMemberInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be valid JSON")
		return
	}
	email := strings.TrimSpace(in.Email)
	if email == "" || !strings.Contains(email, "@") {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "valid member email is required")
		return
	}
	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role != "owner" && role != "staff" && role != "analyst" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", ErrInvalidRole.Error())
		return
	}

	member, err := h.repo.AddTenantMemberByEmail(r.Context(), tc.TenantID, email, role)
	if err != nil {
		switch {
		case errors.Is(err, ErrUserNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, "USER_NOT_FOUND", "no registered CUANIH account matches that email; ask them to create an account first")
		case errors.Is(err, ErrInvalidRole):
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", ErrInvalidRole.Error())
		default:
			h.logger.ErrorContext(r.Context(), "failed to add tenant member", slog.String("error", err.Error()))
			httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to add team member")
		}
		return
	}

	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "identity.member_added", member.UserID, map[string]any{
		"role": member.Role,
	})
	httpx.WriteJSON(w, http.StatusCreated, member)
}

// HandleUpdateMember serves PATCH /api/v1/tenants/{tenant_id}/members/{member_user_id} (owner only).
func (h *ManagementHandler) HandleUpdateMember(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	memberUserID := strings.TrimSpace(r.PathValue("member_user_id"))
	if memberUserID == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "member_user_id is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxManageBodyBytes)
	var in UpdateMemberInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be valid JSON")
		return
	}

	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role != "" && role != "owner" && role != "staff" && role != "analyst" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", ErrInvalidRole.Error())
		return
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status != "" && status != "active" && status != "suspended" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", ErrInvalidStatus.Error())
		return
	}
	if role == "" && status == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "provide role or status to update")
		return
	}

	updated, err := h.repo.UpdateTenantMember(r.Context(), tc.TenantID, memberUserID, role, status)
	if err != nil {
		switch {
		case errors.Is(err, ErrMemberNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", ErrMemberNotFound.Error())
		case errors.Is(err, ErrLastOwner):
			httpx.WriteError(w, r, http.StatusConflict, "LAST_OWNER_REQUIRED", ErrLastOwner.Error())
		default:
			h.logger.ErrorContext(r.Context(), "failed to update member", slog.String("error", err.Error()))
			httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to update team member")
		}
		return
	}

	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "identity.member_updated", updated.UserID, map[string]any{
		"role":   updated.Role,
		"status": updated.Status,
	})
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *ManagementHandler) recordAudit(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID, action, resourceID string, meta map[string]any) {
	if h.auditor == nil {
		return
	}
	tid := tenantID
	if err := h.auditor.Record(ctx, audit.Event{
		TenantID:     &tid,
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "tenant_membership",
		ResourceID:   resourceID,
		Outcome:      audit.OutcomeAllowed,
		RequestID:    requestID,
		Metadata:     meta,
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to record identity audit event",
			slog.String("action", action),
			slog.String("error", err.Error()),
		)
	}
}

