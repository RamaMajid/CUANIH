package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

// ErrAlreadyReversed signals that a financial transaction has already been reversed.
var ErrAlreadyReversed = errors.New("financial transaction has already been reversed")

// UpdateAccountInput holds mutable fields for PATCH /finance/accounts/{account_id}.
type UpdateAccountInput struct {
	Name        *string `json:"name,omitempty"`
	AccountType *string `json:"account_type,omitempty"`
	Status      *string `json:"status,omitempty"`
}

// ReverseTransactionInput holds an optional reason for POST /finance/transactions/{transaction_id}/reverse.
type ReverseTransactionInput struct {
	Reason string `json:"reason,omitempty"`
}

// MutationRepository extends Repository with account edits and immutable transaction reversals.
type MutationRepository interface {
	UpdateAccount(ctx context.Context, tenantID, accountID uuid.UUID, in UpdateAccountInput) (Account, error)
	ReverseTransaction(ctx context.Context, tenantID, txID uuid.UUID, actorUserID, reason string) (Transaction, error)
}

func (r *PostgresRepository) UpdateAccount(ctx context.Context, tenantID, accountID uuid.UUID, in UpdateAccountInput) (Account, error) {
	var updated Account
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		const getQ = `
			SELECT id, tenant_id, name, account_type, currency_code, opening_balance::text, status, created_at, updated_at
			FROM financial_accounts
			WHERE tenant_id = $1 AND id = $2
		`
		if err := tx.QueryRow(ctx, getQ, tenantID, accountID).Scan(
			&updated.ID, &updated.TenantID, &updated.Name, &updated.AccountType,
			&updated.CurrencyCode, &updated.OpeningBalance, &updated.Status, &updated.CreatedAt, &updated.UpdatedAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("loading account: %w", err)
		}
		if in.Name != nil {
			updated.Name = strings.TrimSpace(*in.Name)
		}
		if in.AccountType != nil {
			updated.AccountType = strings.ToLower(strings.TrimSpace(*in.AccountType))
		}
		if in.Status != nil {
			updated.Status = strings.ToLower(strings.TrimSpace(*in.Status))
		}
		return tx.QueryRow(ctx, `
			UPDATE financial_accounts
			SET name = $1, account_type = $2, status = $3, updated_at = NOW()
			WHERE tenant_id = $4 AND id = $5
			RETURNING updated_at
		`, updated.Name, updated.AccountType, updated.Status, tenantID, accountID).Scan(&updated.UpdatedAt)
	})
	if err != nil {
		return Account{}, mapPGError(err)
	}
	return updated, nil
}

// ReverseTransaction appends an immutable counter-entry swapping income<->expense so ledger history stays auditable.
func (r *PostgresRepository) ReverseTransaction(ctx context.Context, tenantID, txID uuid.UUID, actorUserID, reason string) (Transaction, error) {
	var reversal Transaction
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var orig Transaction
		const getQ = `
			SELECT id, tenant_id, account_id, category_id, direction, amount::text, currency_code, occurred_at, source_type, reference_id, description, created_by, created_at
			FROM financial_transactions
			WHERE tenant_id = $1 AND id = $2
		`
		if err := tx.QueryRow(ctx, getQ, tenantID, txID).Scan(
			&orig.ID, &orig.TenantID, &orig.AccountID, &orig.CategoryID, &orig.Direction, &orig.Amount,
			&orig.CurrencyCode, &orig.OccurredAt, &orig.SourceType, &orig.ReferenceID, &orig.Description,
			&orig.CreatedBy, &orig.CreatedAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("loading original transaction: %w", err)
		}

		refKey := "reversal:" + orig.ID.String()
		var existingCount int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM financial_transactions WHERE tenant_id = $1 AND reference_id = $2`,
			tenantID, refKey,
		).Scan(&existingCount); err != nil {
			return fmt.Errorf("checking prior reversal: %w", err)
		}
		if existingCount > 0 {
			return ErrAlreadyReversed
		}

		counterDir := "expense"
		if orig.Direction == "expense" {
			counterDir = "income"
		}

		desc := "Reversal of transaction"
		if strings.TrimSpace(orig.Description) != "" {
			desc = "Reversal: " + strings.TrimSpace(orig.Description)
		}
		if strings.TrimSpace(reason) != "" {
			desc = desc + " (" + strings.TrimSpace(reason) + ")"
		}
		if len(desc) > 240 {
			desc = desc[:240]
		}

		revID := uuid.New()
		idem := "rev-" + orig.ID.String()
		reversal = Transaction{
			ID:             revID,
			TenantID:       tenantID,
			AccountID:      orig.AccountID,
			CategoryID:     orig.CategoryID,
			Direction:      counterDir,
			Amount:         orig.Amount,
			CurrencyCode:   orig.CurrencyCode,
			OccurredAt:     time.Now().UTC(),
			SourceType:     "manual",
			ReferenceID:    refKey,
			Description:    desc,
			IdempotencyKey: &idem,
			CreatedBy:      actorUserID,
		}

		const insQ = `
			INSERT INTO financial_transactions (
				id, tenant_id, account_id, category_id, direction, amount, currency_code,
				occurred_at, source_type, reference_id, description, idempotency_key, created_by
			) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, $10, $11, $12, $13)
			RETURNING created_at
		`
		return tx.QueryRow(ctx, insQ,
			reversal.ID, reversal.TenantID, reversal.AccountID, reversal.CategoryID, reversal.Direction,
			reversal.Amount, reversal.CurrencyCode, reversal.OccurredAt, reversal.SourceType,
			reversal.ReferenceID, reversal.Description, reversal.IdempotencyKey, reversal.CreatedBy,
		).Scan(&reversal.CreatedAt)
	})
	if err != nil {
		return Transaction{}, mapPGError(err)
	}
	return reversal, nil
}

// MutationHandler exposes PATCH account and POST transaction reversal endpoints.
type MutationHandler struct {
	repo    MutationRepository
	auditor audit.Writer
	logger  *slog.Logger
}

// NewMutationHandler creates a finance mutation HTTP handler.
func NewMutationHandler(repo MutationRepository, auditor audit.Writer, logger *slog.Logger) *MutationHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &MutationHandler{repo: repo, auditor: auditor, logger: logger}
}

func (h *MutationHandler) HandleUpdateAccount(w http.ResponseWriter, r *http.Request) {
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
	accountID, err := uuid.Parse(r.PathValue("account_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "account_id must be a valid UUID")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var in UpdateAccountInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be valid JSON")
		return
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "account name cannot be empty")
		return
	}
	if in.AccountType != nil {
		at := strings.ToLower(strings.TrimSpace(*in.AccountType))
		if at != "cash" && at != "bank" && at != "ewallet" && at != "other" {
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "account_type must be cash, bank, ewallet, or other")
			return
		}
		in.AccountType = &at
	}
	if in.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*in.Status))
		if st != "active" && st != "archived" {
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "status must be active or archived")
			return
		}
		in.Status = &st
	}

	updated, err := h.repo.UpdateAccount(r.Context(), tc.TenantID, accountID, in)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "financial account not found")
			return
		}
		if errors.Is(err, ErrConflict) {
			httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "account name already exists")
			return
		}
		h.logger.ErrorContext(r.Context(), "failed to update finance account", slog.String("error", err.Error()))
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to update financial account")
		return
	}

	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "finance.account_updated", "financial_account", updated.ID.String(), map[string]any{"status": updated.Status})
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *MutationHandler) HandleReverseTransaction(w http.ResponseWriter, r *http.Request) {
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
	txID, err := uuid.Parse(r.PathValue("transaction_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "transaction_id must be a valid UUID")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var in ReverseTransactionInput
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}

	rev, err := h.repo.ReverseTransaction(r.Context(), tc.TenantID, txID, id.UserID, in.Reason)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "financial transaction not found")
		case errors.Is(err, ErrAlreadyReversed):
			httpx.WriteError(w, r, http.StatusConflict, "ALREADY_REVERSED", ErrAlreadyReversed.Error())
		default:
			h.logger.ErrorContext(r.Context(), "failed to reverse transaction", slog.String("error", err.Error()))
			httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to reverse financial transaction")
		}
		return
	}

	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "finance.transaction_reversed", "financial_transaction", rev.ID.String(), map[string]any{
		"original_transaction_id": txID.String(),
		"direction":               rev.Direction,
		"amount":                  rev.Amount,
	})
	httpx.WriteJSON(w, http.StatusCreated, rev)
}

func (h *MutationHandler) recordAudit(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID, action, resourceType, resourceID string, meta map[string]any) {
	if h.auditor == nil {
		return
	}
	tid := tenantID
	if err := h.auditor.Record(ctx, audit.Event{
		TenantID:     &tid,
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Outcome:      audit.OutcomeAllowed,
		RequestID:    requestID,
		Metadata:     meta,
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to record finance mutation audit", slog.String("error", err.Error()))
	}
}

