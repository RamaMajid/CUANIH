package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

const (
	testIssuer   = "http://localhost:3000"
	testAudience = "cuanih-api"
)

type fixedClock struct {
	now time.Time
}

func (c fixedClock) Now() time.Time { return c.now }

func newTestEd25519KeyPair(t *testing.T, kid string) (jwk.Key, jwk.Key) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating ed25519 key: %v", err)
	}
	privKey, err := jwk.FromRaw(priv)
	if err != nil {
		t.Fatalf("wrapping private key: %v", err)
	}
	_ = privKey.Set(jwk.KeyIDKey, kid)
	_ = privKey.Set(jwk.AlgorithmKey, jwa.EdDSA)

	pubKey, err := jwk.FromRaw(pub)
	if err != nil {
		t.Fatalf("wrapping public key: %v", err)
	}
	_ = pubKey.Set(jwk.KeyIDKey, kid)
	_ = pubKey.Set(jwk.AlgorithmKey, jwa.EdDSA)
	return privKey, pubKey
}

func newTestRSAKeyPair(t *testing.T, kid string) (jwk.Key, jwk.Key) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating rsa key: %v", err)
	}
	privKey, err := jwk.FromRaw(priv)
	if err != nil {
		t.Fatalf("wrapping rsa private key: %v", err)
	}
	_ = privKey.Set(jwk.KeyIDKey, kid)
	_ = privKey.Set(jwk.AlgorithmKey, jwa.RS256)

	pubKey, err := jwk.FromRaw(&priv.PublicKey)
	if err != nil {
		t.Fatalf("wrapping rsa public key: %v", err)
	}
	_ = pubKey.Set(jwk.KeyIDKey, kid)
	_ = pubKey.Set(jwk.AlgorithmKey, jwa.RS256)
	return privKey, pubKey
}

func signToken(t *testing.T, privKey jwk.Key, alg jwa.SignatureAlgorithm, kid string, tok jwt.Token) string {
	t.Helper()
	hdrs := jws.NewHeaders()
	if kid != "" {
		if err := hdrs.Set(jws.KeyIDKey, kid); err != nil {
			t.Fatalf("setting kid header: %v", err)
		}
	}
	signed, err := jwt.Sign(tok, jwt.WithKey(alg, privKey, jws.WithProtectedHeaders(hdrs)))
	if err != nil {
		t.Fatalf("signing token: %v", err)
	}
	return string(signed)
}

func buildToken(t *testing.T, sub, iss, aud string, exp time.Time, extras map[string]any) jwt.Token {
	t.Helper()
	b := jwt.NewBuilder().
		Subject(sub).
		Issuer(iss).
		Audience([]string{aud}).
		IssuedAt(exp.Add(-10 * time.Minute))
	if !exp.IsZero() {
		b = b.Expiration(exp)
	}
	for k, v := range extras {
		b = b.Claim(k, v)
	}
	tok, err := b.Build()
	if err != nil {
		t.Fatalf("building token: %v", err)
	}
	return tok
}

func TestJWKSVerifier_Verify(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	edPriv, edPub := newTestEd25519KeyPair(t, "ed-key-1")
	unknownKidPriv, _ := newTestEd25519KeyPair(t, "unknown-kid")
	rsaPriv, rsaPub := newTestRSAKeyPair(t, "rsa-key-1")
	attackerPriv, _ := newTestEd25519KeyPair(t, "ed-key-1")

	set := jwk.NewSet()
	_ = set.AddKey(edPub)
	_ = set.AddKey(rsaPub)

	verifier, err := NewStaticJWKSVerifier(set, testIssuer, testAudience, fixedClock{now: now})
	if err != nil {
		t.Fatalf("creating verifier: %v", err)
	}

	hsKey, err := jwk.FromRaw([]byte("symmetric-secret-must-be-rejected-32b"))
	if err != nil {
		t.Fatalf("creating hs key: %v", err)
	}
	_ = hsKey.Set(jwk.KeyIDKey, "ed-key-1")

	tests := []struct {
		name       string
		token      string
		wantErr    bool
		wantUserID string
		wantEmail  string
	}{
		{
			name: "valid EdDSA token maps minimal identity and ignores forged role claim",
			token: signToken(t, edPriv, jwa.EdDSA, "ed-key-1", buildToken(t, "usr_01", testIssuer, testAudience, now.Add(5*time.Minute), map[string]any{
				"email":     "owner@umkm.id",
				"name":      "Budi",
				"role":      "superadmin",
				"tenant_id": "forged-tenant",
			})),
			wantErr:    false,
			wantUserID: "usr_01",
			wantEmail:  "owner@umkm.id",
		},
		{
			name: "valid RS256 token accepted",
			token: signToken(t, rsaPriv, jwa.RS256, "rsa-key-1", buildToken(t, "usr_02", testIssuer, testAudience, now.Add(5*time.Minute), map[string]any{
				"email": "staff@umkm.id",
			})),
			wantErr:    false,
			wantUserID: "usr_02",
			wantEmail:  "staff@umkm.id",
		},
		{
			name:    "expired token rejected",
			token:   signToken(t, edPriv, jwa.EdDSA, "ed-key-1", buildToken(t, "usr_01", testIssuer, testAudience, now.Add(-2*time.Minute), nil)),
			wantErr: true,
		},
		{
			name:    "forged signature with different key rejected",
			token:   signToken(t, attackerPriv, jwa.EdDSA, "ed-key-1", buildToken(t, "usr_01", testIssuer, testAudience, now.Add(5*time.Minute), nil)),
			wantErr: true,
		},
		{
			name:    "wrong audience rejected",
			token:   signToken(t, edPriv, jwa.EdDSA, "ed-key-1", buildToken(t, "usr_01", testIssuer, "wrong-aud", now.Add(5*time.Minute), nil)),
			wantErr: true,
		},
		{
			name:    "wrong issuer rejected",
			token:   signToken(t, edPriv, jwa.EdDSA, "ed-key-1", buildToken(t, "usr_01", "https://evil.example", testAudience, now.Add(5*time.Minute), nil)),
			wantErr: true,
		},
		{
			name:    "unknown kid rejected",
			token:   signToken(t, unknownKidPriv, jwa.EdDSA, "unknown-kid", buildToken(t, "usr_01", testIssuer, testAudience, now.Add(5*time.Minute), nil)),
			wantErr: true,
		},
		{
			name:    "missing exp claim rejected",
			token:   signToken(t, edPriv, jwa.EdDSA, "ed-key-1", buildToken(t, "usr_01", testIssuer, testAudience, time.Time{}, nil)),
			wantErr: true,
		},
		{
			name:    "empty sub rejected",
			token:   signToken(t, edPriv, jwa.EdDSA, "ed-key-1", buildToken(t, "", testIssuer, testAudience, now.Add(5*time.Minute), nil)),
			wantErr: true,
		},
		{
			name:    "symmetric HS256 algorithm rejected",
			token:   signToken(t, hsKey, jwa.HS256, "ed-key-1", buildToken(t, "usr_01", testIssuer, testAudience, now.Add(5*time.Minute), nil)),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := verifier.Verify(context.Background(), tt.token)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got identity %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.UserID != tt.wantUserID || got.Email != tt.wantEmail {
				t.Fatalf("got %+v, want user=%q email=%q", got, tt.wantUserID, tt.wantEmail)
			}
		})
	}
}

func TestNewJWKSVerifier_LiveHTTPAndRotation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	priv1, pub1 := newTestEd25519KeyPair(t, "key-v1")
	priv2, pub2 := newTestEd25519KeyPair(t, "key-v2")

	currentSet := jwk.NewSet()
	_ = currentSet.AddKey(pub1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(currentSet)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	verifier, err := NewJWKSVerifier(ctx, JWKSVerifierConfig{
		JWKSURL:         srv.URL,
		Issuer:          testIssuer,
		Audience:        testAudience,
		RefreshInterval: time.Minute,
		HTTPClient:      srv.Client(),
		Clock:           fixedClock{now: now},
	})
	if err != nil {
		t.Fatalf("creating live verifier: %v", err)
	}

	if err := verifier.Ping(ctx); err != nil {
		t.Fatalf("expected healthy JWKS ping: %v", err)
	}

	tok1 := signToken(t, priv1, jwa.EdDSA, "key-v1", buildToken(t, "usr_live", testIssuer, testAudience, now.Add(5*time.Minute), nil))
	id, err := verifier.Verify(ctx, tok1)
	if err != nil || id.UserID != "usr_live" {
		t.Fatalf("expected key-v1 verification to succeed, id=%+v err=%v", id, err)
	}

	// Simulate key rotation to key-v2.
	_ = currentSet.AddKey(pub2)
	tok2 := signToken(t, priv2, jwa.EdDSA, "key-v2", buildToken(t, "usr_rotated", testIssuer, testAudience, now.Add(5*time.Minute), nil))
	id2, err := verifier.Verify(ctx, tok2)
	if err != nil || id2.UserID != "usr_rotated" {
		t.Fatalf("expected rotated key-v2 verification to succeed, id=%+v err=%v", id2, err)
	}
}

func TestRequireAuthMiddleware(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	priv, pub := newTestEd25519KeyPair(t, "k1")
	set := jwk.NewSet()
	_ = set.AddKey(pub)

	verifier, err := NewStaticJWKSVerifier(set, testIssuer, testAudience, fixedClock{now: now})
	if err != nil {
		t.Fatalf("creating verifier: %v", err)
	}

	validTok := signToken(t, priv, jwa.EdDSA, "k1", buildToken(t, "usr_1", testIssuer, testAudience, now.Add(5*time.Minute), nil))
	expiredTok := signToken(t, priv, jwa.EdDSA, "k1", buildToken(t, "usr_1", testIssuer, testAudience, now.Add(-time.Minute), nil))

	handler := RequireAuth(verifier)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := IdentityFromContext(r.Context())
		if !ok || id.UserID != "usr_1" {
			t.Fatalf("identity missing from context")
		}
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{name: "valid bearer token", authHeader: "Bearer " + validTok, wantStatus: http.StatusOK},
		{name: "missing authorization header", authHeader: "", wantStatus: http.StatusUnauthorized},
		{name: "non-bearer scheme", authHeader: "Basic dXNlcjpwYXNz", wantStatus: http.StatusUnauthorized},
		{name: "expired bearer token", authHeader: "Bearer " + expiredTok, wantStatus: http.StatusUnauthorized},
		{name: "garbage token", authHeader: "Bearer not-a-jwt", wantStatus: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d (body=%s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
		})
	}
}
