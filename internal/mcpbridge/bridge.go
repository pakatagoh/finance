// Package mcpbridge forwards newline-delimited JSON-RPC to Finance's
// stateless JSON MCP endpoint. It does not support SSE or session state.
package mcpbridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

const maxResponse = 8 << 20

func Run(ctx context.Context, endpoint, token string, in io.Reader, out io.Writer) error {
	return run(ctx, http.DefaultTransport, endpoint, token, in, out)
}

func run(ctx context.Context, transport http.RoundTripper, endpoint, token string, in io.Reader, out io.Writer) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/mcp" {
		return errors.New("expected HTTPS Finance endpoint ending in /mcp")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(token) {
		return errors.New("invalid Finance MCP token format")
	}
	// Even redirects to another path on the same host must not receive the credential.
	client := &http.Client{
		Transport: transport, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, (64<<10)+2)
	enc := json.NewEncoder(out)
	var version string
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(line, &msg) != nil || msg.Method == "" {
			return errors.New("invalid MCP request")
		}
		body, err := post(ctx, client, endpoint, token, version, line)
		// Notifications never get a stdio response.
		if msg.ID == nil {
			continue
		}
		var reply struct {
			ID     json.RawMessage `json:"id"`
			Result struct {
				Version string `json:"protocolVersion"`
			} `json:"result"`
		}
		if err != nil || json.Unmarshal(body, &reply) != nil || !bytes.Equal(msg.ID, reply.ID) {
			// Do not forward proxy error pages, headers, or transport diagnostics.
			if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32000, "message": "Finance MCP request failed; check connectivity and credentials"}}); err != nil {
				return err
			}
			continue
		}
		if msg.Method == "initialize" {
			version = reply.Result.Version
		}
		if err := enc.Encode(json.RawMessage(body)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func post(ctx context.Context, client *http.Client, endpoint, token, version string, line []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(line))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if version != "" {
		req.Header.Set("MCP-Protocol-Version", version)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("no JSON response")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if len(data) > maxResponse {
		return nil, errors.New("response too large")
	}
	return data, err
}
