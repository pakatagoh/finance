package financemcp

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPAccess(t *testing.T) {
	token := strings.Repeat("a", 64)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	for _, bad := range []string{"", "bad", digest + ","} {
		if _, err := New(nil, bad); err == nil {
			t.Fatal("accepted invalid token configuration")
		}
	}
	h, err := New(nil, digest)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		auth, origin string
		status       int
	}{
		{"", "", 401}, {"Bearer " + strings.Repeat("b", 64), "", 401}, {"Bearer " + token, "https://example.com", 403}, {"Bearer " + token, "", 200},
	} {
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", tc.auth)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status || (w.Code == 200 && strings.Count(w.Body.String(), `"readOnlyHint":true`) != 4) {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
	}
}
