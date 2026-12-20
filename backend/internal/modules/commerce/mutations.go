package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

// UpdateProductInput holds optional mutable fields for PATCH /products/{product_id}.
type UpdateProductInput struct {
	Name          *string `json:"name,omitempty"`
	Category      *string `json:"category,omitempty"`
	SKU           *string `json:"sku,omitempty"`
	UnitOfMeasure *string `json:"unit_of_measure,omitempty"`
	DefaultPrice  *string `json:"default_price,omitempty"`
	Status        *string `json:"status,omitempty"`
}

// UpdatePartyInput holds optional mutable fields for PATCH /customers/{id} and /suppliers/{id}.
type UpdatePartyInput struct {
	DisplayName *string `json:"display_name,omitempty"`
	ContactInfo *string `json:"contact_info,omitempty"`
	Status      *string `json:"status,omitempty"`
}

// MutationRepository extends Repository with tenant-scoped update/archive operations.
type MutationRepository interface {
	UpdateProduct(ctx context.Context, tenantID, productID uuid.UUID, in UpdateProductInput) (Product, error)
	UpdateCustomer(ctx context.Context, tenantID, customerID uuid.UUID, in UpdatePartyInput) (Customer, error)
	UpdateSupplier(ctx context.Context, tenantID, supplierID uuid.UUID, in UpdatePartyInput) (Supplier, error)
}

func (r *PostgresRepository) UpdateProduct(ctx context.Context, tenantID, productID uuid.UUID, in UpdateProductInput) (Product, error) {
	var updated Product
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		const getQ = `
			SELECT id, tenant_id, name, kind, category, sku, unit_of_measure, default_price::text, status, created_at, updated_at
			FROM products
			WHERE tenant_id = $1 AND id = $2
		`
		if err := tx.QueryRow(ctx, getQ, tenantID, productID).Scan(
			&updated.ID, &updated.TenantID, &updated.Name, &updated.Kind, &updated.Category,
			&updated.SKU, &updated.UnitOfMeasure, &updated.DefaultPrice, &updated.Status, &updated.CreatedAt, &updated.UpdatedAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("loading product: %w", err)
		}

		if in.Name != nil {
			updated.Name = strings.TrimSpace(*in.Name)
		}
		if in.Category != nil {
			updated.Category = strings.TrimSpace(*in.Category)
		}
		if in.SKU != nil {
			s := strings.TrimSpace(*in.SKU)
			if s == "" {
				updated.SKU = nil
			} else {
				updated.SKU = &s
			}
		}
		if in.UnitOfMeasure != nil {
			updated.UnitOfMeasure = strings.TrimSpace(*in.UnitOfMeasure)
		}
		if in.DefaultPrice != nil {
			updated.DefaultPrice = strings.TrimSpace(*in.DefaultPrice)
		}
		if in.Status != nil {
			updated.Status = strings.ToLower(strings.TrimSpace(*in.Status))
		}

		const updQ = `
			UPDATE products
			SET name = $1, category = $2, sku = $3, unit_of_measure = $4, default_price = $5::numeric, status = $6, updated_at = NOW()
			WHERE tenant_id = $7 AND id = $8
			RETURNING updated_at
		`
		return tx.QueryRow(ctx, updQ,
			updated.Name, updated.Category, updated.SKU, updated.UnitOfMeasure, updated.DefaultPrice, updated.Status, tenantID, productID,
		).Scan(&updated.UpdatedAt)
	})
	if err != nil {
		return Product{}, mapPGError(err)
	}
	return updated, nil
}

func (r *PostgresRepository) UpdateCustomer(ctx context.Context, tenantID, customerID uuid.UUID, in UpdatePartyInput) (Customer, error) {
	var updated Customer
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		const getQ = `
			SELECT id, tenant_id, display_name, contact_info, status, created_at, updated_at
			FROM customers
			WHERE tenant_id = $1 AND id = $2
		`
		if err := tx.QueryRow(ctx, getQ, tenantID, customerID).Scan(
			&updated.ID, &updated.TenantID, &updated.DisplayName, &updated.ContactInfo, &updated.Status, &updated.CreatedAt, &updated.UpdatedAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("loading customer: %w", err)
		}
		if in.DisplayName != nil {
			updated.DisplayName = strings.TrimSpace(*in.DisplayName)
		}
		if in.ContactInfo != nil {
			updated.ContactInfo = strings.TrimSpace(*in.ContactInfo)
		}
		if in.Status != nil {
			updated.Status = strings.ToLower(strings.TrimSpace(*in.Status))
		}
		return tx.QueryRow(ctx, `
			UPDATE customers
			SET display_name = $1, contact_info = $2, status = $3, updated_at = NOW()
			WHERE tenant_id = $4 AND id = $5
			RETURNING updated_at
		`, updated.DisplayName, updated.ContactInfo, updated.Status, tenantID, customerID).Scan(&updated.UpdatedAt)
	})
	if err != nil {
		return Customer{}, mapPGError(err)
	}
	return updated, nil
}

func (r *PostgresRepository) UpdateSupplier(ctx context.Context, tenantID, supplierID uuid.UUID, in UpdatePartyInput) (Supplier, error) {
	var updated Supplier
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		const getQ = `
			SELECT id, tenant_id, display_name, contact_info, status, created_at, updated_at
			FROM suppliers
			WHERE tenant_id = $1 AND id = $2
		`
		if err := tx.QueryRow(ctx, getQ, tenantID, supplierID).Scan(
			&updated.ID, &updated.TenantID, &updated.DisplayName, &updated.ContactInfo, &updated.Status, &updated.CreatedAt, &updated.UpdatedAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("loading supplier: %w", err)
		}
		if in.DisplayName != nil {
			updated.DisplayName = strings.TrimSpace(*in.DisplayName)
		}
		if in.ContactInfo != nil {
			updated.ContactInfo = strings.TrimSpace(*in.ContactInfo)
		}
		if in.Status != nil {
			updated.Status = strings.ToLower(strings.TrimSpace(*in.Status))
		}
		return tx.QueryRow(ctx, `
			UPDATE suppliers
			SET display_name = $1, contact_info = $2, status = $3, updated_at = NOW()
			WHERE tenant_id = $4 AND id = $5
			RETURNING updated_at
		`, updated.DisplayName, updated.ContactInfo, updated.Status, tenantID, supplierID).Scan(&updated.UpdatedAt)
	})
	if err != nil {
		return Supplier{}, mapPGError(err)
	}
	return updated, nil
}

// MutationHandler exposes PATCH edit/archive endpoints for commerce resources.
type MutationHandler struct {
	repo    MutationRepository
	auditor audit.Writer
	logger  *slog.Logger
}

// NewMutationHandler creates a handler for editing/archiving products, customers, and suppliers.
func NewMutationHandler(repo MutationRepository, auditor audit.Writer, logger *slog.Logger) *MutationHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &MutationHandler{repo: repo, auditor: auditor, logger: logger}
}

func (h *MutationHandler) HandleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireMutationContext(w, r)
	if !ok {
		return
	}
	productID, err := uuid.Parse(r.PathValue("product_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "product_id must be a valid UUID")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var in UpdateProductInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be valid JSON")
		return
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "product name cannot be empty")
		return
	}
	if in.DefaultPrice != nil {
		d, parseErr := ParseDecimalStrict("default_price", *in.DefaultPrice)
		if parseErr != nil || d.IsNegative() {
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "default_price must be a valid non-negative decimal")
			return
		}
		formatted := FormatDecimal(d)
		in.DefaultPrice = &formatted
	}
	if in.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*in.Status))
		if st != "active" && st != "archived" {
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "status must be active or archived")
			return
		}
		in.Status = &st
	}

	updated, err := h.repo.UpdateProduct(r.Context(), tc.TenantID, productID, in)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "commerce.product_updated", "product", updated.ID.String(), map[string]any{"status": updated.Status})
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *MutationHandler) HandleUpdateCustomer(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireMutationContext(w, r)
	if !ok {
		return
	}
	customerID, err := uuid.Parse(r.PathValue("customer_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "customer_id must be a valid UUID")
		return
	}
	in, ok := decodePartyUpdate(w, r)
	if !ok {
		return
	}
	updated, err := h.repo.UpdateCustomer(r.Context(), tc.TenantID, customerID, in)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "commerce.customer_updated", "customer", updated.ID.String(), map[string]any{"status": updated.Status})
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *MutationHandler) HandleUpdateSupplier(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireMutationContext(w, r)
	if !ok {
		return
	}
	supplierID, err := uuid.Parse(r.PathValue("supplier_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "supplier_id must be a valid UUID")
		return
	}
	in, ok := decodePartyUpdate(w, r)
	if !ok {
		return
	}
	updated, err := h.repo.UpdateSupplier(r.Context(), tc.TenantID, supplierID, in)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "commerce.supplier_updated", "supplier", updated.ID.String(), map[string]any{"status": updated.Status})
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func decodePartyUpdate(w http.ResponseWriter, r *http.Request) (UpdatePartyInput, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var in UpdatePartyInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be valid JSON")
		return UpdatePartyInput{}, false
	}
	if in.DisplayName != nil && strings.TrimSpace(*in.DisplayName) == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "display_name cannot be empty")
		return UpdatePartyInput{}, false
	}
	if in.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*in.Status))
		if st != "active" && st != "archived" {
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "status must be active or archived")
			return UpdatePartyInput{}, false
		}
		in.Status = &st
	}
	return in, true
}

func requireMutationContext(w http.ResponseWriter, r *http.Request) (tenancy.TenantContext, auth.Identity, bool) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return tenancy.TenantContext{}, auth.Identity{}, false
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return tenancy.TenantContext{}, auth.Identity{}, false
	}
	return tc, id, true
}

func (h *MutationHandler) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "resource not found")
	case errors.Is(err, ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "resource conflicts with an existing record")
	default:
		h.logger.ErrorContext(r.Context(), "commerce mutation failed", slog.String("error", err.Error()))
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to update commerce resource")
	}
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
		h.logger.ErrorContext(ctx, "failed to record commerce mutation audit", slog.String("error", err.Error()))
	}
}
