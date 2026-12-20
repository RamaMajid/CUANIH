package httpx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestIDMiddleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		incoming  string
		wantExact string
	}{
		{
			name:      "propagates valid header",
			incoming:  "req-abc-123",
			wantExact: "req-abc-123",
		},
		{
			name:      "generates uuid when missing",
			incoming:  "",
			wantExact: "",
		},
		{
			name:      "replaces header with control characters",
			incoming:  "bad\r\nid",
			wantExact: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var seenCtxID string
			h := RequestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seenCtxID = RequestIDFromContext(r.Context())
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, "/health", nil)
			if tt.incoming != "" {
				req.Header.Set(RequestIDHeader, tt.incoming)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			gotHeader := rec.Header().Get(RequestIDHeader)
			if gotHeader == "" || gotHeader != seenCtxID {
				t.Fatalf("expected matching non-empty request ID, header=%q ctx=%q", gotHeader, seenCtxID)
			}
			if tt.wantExact != "" && gotHeader != tt.wantExact {
				t.Fatalf("got %q, want %q", gotHeader, tt.wantExact)
			}
			if tt.wantExact == "" && gotHeader == tt.incoming {
				t.Fatalf("expected newly generated request ID, got incoming %q", gotHeader)
			}
		})
	}
}

func TestLoggingMiddleware_RedactsAuthorizationToken(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	h := RequestIDMiddleware(LoggingMiddleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	const secretToken = "super-secret-jwt-value-must-never-be-logged"
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me?token=query-secret", nil)
	req.Header.Set("Authorization", "Bearer "+secretToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	logged := buf.String()
	if strings.Contains(logged, secretToken) {
		t.Fatalf("log output leaked authorization token: %s", logged)
	}
	if strings.Contains(logged, "query-secret") {
		t.Fatalf("log output leaked query parameter: %s", logged)
	}
	if !strings.Contains(logged, `"path":"/api/v1/me"`) {
		t.Fatalf("expected request path in structured log, got: %s", logged)
	}
}

func TestRecoveryMiddleware_SanitizesPanic(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	h := RequestIDMiddleware(RecoveryMiddleware(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("internal db password panic detail")
	})))

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got status %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "db password") {
		t.Fatalf("response leaked panic detail: %s", rec.Body.String())
	}

	var env ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decoding error envelope: %v", err)
	}
	if env.Error.Code != "INTERNAL_ERROR" || env.Error.RequestID == "" {
		t.Fatalf("unexpected error envelope: %+v", env)
	}
}
