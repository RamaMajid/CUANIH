package mlbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

const (
	maxRequestBytes     = 2 << 20 // 2 MiB bounded payload
	maxResponseBytes    = 4 << 20 // 4 MiB bounded response
	InternalTokenHeader = "X-Internal-Service-Token"
)

// ErrUnavailable indicates the optional Python ML engine is unreachable or returned a 5xx failure.
var ErrUnavailable = errors.New("ml engine unavailable")

// Client forwards tenant-verified JSON payloads to the local FastAPI ML Engine with bounded timeouts.
type Client interface {
	PostJSON(ctx context.Context, path string, payload map[string]any, requestID string) (int, []byte, error)
}

// GetClient optionally supports authenticated GET forwarding to ML Engine.
type GetClient interface {
	GetJSON(ctx context.Context, path string, requestID string) (int, []byte, error)
}

// HTTPClient implements Client over HTTP/1.1 with strict timeouts and bounded reads.
type HTTPClient struct {
	baseURL       string
	internalToken string
	httpClient    *http.Client
}

// NewHTTPClient creates a bounded-timeout ML Engine HTTP bridge client.
func NewHTTPClient(baseURL string, timeout time.Duration) *HTTPClient {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &HTTPClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

// WithInternalToken configures a shared service token sent as X-Internal-Service-Token on every upstream call.
func (c *HTTPClient) WithInternalToken(token string) *HTTPClient {
	if c != nil {
		c.internalToken = strings.TrimSpace(token)
	}
	return c
}

func (c *HTTPClient) PostJSON(ctx context.Context, path string, payload map[string]any, requestID string) (int, []byte, error) {
	if c == nil || c.baseURL == "" {
		return 0, nil, ErrUnavailable
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, fmt.Errorf("encoding ml payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return 0, nil, fmt.Errorf("building ml request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.internalToken != "" {
		req.Header.Set(InternalTokenHeader, c.internalToken)
	}
	if requestID != "" {
		req.Header.Set(httpx.RequestIDHeader, requestID)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, ErrUnavailable
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return 0, nil, ErrUnavailable
	}
	if resp.StatusCode >= 500 {
		return resp.StatusCode, nil, ErrUnavailable
	}
	return resp.StatusCode, body, nil
}

// GetJSON sends a bounded-timeout authenticated GET request to the local ML Engine.
func (c *HTTPClient) GetJSON(ctx context.Context, path string, requestID string) (int, []byte, error) {
	if c == nil || c.baseURL == "" {
		return 0, nil, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("building ml get request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if c.internalToken != "" {
		req.Header.Set(InternalTokenHeader, c.internalToken)
	}
	if requestID != "" {
		req.Header.Set(httpx.RequestIDHeader, requestID)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, ErrUnavailable
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return 0, nil, ErrUnavailable
	}
	if resp.StatusCode >= 500 {
		return resp.StatusCode, nil, ErrUnavailable
	}
	return resp.StatusCode, body, nil
}

// Handler exposes tenant-scoped, RBAC-protected orchestration endpoints forwarding to ml-engine.
type Handler struct {
	client  Client
	auditor audit.Writer
	logger  *slog.Logger
}

// NewHandler creates an ML bridge HTTP handler.
func NewHandler(client Client, auditor audit.Writer, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		client:  client,
		auditor: auditor,
		logger:  logger,
	}
}

// ForwardTo returns an http.HandlerFunc that verifies tenant scope, blocks cross-tenant body overrides,
// injects the verified tenant_id, forwards to mlPath, and degrades cleanly on ML Engine unavailability.
func (h *Handler) ForwardTo(actionName, mlPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		reqID := httpx.RequestIDFromContext(r.Context())

		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
		var payload map[string]any
		dec := json.NewDecoder(r.Body)
		if err := dec.Decode(&payload); err != nil || payload == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be a valid JSON object")
			return
		}

		// Block any attempt to override tenant_id in the request body with another tenant.
		if rawTenant, exists := payload["tenant_id"]; exists {
			supplied := strings.TrimSpace(fmt.Sprintf("%v", rawTenant))
			if supplied != "" && supplied != tc.TenantID.String() {
				h.recordAudit(r.Context(), tc, id.UserID, reqID, "mlbridge."+actionName, audit.OutcomeDenied, map[string]any{
					"reason": "cross_tenant_body_mismatch",
				})
				httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "payload tenant_id does not match verified tenant scope")
				return
			}
		}

		// Always stamp server-verified tenant_id and default currency when absent.
		payload["tenant_id"] = tc.TenantID.String()
		if _, hasCurrency := payload["currency_code"]; !hasCurrency && tc.Currency != "" {
			if actionName == "cashflow_forecast" || actionName == "anomaly_candidates" || actionName == "scenario_compare" || actionName == "optimize_restock" {
				payload["currency_code"] = tc.Currency
			}
		}

		status, body, err := h.client.PostJSON(r.Context(), mlPath, payload, reqID)
		if err != nil {
			if errors.Is(err, ErrUnavailable) {
				h.logger.WarnContext(r.Context(), "ml engine unreachable during bridge call",
					slog.String("request_id", reqID),
					slog.String("action", actionName),
				)
				httpx.WriteError(w, r, http.StatusServiceUnavailable, "ML_ENGINE_UNAVAILABLE", "ML intelligence service is currently unavailable; core commerce and finance workflows remain operational")
				return
			}
			h.logger.ErrorContext(r.Context(), "ml bridge forwarding failed",
				slog.String("request_id", reqID),
				slog.String("action", actionName),
				slog.String("error", err.Error()),
			)
			httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to invoke ML intelligence service")
			return
		}

		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			h.logger.ErrorContext(r.Context(), "ml engine rejected internal service credentials",
				slog.String("request_id", reqID),
				slog.String("action", actionName),
				slog.Int("upstream_status", status),
			)
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "ML_ENGINE_AUTH_ERROR", "ML intelligence service authentication failed; verify internal service token configuration")
			return
		}

		if status >= 400 && status < 500 {
			msg := extractSafeValidationDetail(body)
			httpx.WriteError(w, r, http.StatusUnprocessableEntity, "ML_VALIDATION_ERROR", msg)
			return
		}

		h.recordAudit(r.Context(), tc, id.UserID, reqID, "mlbridge."+actionName, audit.OutcomeAllowed, map[string]any{
			"upstream_status": status,
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

// HandleListModelVersions serves GET /api/v1/tenants/{tenant_id}/intelligence/model-versions.
func (h *Handler) HandleListModelVersions(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return
	}
	gc, ok := h.client.(GetClient)
	if !ok {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "ML_ENGINE_UNAVAILABLE", "ML intelligence service does not support version listing")
		return
	}
	reqID := httpx.RequestIDFromContext(r.Context())
	status, body, err := gc.GetJSON(r.Context(), "/api/v1/modelops/model-versions?tenant_id="+tc.TenantID.String(), reqID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "ML_ENGINE_UNAVAILABLE", "ML intelligence service is currently unavailable")
		return
	}
	if status >= 400 {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "ML_ENGINE_ERROR", "failed to retrieve model versions from ML Engine")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// HandleRollbackModelVersion serves POST /api/v1/tenants/{tenant_id}/intelligence/model-versions/{version_id}/rollback (owner only).
func (h *Handler) HandleRollbackModelVersion(w http.ResponseWriter, r *http.Request) {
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
	versionID := strings.TrimSpace(r.PathValue("version_id"))
	if versionID == "" {
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "version_id is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload == nil {
		payload = map[string]any{}
	}
	payload["tenant_id"] = tc.TenantID.String()
	payload["operator_id"] = id.UserID
	if _, hasReason := payload["reason"]; !hasReason {
		payload["reason"] = "Owner-initiated controlled rollback from dashboard"
	}

	reqID := httpx.RequestIDFromContext(r.Context())
	status, body, err := h.client.PostJSON(r.Context(), "/api/v1/modelops/model-versions/"+versionID+"/rollback", payload, reqID)
	if err != nil {
		httpx.WriteError(w, r, http.StatusServiceUnavailable, "ML_ENGINE_UNAVAILABLE", "ML intelligence service is currently unavailable")
		return
	}
	if status >= 400 && status < 500 {
		httpx.WriteError(w, r, status, "ML_ROLLBACK_REJECTED", extractSafeValidationDetail(body))
		return
	}
	h.recordAudit(r.Context(), tc, id.UserID, reqID, "mlbridge.model_rollback", audit.OutcomeAllowed, map[string]any{"version_id": versionID})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func extractSafeValidationDetail(body []byte) string {
	const fallback = "ML intelligence payload failed validation"
	if len(body) == 0 {
		return fallback
	}
	var parsed struct {
		Detail any `json:"detail"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Detail == nil {
		return fallback
	}
	switch d := parsed.Detail.(type) {
	case string:
		trimmed := strings.TrimSpace(d)
		if trimmed != "" && len(trimmed) <= 240 {
			return trimmed
		}
	case []any:
		if len(d) > 0 {
			if first, ok := d[0].(map[string]any); ok {
				if m, ok := first["msg"].(string); ok && strings.TrimSpace(m) != "" {
					msg := strings.TrimSpace(m)
					if len(msg) <= 240 {
						return "ML validation error: " + msg
					}
				}
			}
		}
	}
	return fallback
}

func (h *Handler) recordAudit(ctx context.Context, tc tenancy.TenantContext, actorUserID, requestID, action, outcome string, meta map[string]any) {
	if h.auditor == nil {
		return
	}
	tid := tc.TenantID
	if err := h.auditor.Record(ctx, audit.Event{
		TenantID:     &tid,
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "ml_intelligence",
		ResourceID:   tc.TenantID.String(),
		Outcome:      outcome,
		RequestID:    requestID,
		Metadata:     meta,
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to record mlbridge audit event",
			slog.String("action", action),
			slog.String("error", err.Error()),
		)
	}
}
