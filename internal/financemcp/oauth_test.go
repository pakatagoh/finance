package financemcp

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func encodePart(value any) string {
	b, _ := json.Marshal(value)
	return base64.RawURLEncoding.EncodeToString(b)
}

func TestOAuthProtectedResource(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "test-key", "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	defer jwks.Close()
	issuer := "https://keycloak.example.test/realms/finance"
	resource := "https://finance.example.test/mcp"
	handler, err := NewWithOAuth(nil, strings.Repeat("0", 64), OAuthConfig{Issuer: issuer, JWKSURL: jwks.URL, Resource: resource})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	response, err := http.Get(server.URL + "/.well-known/oauth-protected-resource/mcp")
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
	}
	if json.NewDecoder(response.Body).Decode(&metadata) != nil || metadata.Resource != resource || len(metadata.Servers) != 1 || metadata.Servers[0] != issuer {
		t.Fatal("invalid protected-resource metadata")
	}
	response.Body.Close()

	sign := func(claims map[string]any) string {
		unsigned := encodePart(map[string]string{"alg": "RS256", "kid": "test-key"}) + "." + encodePart(claims)
		digest := sha256.Sum256([]byte(unsigned))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
	}
	valid := map[string]any{"iss": issuer, "aud": resource, "scope": "openid finance.read offline_access", "exp": time.Now().Add(time.Hour).Unix()}
	for _, test := range []struct {
		name       string
		mutate     func(map[string]any)
		wantStatus int
	}{
		{name: "valid", mutate: func(c map[string]any) {}, wantStatus: http.StatusOK},
		{name: "wrong audience", mutate: func(c map[string]any) { c["aud"] = "https://other.example.test/mcp" }, wantStatus: http.StatusUnauthorized},
		{name: "wrong issuer", mutate: func(c map[string]any) { c["iss"] = "https://other.example.test" }, wantStatus: http.StatusUnauthorized},
		{name: "expired", mutate: func(c map[string]any) { c["exp"] = time.Now().Add(-time.Minute).Unix() }, wantStatus: http.StatusUnauthorized},
		{name: "missing scope", mutate: func(c map[string]any) { c["scope"] = "openid" }, wantStatus: http.StatusForbidden},
		{name: "audience list", mutate: func(c map[string]any) { c["aud"] = []string{"other", resource} }, wantStatus: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			claims := map[string]any{}
			for k, v := range valid {
				claims[k] = v
			}
			test.mutate(claims)
			request, _ := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`))
			request.Header.Set("Authorization", "Bearer "+sign(claims))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != test.wantStatus {
				t.Fatalf("got %d, want %d", response.StatusCode, test.wantStatus)
			}
		})
	}
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/mcp", nil)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), "resource_metadata=") {
		t.Fatal("missing OAuth discovery challenge")
	}
}
