//go:build integration

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pakatagoh/finance/internal/financemcp"
	"github.com/pakatagoh/finance/internal/migrations"
)

type bearerTransport string

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPIntegration(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("requires DATABASE_URL")
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "test_mcp_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	values := u.Query()
	values.Set("search_path", schema)
	u.RawQuery = values.Encode()
	if err = runMigrations(ctx, u.String(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	_, err = admin.Exec(ctx, `INSERT INTO `+schema+`.categories(slug,name) VALUES ('food','Food');
 INSERT INTO `+schema+`.transactions(source_mailbox,gmail_message_id,occurred_at,timestamp_source,source_occurred_text,bank,source_type,kind,direction,currency,amount_minor,merchant,category_id,notes)
 SELECT 'private',i::text,'2026-01-01T00:00:00Z'::timestamptz + (i-1)*interval '1 hour','transaction','private','demo','mail','paynow',
 CASE WHEN i=2 THEN 'credit' ELSE 'debit' END,CASE WHEN i=3 THEN 'USD' ELSE 'SGD' END, 101,'Cafe 100%',
 CASE WHEN i=1 THEN NULL ELSE c.id END,'private' FROM generate_series(1,52) i CROSS JOIN `+schema+`.categories c`)
	if err != nil {
		t.Fatal(err)
	}
	values.Set("default_transaction_read_only", "on")
	u.RawQuery = values.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	token := uuid.NewString()
	h, err := financemcp.New(pool, fmt.Sprintf("%x", sha256.Sum256([]byte(token))))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport(token)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call := func(name string, args map[string]any, out any) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if out == nil && result.IsError {
			return
		}
		if out == nil || result.IsError {
			t.Fatalf("%s: %+v", name, result.Content[0])
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil || strings.Contains(string(data), "private") {
			t.Fatal("invalid or sensitive output")
		}
		if err = json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
	args := map[string]any{"start": "2026-01-01T00:00:00Z", "end": "2026-01-03T03:00:00Z", "counterparty": "cafe 100%"}
	var list financemcp.Results[financemcp.Transaction]
	call("list_transactions", args, &list)
	if len(list.Rows) != 50 || !list.HasMore {
		t.Fatalf("first page: %d", len(list.Rows))
	}
	args["offset"] = 50
	call("list_transactions", args, &list)
	if len(list.Rows) != 1 || list.HasMore || list.Rows[0].Category != "" {
		t.Fatal("unexpected final page")
	}
	var detail financemcp.Transaction
	call("get_transaction", map[string]any{"id": list.Rows[0].ID}, &detail)
	if detail != list.Rows[0] {
		t.Fatal("wrong transaction")
	}
	var cats financemcp.Results[financemcp.Category]
	call("list_categories", map[string]any{}, &cats)
	if len(cats.Rows) != 1 || cats.Rows[0].Slug != "food" {
		t.Fatal("missing category")
	}
	delete(args, "offset")
	args["group_by"] = "category"
	var totals financemcp.Results[financemcp.Total]
	call("summarize_transactions", args, &totals)
	if len(totals.Rows) != 4 || totals.Rows[1].AmountMinor != "4848" || totals.Rows[1].Group != "food" {
		t.Fatalf("wrong groups: %+v", totals)
	}
	args["currency"] = "EUR"
	call("summarize_transactions", args, &totals)
	if len(totals.Rows) != 0 || totals.HasMore {
		t.Fatal("expected empty result")
	}
	args["end"] = args["start"]
	call("summarize_transactions", args, nil)
}
