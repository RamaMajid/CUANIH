package httpx

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRateLimiter_AllowsWithinLimitAndBlocksBurst(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	rl := NewRateLimiter(3, time.Minute)
	rl.now = func() time.Time { return now }

	handler := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		req.RemoteAddr = "127.0.0.1:41000"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
	}

	// 4th request from same IP must return 429 with Retry-After header.
	req4 := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req4.RemoteAddr = "127.0.0.1:41001"
	rec4 := httptest.NewRecorder()
	handler.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d", rec4.Code)
	}
	if rec4.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}

	// Health check and metrics bypass rate limit.
	for _, path := range []string{"/health", "/ready", "/metrics"} {
		reqBypass := httptest.NewRequest(http.MethodGet, path, nil)
		reqBypass.RemoteAddr = "127.0.0.1:41002"
		recBypass := httptest.NewRecorder()
		handler.ServeHTTP(recBypass, reqBypass)
		if recBypass.Code != http.StatusOK {
			t.Fatalf("expected %s to bypass limiter and return 200, got %d", path, recBypass.Code)
		}
	}

	// Advancing past the window resets the bucket.
	now = now.Add(61 * time.Second)
	reqAfter := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	reqAfter.RemoteAddr = "127.0.0.1:41003"
	recAfter := httptest.NewRecorder()
	handler.ServeHTTP(recAfter, reqAfter)
	if recAfter.Code != http.StatusOK {
		t.Fatalf("expected 200 after window reset, got %d", recAfter.Code)
	}
}

func TestRedisRateLimitStore_EnforcesLimitAndFallsBackOnOutage(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock redis: %v", err)
	}

	var mu sync.Mutex
	counts := make(map[string]int)
	var authSeen, selectSeen bool

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					args, readErr := readMockRESP(r)
					if readErr != nil || len(args) == 0 {
						return
					}
					cmd := strings.ToUpper(args[0])
					switch cmd {
					case "AUTH":
						mu.Lock()
						authSeen = len(args) >= 2 && args[1] == "secret123"
						mu.Unlock()
						_, _ = c.Write([]byte("+OK\r\n"))
					case "SELECT":
						mu.Lock()
						selectSeen = len(args) >= 2 && args[1] == "2"
						mu.Unlock()
						_, _ = c.Write([]byte("+OK\r\n"))
					case "INCR":
						mu.Lock()
						counts[args[1]]++
						n := counts[args[1]]
						mu.Unlock()
						_, _ = c.Write([]byte(fmt.Sprintf(":%d\r\n", n)))
					case "EXPIRE":
						_, _ = c.Write([]byte(":1\r\n"))
					default:
						_, _ = c.Write([]byte("-ERR unknown\r\n"))
					}
				}
			}(conn)
		}
	}()

	store, err := NewRedisRateLimitStore("redis://:secret123@"+ln.Addr().String()+"/2", "cuanih:test")
	if err != nil {
		t.Fatalf("NewRedisRateLimitStore failed: %v", err)
	}

	rl := NewRateLimiter(2, time.Minute).WithStore(store)
	if ok, _ := rl.Allow("10.0.0.1"); !ok {
		t.Fatalf("first request should be allowed")
	}
	if ok, _ := rl.Allow("10.0.0.1"); !ok {
		t.Fatalf("second request should be allowed")
	}
	if ok, retry := rl.Allow("10.0.0.1"); ok || retry < time.Second {
		t.Fatalf("third request should be rate limited, got allowed=%v retry=%v", ok, retry)
	}

	mu.Lock()
	if !authSeen || !selectSeen {
		t.Fatalf("expected AUTH and SELECT commands to be executed (auth=%v select=%v)", authSeen, selectSeen)
	}
	mu.Unlock()

	// Closing mock Redis simulates outage: limiter must fall back cleanly to memory instead of failing open or crashing.
	_ = ln.Close()
	if ok, _ := rl.Allow("10.0.0.2"); !ok {
		t.Fatalf("fallback request 1 should be allowed")
	}
	if ok, _ := rl.Allow("10.0.0.2"); !ok {
		t.Fatalf("fallback request 2 should be allowed")
	}
	if ok, _ := rl.Allow("10.0.0.2"); ok {
		t.Fatalf("fallback request 3 should be blocked by local memory limiter")
	}
}

func readMockRESP(r *bufio.Reader) ([]string, error) {
	header, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	header = strings.TrimRight(header, "\r\n")
	if !strings.HasPrefix(header, "*") {
		return nil, fmt.Errorf("bad header %q", header)
	}
	n, err := strconv.Atoi(header[1:])
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if _, err := r.ReadString('\n'); err != nil {
			return nil, err
		}
		val, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		out = append(out, strings.TrimRight(val, "\r\n"))
	}
	return out, nil
}
