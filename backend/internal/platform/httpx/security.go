package httpx

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"time"
)

// SecurityHeadersMiddleware attaches baseline OWASP response headers to all API responses.
func SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// OperationalMetrics tracks lightweight, non-sensitive HTTP counters for /metrics (FR-061, FR-062).
type OperationalMetrics struct {
	startedAt time.Time
	total2xx  atomic.Uint64
	total4xx  atomic.Uint64
	total5xx  atomic.Uint64
}

func NewOperationalMetrics() *OperationalMetrics {
	return &OperationalMetrics{startedAt: time.Now().UTC()}
}

func (m *OperationalMetrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		switch {
		case rec.status >= 500:
			m.total5xx.Add(1)
		case rec.status >= 400:
			m.total4xx.Add(1)
		default:
			m.total2xx.Add(1)
		}
	})
}

func (m *OperationalMetrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	uptimeSec := int64(time.Since(m.startedAt).Seconds())
	if uptimeSec < 0 {
		uptimeSec = 0
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w,
		"# HELP cuanih_api_up Service liveness indicator (1 = up).\n"+
			"# TYPE cuanih_api_up gauge\n"+
			"cuanih_api_up 1\n"+
			"# HELP cuanih_api_uptime_seconds Seconds since API process started.\n"+
			"# TYPE cuanih_api_uptime_seconds gauge\n"+
			"cuanih_api_uptime_seconds %d\n"+
			"# HELP cuanih_http_requests_total Total HTTP responses grouped by status class.\n"+
			"# TYPE cuanih_http_requests_total counter\n"+
			"cuanih_http_requests_total{status_class=\"2xx\"} %d\n"+
			"cuanih_http_requests_total{status_class=\"4xx\"} %d\n"+
			"cuanih_http_requests_total{status_class=\"5xx\"} %d\n",
		uptimeSec,
		m.total2xx.Load(),
		m.total4xx.Load(),
		m.total5xx.Load(),
	)
}

