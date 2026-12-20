package commerce

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

const maxBodyBytes = 1 << 20 // 1 MiB

// Handler exposes HTTP endpoints for Phase 3 commerce workflows.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler constructs a commerce HTTP handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{svc: svc, logger: logger}
}

func (h *Handler) HandleGetCapabilities(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	caps, err := h.svc.GetCapabilities(r.Context(), tc.TenantID)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, caps)
}

func (h *Handler) HandleUpdateCapabilities(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	var caps Capabilities
	if !decodeJSON(w, r, &caps) {
		return
	}
	updated, err := h.svc.UpdateCapabilities(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), caps)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) HandleCreateProduct(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in CreateProductInput
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := h.svc.CreateProduct(r.Context(), tc.TenantID, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) HandleListProducts(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListProducts(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in CreatePartyInput
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := h.svc.CreateCustomer(r.Context(), tc.TenantID, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) HandleListCustomers(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListCustomers(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCreateSupplier(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in CreatePartyInput
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := h.svc.CreateSupplier(r.Context(), tc.TenantID, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) HandleListSuppliers(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListSuppliers(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCreateSale(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	idemKey, ok := parseIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in CreateSaleInput
	if !decodeJSON(w, r, &in) {
		return
	}
	sale, replayed, err := h.svc.CreateSale(r.Context(), tc.TenantID, tc.Currency, id.UserID, httpx.RequestIDFromContext(r.Context()), idemKey, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, sale)
}

func (h *Handler) HandleListSales(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListSales(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCreatePurchase(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	idemKey, ok := parseIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in CreatePurchaseInput
	if !decodeJSON(w, r, &in) {
		return
	}
	purchase, replayed, err := h.svc.CreatePurchase(r.Context(), tc.TenantID, tc.Currency, id.UserID, httpx.RequestIDFromContext(r.Context()), idemKey, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, purchase)
}

func (h *Handler) HandleListPurchases(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListPurchases(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCreateStockMovement(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in CreateStockMovementInput
	if !decodeJSON(w, r, &in) {
		return
	}
	mv, err := h.svc.CreateStockMovement(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, mv)
}

func (h *Handler) HandleListStockMovements(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListStockMovements(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func requireContext(w http.ResponseWriter, r *http.Request) (tenancy.TenantContext, auth.Identity, bool) {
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

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON request body")
		return false
	}
	return true
}

func parsePagination(w http.ResponseWriter, r *http.Request) (int, int, bool) {
	limit := DefaultPageSize
	offset := 0

	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > MaxPageSize {
			httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid pagination parameter", httpx.ErrorDetail{
				Field:  "limit",
				Reason: "must be an integer between 1 and 100",
			})
			return 0, 0, false
		}
		limit = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid pagination parameter", httpx.ErrorDetail{
				Field:  "offset",
				Reason: "must be a non-negative integer",
			})
			return 0, 0, false
		}
		offset = v
	}
	return limit, offset, true
}

func parseIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	raw := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if raw == "" {
		return "", true
	}
	if len(raw) > 128 {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid Idempotency-Key header", httpx.ErrorDetail{
			Field:  "Idempotency-Key",
			Reason: "must be at most 128 characters",
		})
		return "", false
	}
	return raw, true
}

func (h *Handler) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *ValidationError
	if errors.As(err, &valErr) {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request validation failed", httpx.ErrorDetail{
			Field:  valErr.Field,
			Reason: valErr.Reason,
		})
		return
	}
	switch {
	case errors.Is(err, ErrCapabilityDisabled):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "inventory capability is not enabled for this tenant")
	case errors.Is(err, ErrInvalidReference):
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "referenced entity does not belong to this tenant")
	case errors.Is(err, ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "resource already exists with the same unique key")
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "requested resource not found")
	default:
		h.logger.ErrorContext(r.Context(), "commerce request failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to process commerce request")
	}
}
