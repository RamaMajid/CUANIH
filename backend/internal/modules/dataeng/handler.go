package dataeng

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

const maxBodyBytes = 2 << 20 // 2 MiB bounded import payload

// Handler exposes HTTP endpoints for Phase 5 imports and datasets.
type Handler struct {
	svc    *Service
	logger *slog.Logger
}

// NewHandler creates a dataeng HTTP handler.
func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{svc: svc, logger: logger}
}

type importCSVResponse struct {
	Import DataImport       `json:"import"`
	Errors []ImportRowError `json:"errors"`
}

func (h *Handler) HandleImportCSV(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idemKey) > 128 {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid Idempotency-Key header")
		return
	}
	var in ImportCSVInput
	if !decodeJSON(w, r, &in) {
		return
	}
	imp, rowErrs, replayed, err := h.svc.ImportCSV(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), idemKey, in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	if rowErrs == nil {
		rowErrs = []ImportRowError{}
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, importCSVResponse{Import: imp, Errors: rowErrs})
}

func (h *Handler) HandleListImports(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListImports(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleListImportErrors(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	importID, err := uuid.Parse(r.PathValue("import_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid import_id format", httpx.ErrorDetail{
			Field:  "import_id",
			Reason: "must be a valid UUID",
		})
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListImportRowErrors(r.Context(), tc.TenantID, importID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleRegisterDataset(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in RegisterDatasetInput
	if !decodeJSON(w, r, &in) {
		return
	}
	ds, err := h.svc.RegisterDataset(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, ds)
}

func (h *Handler) HandleListDatasets(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListDatasets(r.Context(), tc.TenantID, limit, offset)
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
	case errors.Is(err, ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "resource already exists with the same unique key")
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "requested resource not found")
	default:
		h.logger.ErrorContext(r.Context(), "dataeng request failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to process data engineering request")
	}
}
