package finance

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

const maxBodyBytes = 1 << 20

// Handler exposes HTTP endpoints for Phase 4 finance workflows.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler constructs a finance HTTP handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{svc: svc, logger: logger}
}

func (h *Handler) HandleCreateAccount(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in CreateAccountInput
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := h.svc.CreateAccount(r.Context(), tc.TenantID, tc.Currency, id.UserID, httpx.RequestIDFromContext(r.Context()), in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) HandleListAccounts(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListAccounts(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCreateCategory(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in CreateCategoryInput
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := h.svc.CreateCategory(r.Context(), tc.TenantID, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) HandleListCategories(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListCategories(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCreateTransaction(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	idemKey, ok := parseIdempotencyKey(w, r)
	if !ok {
		return
	}
	var in CreateTransactionInput
	if !decodeJSON(w, r, &in) {
		return
	}
	tx, replayed, err := h.svc.CreateTransaction(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), idemKey, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, tx)
}

func (h *Handler) HandleListTransactions(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListTransactions(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleCashFlowSummary(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	fromDate := r.URL.Query().Get("from")
	toDate := r.URL.Query().Get("to")
	tz := strings.TrimSpace(r.URL.Query().Get("timezone"))
	if tz == "" {
		tz = tc.Timezone
	}
	summary, err := h.svc.GetCashFlowSummary(r.Context(), tc.TenantID, tc.Currency, fromDate, toDate, tz)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, summary)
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
	case errors.Is(err, ErrInvalidReference):
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "referenced finance entity does not belong to this tenant")
	case errors.Is(err, ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "finance resource already exists with the same unique key")
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "requested finance resource not found")
	default:
		h.logger.ErrorContext(r.Context(), "finance request failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to process finance request")
	}
}
