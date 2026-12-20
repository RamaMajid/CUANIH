package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jws"
	"github.com/lestrrat-go/jwx/v2/jwt"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
)

var (
	// ErrInvalidToken indicates a missing, malformed, expired, forged, or disallowed JWT.
	ErrInvalidToken = errors.New("invalid or expired authentication token")
)

// Identity carries verified minimal identity claims from a Better Auth JWT (ADR 0002).
// Authorization claims (role, tenant_id) are intentionally excluded and must be resolved in PostgreSQL.
type Identity struct {
	UserID      string
	Email       string
	DisplayName *string
}

type identityContextKey struct{}

// WithIdentity attaches verified identity to ctx.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, id)
}

// IdentityFromContext retrieves verified identity from ctx.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityContextKey{}).(Identity)
	return id, ok
}

// Verifier validates raw Bearer JWT strings and returns a verified Identity.
type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Identity, error)
	Ping(ctx context.Context) error
}

// JWKSVerifier validates asymmetric JWTs locally using a cached JWKS endpoint or static key set.
type JWKSVerifier struct {
	issuer   string
	audience string
	jwksURL  string
	cache    *jwk.Cache
	static   jwk.Set
	clock    jwt.Clock
	leeway   time.Duration
}

// JWKSVerifierConfig configures a JWKSVerifier.
type JWKSVerifierConfig struct {
	JWKSURL         string
	Issuer          string
	Audience        string
	RefreshInterval time.Duration
	HTTPClient      *http.Client
	Clock           jwt.Clock
	AcceptableSkew  time.Duration
}

// NewJWKSVerifier creates a verifier backed by an auto-refreshing remote JWKS endpoint.
func NewJWKSVerifier(ctx context.Context, cfg JWKSVerifierConfig) (*JWKSVerifier, error) {
	if strings.TrimSpace(cfg.JWKSURL) == "" {
		return nil, errors.New("jwks url is required")
	}
	if strings.TrimSpace(cfg.Issuer) == "" {
		return nil, errors.New("jwt issuer is required")
	}
	if strings.TrimSpace(cfg.Audience) == "" {
		return nil, errors.New("jwt audience is required")
	}

	refresh := cfg.RefreshInterval
	if refresh <= 0 {
		refresh = 15 * time.Minute
	}
	leeway := cfg.AcceptableSkew
	if leeway <= 0 {
		leeway = 5 * time.Second
	}

	cache := jwk.NewCache(ctx)
	opts := []jwk.RegisterOption{
		jwk.WithMinRefreshInterval(refresh),
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, jwk.WithHTTPClient(cfg.HTTPClient))
	}
	if err := cache.Register(cfg.JWKSURL, opts...); err != nil {
		return nil, fmt.Errorf("registering jwks cache: %w", err)
	}

	return &JWKSVerifier{
		issuer:   cfg.Issuer,
		audience: cfg.Audience,
		jwksURL:  cfg.JWKSURL,
		cache:    cache,
		clock:    cfg.Clock,
		leeway:   leeway,
	}, nil
}

// NewStaticJWKSVerifier creates a verifier backed by an in-memory jwk.Set (for deterministic unit tests).
func NewStaticJWKSVerifier(keySet jwk.Set, issuer, audience string, clock jwt.Clock) (*JWKSVerifier, error) {
	if keySet == nil {
		return nil, errors.New("key set is required")
	}
	if strings.TrimSpace(issuer) == "" || strings.TrimSpace(audience) == "" {
		return nil, errors.New("issuer and audience are required")
	}
	return &JWKSVerifier{
		issuer:   issuer,
		audience: audience,
		static:   keySet,
		clock:    clock,
		leeway:   5 * time.Second,
	}, nil
}

// Ping verifies that the JWKS key set is reachable and contains at least one key.
func (v *JWKSVerifier) Ping(ctx context.Context) error {
	set, err := v.getKeySet(ctx)
	if err != nil {
		return err
	}
	if set.Len() == 0 {
		return errors.New("jwks key set is empty")
	}
	return nil
}

// Verify checks JWS header (alg + kid), asymmetric signature against JWKS, iss, aud, exp, and sub.
func (v *JWKSVerifier) Verify(ctx context.Context, rawToken string) (Identity, error) {
	tokenBytes := []byte(strings.TrimSpace(rawToken))
	if len(tokenBytes) == 0 {
		return Identity{}, ErrInvalidToken
	}

	// Inspect the JWS header first so we enforce an explicit kid and asymmetric-only algorithm allowlist.
	msg, err := jws.Parse(tokenBytes)
	if err != nil || len(msg.Signatures()) != 1 {
		return Identity{}, ErrInvalidToken
	}
	hdr := msg.Signatures()[0].ProtectedHeaders()
	alg := hdr.Algorithm()
	if !isAllowedAsymmetricAlg(alg) {
		return Identity{}, ErrInvalidToken
	}
	kid := strings.TrimSpace(hdr.KeyID())
	if kid == "" {
		return Identity{}, ErrInvalidToken
	}

	keySet, err := v.getKeySetForKID(ctx, kid)
	if err != nil {
		return Identity{}, ErrInvalidToken
	}

	parseOpts := []jwt.ParseOption{
		jwt.WithKeySet(keySet, jws.WithRequireKid(true)),
		jwt.WithValidate(true),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.audience),
		jwt.WithAcceptableSkew(v.leeway),
	}
	if v.clock != nil {
		parseOpts = append(parseOpts, jwt.WithClock(v.clock))
	}

	tok, err := jwt.Parse(tokenBytes, parseOpts...)
	if err != nil {
		return Identity{}, ErrInvalidToken
	}

	// Require an explicit expiration claim so non-expiring tokens are never accepted.
	if tok.Expiration().IsZero() {
		return Identity{}, ErrInvalidToken
	}
	sub := strings.TrimSpace(tok.Subject())
	if sub == "" {
		return Identity{}, ErrInvalidToken
	}

	identity := Identity{
		UserID: sub,
	}
	if emailVal, ok := tok.Get("email"); ok {
		if email, ok := emailVal.(string); ok {
			identity.Email = strings.TrimSpace(email)
		}
	}
	if nameVal, ok := tok.Get("name"); ok {
		if name, ok := nameVal.(string); ok && strings.TrimSpace(name) != "" {
			clean := strings.TrimSpace(name)
			identity.DisplayName = &clean
		}
	}

	return identity, nil
}

func (v *JWKSVerifier) getKeySet(ctx context.Context) (jwk.Set, error) {
	if v.static != nil {
		return v.static, nil
	}
	set, err := v.cache.Get(ctx, v.jwksURL)
	if err != nil {
		return nil, fmt.Errorf("fetching jwks: %w", err)
	}
	return set, nil
}

func (v *JWKSVerifier) getKeySetForKID(ctx context.Context, kid string) (jwk.Set, error) {
	set, err := v.getKeySet(ctx)
	if err != nil {
		return nil, err
	}
	if _, found := set.LookupKeyID(kid); found {
		return set, nil
	}
	// On an unknown kid against a live endpoint, trigger a single refresh to handle key rotation.
	if v.cache != nil {
		refreshed, refreshErr := v.cache.Refresh(ctx, v.jwksURL)
		if refreshErr != nil {
			return nil, fmt.Errorf("refreshing jwks: %w", refreshErr)
		}
		if _, found := refreshed.LookupKeyID(kid); found {
			return refreshed, nil
		}
	}
	return nil, ErrInvalidToken
}

func isAllowedAsymmetricAlg(alg jwa.SignatureAlgorithm) bool {
	switch alg {
	case jwa.EdDSA,
		jwa.ES256, jwa.ES384, jwa.ES512,
		jwa.RS256, jwa.RS384, jwa.RS512,
		jwa.PS256, jwa.PS384, jwa.PS512:
		return true
	default:
		return false
	}
}

// RequireAuth verifies the Authorization: Bearer <jwt> header and attaches auth.Identity to context.
func RequireAuth(verifier Verifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rawToken, ok := extractBearerToken(r.Header.Get("Authorization"))
			if !ok {
				httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "missing or malformed bearer token")
				return
			}

			identity, err := verifier.Verify(r.Context(), rawToken)
			if err != nil {
				httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired authentication token")
				return
			}

			ctx := WithIdentity(r.Context(), identity)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func extractBearerToken(header string) (string, bool) {
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}
