package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORSMiddleware(t *testing.T) {
	t.Parallel()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := RequestIDMiddleware(CORSMiddleware([]string{"http://localhost:3000", "*"})(next))

	tests := []struct {
		name           string
		method         string
		origin         string
		preflight      bool
		wantStatus     int
		wantAllowOrig  string
		wantExposeHdrs string
	}{
		{
			name:           "allowed origin receives exact echo and exposed X-Request-ID",
			method:         http.MethodGet,
			origin:         "http://localhost:3000",
			wantStatus:     http.StatusOK,
			wantAllowOrig:  "http://localhost:3000",
			wantExposeHdrs: RequestIDHeader,
		},
		{
			name:           "allowed origin preflight returns 204 with allowed headers",
			method:         http.MethodOptions,
			origin:         "http://localhost:3000",
			preflight:      true,
			wantStatus:     http.StatusNoContent,
			wantAllowOrig:  "http://localhost:3000",
			wantExposeHdrs: RequestIDHeader,
		},
		{
			name:          "disallowed origin gets no allow-origin header on GET",
			method:        http.MethodGet,
			origin:        "https://evil.example",
			wantStatus:    http.StatusOK,
			wantAllowOrig: "",
		},
		{
			name:          "disallowed origin preflight rejected with 403 and no wildcard",
			method:        http.MethodOptions,
			origin:        "https://evil.example",
			preflight:     true,
			wantStatus:    http.StatusForbidden,
			wantAllowOrig: "",
		},
		{
			name:          "no origin header passes through cleanly",
			method:        http.MethodGet,
			origin:        "",
			wantStatus:    http.StatusOK,
			wantAllowOrig: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tt.method, "/api/v1/me", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.preflight {
				req.Header.Set("Access-Control-Request-Method", http.MethodGet)
				req.Header.Set("Access-Control-Request-Headers", "Authorization, X-Request-ID")
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d (body=%s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tt.wantAllowOrig {
				t.Fatalf("Access-Control-Allow-Origin = %q, want %q", got, tt.wantAllowOrig)
			}
			if got := rec.Header().Get("Access-Control-Expose-Headers"); got != tt.wantExposeHdrs {
				t.Fatalf("Access-Control-Expose-Headers = %q, want %q", got, tt.wantExposeHdrs)
			}
		})
	}
}

