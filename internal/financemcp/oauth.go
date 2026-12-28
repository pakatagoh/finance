package financemcp

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// OAuthConfig identifies Finance as an OAuth protected resource. Issuer and
// JWKSURL are administrator-controlled configuration, never token claims.
type OAuthConfig struct {
	Issuer   string
	JWKSURL  string
	Resource string
}

type jwtClaims struct {
	Issuer    string          `json:"iss"`
	Expiry    int64           `json:"exp"`
	NotBefore int64           `json:"nbf"`
	Audience  json.RawMessage `json:"aud"`
	Scope     string          `json:"scope"`
}

type jwk struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type oauthAuthenticator struct {
	config  OAuthConfig
	client  *http.Client
	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

func newOAuthAuthenticator(config OAuthConfig) *oauthAuthenticator {
	return &oauthAuthenticator{config: config, client: &http.Client{Timeout: 5 * time.Second}}
}

func (a *oauthAuthenticator) authenticate(ctx context.Context, token string) (bool, error) {
	if len(token) == 0 || len(token) > 16<<10 {
		return false, errors.New("invalid token size")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false, errors.New("invalid JWT")
	}
	decode := func(part string, target any) error {
		b, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, target)
	}
	var header struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	var claims jwtClaims
	if decode(parts[0], &header) != nil || decode(parts[1], &claims) != nil || header.Algorithm != "RS256" || header.KeyID == "" {
		return false, errors.New("invalid JWT header or claims")
	}
	key, err := a.key(ctx, header.KeyID)
	if err != nil {
		return false, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false, errors.New("invalid JWT signature")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return false, errors.New("invalid JWT signature")
	}
	now := time.Now().Unix()
	if claims.Issuer != a.config.Issuer || claims.Expiry == 0 || now >= claims.Expiry || (claims.NotBefore != 0 && now < claims.NotBefore) {
		return false, errors.New("invalid issuer or token validity")
	}
	var audiences []string
	if json.Unmarshal(claims.Audience, &audiences) != nil {
		var audience string
		if json.Unmarshal(claims.Audience, &audience) != nil {
			return false, errors.New("invalid audience")
		}
		audiences = []string{audience}
	}
	foundAudience := false
	for _, audience := range audiences {
		foundAudience = foundAudience || audience == a.config.Resource
	}
	if !foundAudience {
		return false, errors.New("wrong audience")
	}
	foundScope := false
	for _, scope := range strings.Fields(claims.Scope) {
		foundScope = foundScope || scope == "finance.read"
	}
	return foundScope, nil
}

func (a *oauthAuthenticator) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if key := a.keys[kid]; key != nil && time.Since(a.fetched) < 15*time.Minute {
		return key, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.config.JWKSURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, errors.New("JWKS unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JWKS returned %d", resp.StatusCode)
	}
	var document struct {
		Keys []jwk `json:"keys"`
	}
	if json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&document) != nil {
		return nil, errors.New("invalid JWKS")
	}
	keys := make(map[string]*rsa.PublicKey)
	for _, item := range document.Keys {
		if item.Kty != "RSA" || item.Kid == "" {
			continue
		}
		n, errN := base64.RawURLEncoding.DecodeString(item.N)
		e, errE := base64.RawURLEncoding.DecodeString(item.E)
		if errN != nil || errE != nil || len(n) < 256 || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := new(big.Int).SetBytes(e)
		if !exponent.IsInt64() || exponent.Sign() <= 0 || exponent.Int64() > int64(^uint(0)>>1) {
			continue
		}
		keys[item.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(exponent.Int64())}
	}
	key := keys[kid]
	if key == nil {
		return nil, errors.New("unknown signing key")
	}
	a.keys, a.fetched = keys, time.Now()
	return key, nil
}
