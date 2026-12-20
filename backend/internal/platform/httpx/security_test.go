package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityHeadersMiddleware(t *testing.T) {
	t.Parallel()
	h := SecurityHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	expected := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-store",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
	}
	for k, want := range expected {
		if got := rec.Header().Get(k); got != want {
			t.Fatalf("header %s = %q, want %q", k, got, want)
		}
	}
}

func TestLoggingMiddleware_NeverLogsSecretsOrQueryStrings(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	h := RequestIDMiddleware(LoggingMiddleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/me?token=super_secret_query&password=my_secret_password", nil)
	req.Header.Set("Authorization", "Bearer eyJhbGciOiJFZERTQSJ9.super_secret_jwt_payload.sig")
	req.Header.Set("Cookie", "better-auth.session_token=secret_cookie_val")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	logged := buf.String()
	for _, secret := range []string{"super_secret_query", "my_secret_password", "super_secret_jwt_payload", "secret_cookie_val"} {
		if strings.Contains(logged, secret) {
			t.Fatalf("structured log leaked sensitive material %q: %s", secret, logged)
		}
	}
	if !strings.Contains(logged, `"has_auth_header":true`) {
		t.Fatalf("expected redacted has_auth_header flag in log: %s", logged)
	}
}

func TestOperationalMetrics_EmitsCleanPrometheusText(t *testing.T) {
	t.Parallel()
	m := NewOperationalMetrics()
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))

	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "cuanih_api_up 1") || !strings.Contains(body, `cuanih_http_requests_total{status_class="2xx"} 1`) {
		t.Fatalf("unexpected metrics body: %s", body)
	}
}

