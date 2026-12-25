package mcpbridge

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var testToken = strings.Repeat("a", 64)

func TestBridge(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer "+testToken {
			t.Error("unexpected request")
		}
		var msg struct {
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
			return
		}
		if msg.Method != "initialize" && r.Header.Get("MCP-Protocol-Version") != "2025-11-25" {
			t.Error("missing negotiated version")
		}
		switch msg.Method {
		case "initialize":
			io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-11-25"}}`)
		case "notifications/initialized":
			w.WriteHeader(202)
		case "tools/list":
			io.WriteString(w, `{"jsonrpc":"2.0","id":"abc","result":{"tools":[]}}`)
		case "redirect":
			http.Redirect(w, r, "/other", 307)
		case "unauthorized":
			http.Error(w, testToken, 401)
		case "wrong-id":
			io.WriteString(w, `{"jsonrpc":"2.0","id":99,"result":{}}`)
		default:
			t.Error("unexpected method or redirect")
		}
	}))
	defer srv.Close()
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize"}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":"abc","method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"redirect"}
{"jsonrpc":"2.0","id":4,"method":"unauthorized"}
{"jsonrpc":"2.0","id":5,"method":"wrong-id"}`
	var out bytes.Buffer
	if err := run(t.Context(), srv.Client().Transport, srv.URL+"/mcp", testToken, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 || !strings.Contains(lines[0], "protocolVersion") || !strings.Contains(lines[1], `"tools":[]`) || strings.Contains(out.String(), testToken) {
		t.Fatal("bad stdio response")
	}
	for _, line := range lines[2:] {
		if !strings.Contains(line, `"code":-32000`) {
			t.Fatal("expected safe RPC error")
		}
	}
}

func TestRejectUnsafeConfig(t *testing.T) {
	for _, url := range []string{"http://example.org/mcp", "https://user@example.org/mcp", "https://example.org/mcp?key=1"} {
		if Run(t.Context(), url, testToken, strings.NewReader(""), io.Discard) == nil {
			t.Error("accepted unsafe endpoint")
		}
	}
	if Run(t.Context(), "https://example.org/mcp", "bad", strings.NewReader(""), io.Discard) == nil {
		t.Error("accepted malformed token")
	}
}
