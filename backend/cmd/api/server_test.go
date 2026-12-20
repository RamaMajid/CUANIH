package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"

	"github.com/RamaMajid/CUANIH/backend/internal/modules/identity"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type fakePinger struct {
	err error
}

func (f fakePinger) Ping(_ context.Context) error { return f.err }

type fakeIdentityRepo struct {
	memberships map[string][]identity.MembershipSummary
	tenants     map[string]tenancy.TenantContext
}

func (f *fakeIdentityRepo) ListUserMemberships(_ context.Context, userID string) ([]identity.MembershipSummary, error) {
	return f.memberships[userID], nil
}

func (f *fakeIdentityRepo) GetTenantMembership(_ context.Context, tenantID uuid.UUID, userID string) (tenancy.TenantContext, error) {
	tc, ok := f.tenants[tenantID.String()+"|"+userID]
	if !ok {
		return tenancy.TenantContext{}, tenancy.ErrMembershipNotFound
	}
	return tc, nil
}

type fakeAuditWriter struct {
	mu     sync.Mutex
	events []audit.Event
}

func (w *fakeAuditWriter) Record(_ context.Context, ev audit.Event) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, ev)
	return nil
}

func makeSignedJWT(t *testing.T, priv jwk.Key, kid, sub, email, iss, aud string, iat, exp time.Time) string {
	t.Helper()
	tok, err := jwt.NewBuilder().
		Subject(sub).
		Issuer(iss).
		Audience([]string{aud}).
		Expiration(exp).
		IssuedAt(iat).
		Claim("email", email).
		Build()
	if err != nil {
		t.Fatalf("building jwt: %v", err)
	}
	hdrs := jws.NewHeaders()
	_ = hdrs.Set(jws.KeyIDKey, kid)
	raw, err := jwt.Sign(tok, jwt.WithKey(jwa.EdDSA, priv, jws.WithProtectedHeaders(hdrs)))
	if err != nil {
		t.Fatalf("signing jwt: %v", err)
	}
	return string(raw)
}

func TestServer_EndpointsAndTenantIsolation(t *testing.T) {
	t.Parallel()

	const (
		issuer   = "http://localhost:3000"
		audience = "cuanih-api"
		kid      = "test-kid-1"
	)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating key: %v", err)
	}
	privJWK, _ := jwk.FromRaw(priv)
	pubJWK, _ := jwk.FromRaw(pub)
	_ = pubJWK.Set(jwk.KeyIDKey, kid)
	_ = pubJWK.Set(jwk.AlgorithmKey, jwa.EdDSA)

	_, roguePriv, _ := ed25519.GenerateKey(rand.Reader)
	rogueJWK, _ := jwk.FromRaw(roguePriv)

	keySet := jwk.NewSet()
	_ = keySet.AddKey(pubJWK)

	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(keySet)
	}))
	defer jwksSrv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	verifier, err := auth.NewJWKSVerifier(ctx, auth.JWKSVerifierConfig{
		JWKSURL:    jwksSrv.URL,
		Issuer:     issuer,
		Audience:   audience,
		HTTPClient: jwksSrv.Client(),
	})
	if err != nil {
		t.Fatalf("creating verifier: %v", err)
	}

	tenantA := uuid.MustParse("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	tenantB := uuid.MustParse("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")

	repo := &fakeIdentityRepo{
		memberships: map[string][]identity.MembershipSummary{
			"user-a": {
				{TenantID: tenantA, TenantName: "Warung A", Role: "owner", Status: "active"},
			},
			"user-b": {
				{TenantID: tenantB, TenantName: "Warung B", Role: "owner", Status: "active"},
			},
		},
		tenants: map[string]tenancy.TenantContext{
			tenantA.String() + "|user-a": {
				TenantID:         tenantA,
				TenantName:       "Warung A",
				TenantStatus:     "active",
				Timezone:         "Asia/Jakarta",
				Currency:         "IDR",
				MembershipStatus: "active",
				Role:             "owner",
				Permissions:      []string{"tenant:read", "tenant:manage"},
			},
			tenantB.String() + "|user-b": {
				TenantID:         tenantB,
				TenantName:       "Warung B",
				TenantStatus:     "active",
				Timezone:         "Asia/Jakarta",
				Currency:         "IDR",
				MembershipStatus: "active",
				Role:             "owner",
				Permissions:      []string{"tenant:read", "tenant:manage"},
			},
		},
	}

	auditor := &fakeAuditWriter{}
	handler := NewHandler(ServerDeps{
		DB:       fakePinger{},
		Verifier: verifier,
		Identity: repo,
		Auditor:  auditor,
	})

	now := time.Now().UTC()
	iat := now.Add(-1 * time.Minute)
	future := now.Add(10 * time.Minute)
	past := now.Add(-10 * time.Minute)

	validTokenA := makeSignedJWT(t, privJWK, kid, "user-a", "a@umkm.id", issuer, audience, iat, future)
	expiredTokenA := makeSignedJWT(t, privJWK, kid, "user-a", "a@umkm.id", issuer, audience, past.Add(-5*time.Minute), past)
	forgedTokenA := makeSignedJWT(t, rogueJWK, kid, "user-a", "a@umkm.id", issuer, audience, iat, future)
	wrongAudTokenA := makeSignedJWT(t, privJWK, kid, "user-a", "a@umkm.id", issuer, "other-api", iat, future)

	tests := []struct {
		name       string
		path       string
		token      string
		wantStatus int
		checkBody  func(t *testing.T, body []byte)
	}{
		{
			name:       "health endpoint returns 200 without auth",
			path:       "/health",
			wantStatus: http.StatusOK,
		},
		{
			name:       "ready endpoint returns 200 when DB and JWKS are healthy",
			path:       "/ready",
			wantStatus: http.StatusOK,
		},
		{
			name:       "me returns 200 and memberships for valid JWT",
			path:       "/api/v1/me",
			token:      validTokenA,
			wantStatus: http.StatusOK,
			checkBody: func(t *testing.T, body []byte) {
				var resp identity.MeResponse
				if err := json.Unmarshal(body, &resp); err != nil {
					t.Fatalf("unmarshaling /me: %v", err)
				}
				if resp.UserID != "user-a" || len(resp.Memberships) != 1 || resp.Memberships[0].TenantID != tenantA {
					t.Fatalf("unexpected /me response: %+v", resp)
				}
			},
		},
		{
			name:       "me rejects missing JWT with 401",
			path:       "/api/v1/me",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "me rejects expired JWT with 401",
			path:       "/api/v1/me",
			token:      expiredTokenA,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "me rejects forged JWT with 401",
			path:       "/api/v1/me",
			token:      forgedTokenA,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "me rejects wrong audience JWT with 401",
			path:       "/api/v1/me",
			token:      wrongAudTokenA,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "tenant context allows Tenant A owner to access Tenant A",
			path:       "/api/v1/tenants/" + tenantA.String() + "/context",
			token:      validTokenA,
			wantStatus: http.StatusOK,
			checkBody: func(t *testing.T, body []byte) {
				var resp identity.TenantContextResponse
				if err := json.Unmarshal(body, &resp); err != nil {
					t.Fatalf("unmarshaling tenant context: %v", err)
				}
				if resp.TenantID != tenantA || resp.Role != "owner" || resp.ServerTimeUTC == "" {
					t.Fatalf("unexpected tenant context: %+v", resp)
				}
			},
		},
		{
			name:       "tenant context denies cross-tenant access (Tenant A owner -> Tenant B)",
			path:       "/api/v1/tenants/" + tenantB.String() + "/context",
			token:      validTokenA,
			wantStatus: http.StatusForbidden,
			checkBody: func(t *testing.T, body []byte) {
				var env httpx.ErrorEnvelope
				if err := json.Unmarshal(body, &env); err != nil {
					t.Fatalf("unmarshaling error envelope: %v", err)
				}
				if env.Error.Code != "FORBIDDEN" || env.Error.RequestID == "" {
					t.Fatalf("unexpected error envelope: %+v", env)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Header().Get(httpx.RequestIDHeader) == "" {
				t.Fatalf("missing X-Request-ID response header")
			}
			if rec.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d (body=%s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.checkBody != nil {
				tt.checkBody(t, rec.Body.Bytes())
			}
		})
	}

	if len(auditor.events) == 0 {
		t.Fatalf("expected denied cross-tenant request to emit an audit event")
	}
}

func TestServer_ReadyReturns503WhenDatabaseDown(t *testing.T) {
	t.Parallel()

	handler := NewHandler(ServerDeps{
		DB: fakePinger{err: errors.New("postgres://secret:pass@localhost:5432/cuanih connection refused")},
	})

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got status %d, want 503", rec.Code)
	}
	body := rec.Body.String()
	for _, secret := range []string{"secret", "pass", "5432"} {
		if strings.Contains(body, secret) {
			t.Fatalf("ready error response leaked sensitive details: %s", body)
		}
	}
}

func TestServer_HealthAndMetricsEmitSecurityHeadersWithoutLeakingSecrets(t *testing.T) {
	t.Parallel()

	handler := NewHandler(ServerDeps{DB: fakePinger{}})

	for _, path := range []string{"/health", "/metrics"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d, want 200", path, rec.Code)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s missing baseline security headers: %+v", path, rec.Header())
		}
		lower := strings.ToLower(rec.Body.String())
		for _, sensitive := range []string{"postgres://", "password", "secret", "bearer", "jwks"} {
			if strings.Contains(lower, sensitive) {
				t.Fatalf("%s leaked sensitive token %q: %s", path, sensitive, rec.Body.String())
			}
		}
	}
}
