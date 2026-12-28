//go:build integration

package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pakatagoh/finance/internal/migrations"
	"github.com/pakatagoh/finance/internal/storage"
)

// Exercise real routing, reporting SQL and ledger filters together. In particular,
// the first item in February Singapore time is still in January in UTC.
func TestGridDrillDowns(t *testing.T) {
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
	schema := "test_grid_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	if err = runMigrations(ctx, u.String(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = pool.Exec(ctx, `INSERT INTO transactions(source_mailbox,gmail_message_id,occurred_at,timestamp_source,source_occurred_text,bank,source_type,kind,direction,currency,amount_minor,merchant,card_suffix)
 SELECT 'test', n::text,'2024-01-31 16:00:00+00'::timestamptz + n * interval '1 hour','transaction','test','Sample','mail',
 CASE WHEN n=2 THEN 'funds_transfer' ELSE 'credit_card' END,'debit',CASE WHEN n=3 THEN 'USD' ELSE 'SGD' END,123,'Cafe & Tea',CASE WHEN n=0 THEN 'masked-0012' WHEN n=1 THEN '3456' END FROM generate_series(-1,3) n`)
	if err != nil {
		t.Fatal(err)
	}
	server, _ := newHTTPServer(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), "sample", "http://localhost:8080")
	get := func(path string) *goquery.Document {
		t.Helper()
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s returned %d", path, w.Code)
		}
		doc, err := goquery.NewDocumentFromReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	home := get("/?month=2024-02")
	if got := home.Find("#ov-trend .ov-big").Text(); got != "$3.69" || home.Find(".ov-entry").Length() != 3 {
		t.Fatalf("incorrect overview: %s", got)
	}
	follow := func(doc *goquery.Document, selector string) *goquery.Document {
		t.Helper()
		link, ok := doc.Find(selector).First().Attr("href")
		if !ok {
			t.Fatalf("missing link %s", selector)
		}
		return get(link)
	}
	t.Run("compare separate cards within one bank", func(t *testing.T) {
		cards := home.Find(`#ov-lines input[aria-label*="Credit card"]`)
		if cards.Length() != 2 || !strings.Contains(cards.First().AttrOr("aria-label", ""), "••0012") {
			t.Fatal("missing masked cards")
		}
		line := cards.First().AttrOr("value", "")
		comparison := get("/?month=2024-02&line=" + url.QueryEscape(line))
		if comparison.Find("#ov-trend .ov-big").Text() != "$1.23" || comparison.Find(".ov-plot .ov-series").Length() != 1 || comparison.Find(".ov-entry").Length() != 3 {
			t.Fatal("card line selection changed scope or combined two cards")
		}
	})
	day := follow(home, "#ov-day-1")
	if day.Find("a.tx-row").Length() != 3 || day.Find(`input[name="date"]`).AttrOr("value", "") != "2024-02-01" {
		t.Fatal("calendar did not open the exact Singapore date")
	}
	if history := get("/transactions?date=2024-01-31&currency=SGD"); history.Find("a.tx-row").Length() != 1 {
		t.Fatal("date picker did not respect the Singapore midnight boundary")
	}
	charges := follow(home, "a.ov-review")
	if charges.Find("a.tx-row").Length() != 3 {
		t.Fatal("review and list disagree")
	}
	if follow(charges, "a.tx-row").Find("#transaction-detail").Length() != 1 {
		t.Fatal("missing detail")
	}
	flow := follow(home, `.g-nav [href^="/flow"]`)
	if flow.Find("#outgoing-methods").Length() != 1 || flow.Find(".ins-outgoing b").Text() != home.Find("#ov-trend .ov-big").Text() {
		t.Fatal("flow and overview outgoing totals disagree")
	}
	merchants := follow(home, `.g-nav [href^="/merchants"]`)
	if follow(merchants, `#merchant-ticket a[href^="/transactions?"]`).Find("a.tx-row").Length() != 2 {
		t.Fatal("wrong merchant history")
	}

	t.Run("note edits preserve categorization and mappings", func(t *testing.T) {
		store := storage.TransactionStore{Pool: pool}
		var category, first, second string
		if err := pool.QueryRow(ctx, `INSERT INTO categories(slug,name) VALUES ('sample','Sample') RETURNING id`).Scan(&category); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `UPDATE transactions SET category_id=$1, category_source='jev', category_confidence=0.9, category_model='model' WHERE gmail_message_id='0' RETURNING id`, category).Scan(&first); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT id FROM transactions WHERE gmail_message_id='1'`).Scan(&second); err != nil {
			t.Fatal(err)
		}
		note := "Remember"
		saved, err := store.UpdateEnrichment(ctx, first, &category, &note, false)
		if err != nil || saved.CategorySource != "jev" || saved.CategoryConfidence == nil || saved.CategoryModel == nil || saved.Notes == nil || *saved.Notes != note {
			t.Fatalf("notes-only save changed category metadata: %v", err)
		}
		checkMappings := func(want int) {
			t.Helper()
			var n int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM category_mappings WHERE source='user'`).Scan(&n); err != nil || n != want {
				t.Fatalf("expected %d mappings, got %d (%v)", want, n, err)
			}
		}
		checkMappings(0)
		if _, err = store.UpdateEnrichment(ctx, first, nil, &note, false); err != nil {
			t.Fatal(err)
		}
		if _, err = store.UpdateEnrichment(ctx, first, &category, &note, false); err != nil {
			t.Fatal(err)
		}
		checkMappings(1)
		if _, err = store.UpdateEnrichment(ctx, second, nil, &note, false); err != nil {
			t.Fatal(err)
		}
		checkMappings(1)
		if _, err = store.UpdateEnrichment(ctx, first, &category, &note, true); err != nil {
			t.Fatal(err)
		}
		match, err := store.GetTransaction(ctx, second)
		if err != nil || match.CategorySource != "user" || match.CategoryID == nil || *match.CategoryID != category {
			t.Fatalf("explicit bulk category was not applied: %v", err)
		}
		if _, err = store.UpdateEnrichment(ctx, first, nil, &note, false); err != nil {
			t.Fatal(err)
		}
		checkMappings(0)
	})
}
