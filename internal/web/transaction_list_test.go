package web

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/pakatagoh/finance/internal/transactions"
)

type listStoreStub struct {
	page      transactions.Page
	err       error
	gotFilter transactions.Filter
	gotPage   int
}

func (s *listStoreStub) Execute(_ context.Context, f transactions.Filter, p int) (transactions.Page, error) {
	s.gotFilter = f
	s.gotPage = p
	return s.page, s.err
}

func TestTransactionsHandlerQueryFailureRendersUsableHTML(t *testing.T) {
	for _, tc := range []struct {
		name string
		hx   bool
	}{{name: "full page"}, {name: "HTMX fragment", hx: true}} {
		t.Run(tc.name, func(t *testing.T) {
			h := TransactionsHandler(&listStoreStub{err: errors.New("database unavailable")})
			r := httptest.NewRequest(http.MethodGet, "/transactions?bank=DBS&type=card&category=Food&page=2", nil)
			if tc.hx {
				r.Header.Set("HX-Request", "true")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			doc := parseHTML(t, w.Body.String())
			if w.Code != http.StatusInternalServerError || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("status/type: %d %q", w.Code, w.Header().Get("Content-Type"))
			}
			if doc.Find("#transaction-results").Length() != 1 || !strings.Contains(doc.Find("[role=alert]").Text(), "We couldn’t load your transactions") {
				t.Fatalf("missing list error: %s", w.Body.String())
			}
			if doc.Find(`select[name=bank] option[value="DBS"][selected]`).Length() != 1 || doc.Find(`select[name=type] option[value="card"][selected]`).Length() != 1 || doc.Find(`select[name=category] option[value="Food"][selected]`).Length() != 1 {
				t.Fatalf("filters not preserved: %s", w.Body.String())
			}
			retry := doc.Find(`[role=alert] a[href="/transactions?bank=DBS&category=Food&page=2&type=card"]`)
			if retry.Length() != 1 || retry.AttrOr("hx-get", "") == "" || retry.AttrOr("hx-target", "") != "#transaction-results" {
				t.Fatalf("retry unavailable: %s", w.Body.String())
			}
			if tc.hx && strings.Contains(w.Body.String(), "<html") {
				t.Fatalf("HTMX response contains shell")
			}
			if !tc.hx && (doc.Find("html").Length() != 1 || doc.Find("header a.g-brand").Text() != "Finance") {
				t.Fatalf("normal response missing shell")
			}
		})
	}
}

func TestTransactionsHandlerDoesNotLogRawStorageError(t *testing.T) {
	var logs bytes.Buffer
	secret := "postgres://user:password@db/finance"
	h := TransactionsHandlerWithLogger(
		&listStoreStub{err: errors.New(secret)},
		slog.New(slog.NewJSONHandler(&logs, nil)),
	)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/transactions", nil))
	if strings.Contains(logs.String(), secret) || !strings.Contains(logs.String(), "storage failure") {
		t.Fatalf("unsafe or missing list error log: %s", logs.String())
	}
}

func TestTransactionsErrorHTMXControlsCarryResponseNonce(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/transactions", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	ContentSecurityPolicy(TransactionsHandler(&listStoreStub{err: errors.New("unavailable")})).ServeHTTP(rec, req)
	nonce := responseNonce(t, rec)
	doc := parseHTML(t, rec.Body.String())
	controls := doc.Find("[hx-get]")
	if controls.Length() == 0 {
		t.Fatal("transaction error response has no HTMX controls")
	}
	controls.Each(func(_ int, control *goquery.Selection) {
		if control.AttrOr("hx-nonce", "") != nonce {
			t.Errorf("HTMX control missing response nonce: %s", rec.Body.String())
		}
	})
}

func TestTransactionsHandlerEmptyStateFullAndHTMX(t *testing.T) {
	s := &listStoreStub{page: transactions.Page{Filter: transactions.Filter{Bank: "DBS", Type: "card", Category: "Food"}, Page: 2}}
	h := TransactionsHandler(s)
	for _, tc := range []struct {
		name string
		hx   bool
	}{
		{name: "full page"},
		{name: "HTMX fragment", hx: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/transactions?bank=DBS&type=card&category=Food&page=2", nil)
			if tc.hx {
				r.Header.Set("HX-Request", "true")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != http.StatusOK || !strings.Contains(body, "No matching transactions") || !strings.Contains(body, "Try adjusting your filters to see more transactions.") {
				t.Fatalf("empty response: code=%d body=%s", w.Code, body)
			}
			if strings.Contains(body, "No transactions found.") || strings.Contains(body, "<tr>") || strings.Contains(body, "Import") {
				t.Fatalf("empty response contains fake row or CTA: %s", body)
			}
			if tc.hx && strings.Contains(body, "<html") {
				t.Fatalf("HTMX response was not a fragment: %s", body)
			}
			if s.gotFilter != (transactions.Filter{Bank: "DBS", Type: "card", Category: "Food"}) || s.gotPage != 2 {
				t.Fatalf("store args = %+v page %d", s.gotFilter, s.gotPage)
			}
		})
	}
}

func TestTransactionsHandlerFullAndHTMX(t *testing.T) {
	s := &listStoreStub{page: transactions.Page{Total: 26, Page: 2, Items: []transactions.ListItem{{ID: "abc", OccurredAt: time.Date(2026, 1, 2, 16, 0, 0, 0, time.UTC), Bank: "DBS", Type: "card", MerchantPayee: "Shop", MaskedSuffix: "1234", Category: "Food", Currency: "SGD", Direction: "debit", AmountMinor: 1250}}, Filter: transactions.Filter{Bank: "DBS"}}}
	h := TransactionsHandler(s)
	r := httptest.NewRequest(http.MethodGet, "/transactions?bank=DBS&type=card&category=food&page=2", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "03 January 2026 00:00") || !strings.Contains(body, "−$12.50") || !strings.Contains(body, "page=1") {
		t.Fatalf("full response missing expected content: code=%d body=%s", w.Code, body)
	}
	if s.gotFilter.Bank != "DBS" || s.gotFilter.Type != "card" || s.gotPage != 2 {
		t.Fatalf("store args = %+v page %d", s.gotFilter, s.gotPage)
	}
	r = httptest.NewRequest(http.MethodGet, "/transactions?page=2", nil)
	r.Header.Set("HX-Request", "true")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "<html") || !strings.Contains(w.Body.String(), "transaction-results") {
		t.Fatalf("HTMX response not fragment: %s", w.Body.String())
	}
	doc := parseHTML(t, w.Body.String())
	if doc.Find(`form[hx-target="#transaction-results"][hx-swap="outerHTML"]`).Length() != 1 || doc.Find(`nav a[hx-target="#transaction-results"]`).Filter(`[hx-swap="outerHTML"]`).Length() != doc.Find(`nav a[hx-target="#transaction-results"]`).Length() {
		t.Fatalf("list controls do not replace the outer results region: %s", w.Body.String())
	}
}

func TestTransactionsHandlerRendersSGTGroupAndDetailAction(t *testing.T) {
	date := time.Date(2026, 1, 2, 16, 0, 0, 0, time.UTC)
	s := &listStoreStub{page: transactions.Page{Total: 3, Page: 1, Items: []transactions.ListItem{
		{ID: "abc", OccurredAt: date.Add(time.Hour), MerchantPayee: "Shop", Category: "Food", Bank: "Bank A", Kind: "credit_card", MaskedSuffix: "1234", Currency: "SGD", Direction: "debit", AmountMinor: 1250},
		{ID: "def", OccurredAt: date, MerchantPayee: "Payee", Direction: "credit", Currency: "EUR", AmountMinor: 100},
		{ID: "ghi", OccurredAt: date.Add(-time.Second)},
	}}}
	w := httptest.NewRecorder()
	TransactionsHandler(s).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/transactions", nil))
	doc := parseHTML(t, w.Body.String())
	groups := doc.Find(".tx-group time")
	rows := doc.Find(".tx-rows")
	if groups.Length() != 2 || groups.Eq(0).AttrOr("datetime", "") != "2026-01-03" || groups.Eq(1).AttrOr("datetime", "") != "2026-01-02" || rows.Eq(0).Find("li").Length() != 2 || rows.Eq(1).Find("li").Length() != 1 {
		t.Fatalf("wrong Singapore date groups: %s", w.Body.String())
	}
	if link := rows.Find("a").First(); link.AttrOr("href", "") != "/transactions/abc" || !strings.Contains(link.Text(), "View transaction") || !strings.Contains(link.Text(), "01:00") {
		t.Fatalf("detail link missing: %s", w.Body.String())
	}
	for _, want := range []string{"Shop", "Food", "Bank A", "Credit card", "•••• 1234", "−$12.50", "+EUR 1.00"} {
		if !strings.Contains(rows.Text(), want) {
			t.Errorf("missing %s: %s", want, rows.Text())
		}
	}
}

func TestTransactionsDrilldownFiltersPersistAcrossPaginationAndDetail(t *testing.T) {
	values := url.Values{
		"month": {"2026-02"}, "currency": {"EUR"}, "bank": {"Bank B"},
		"type": {"cards"}, "direction": {"debit"}, "category": {"uncategorized"},
		"day": {"28"}, "merchant": {"Shop / Café & Co"}, "q": {"offer < 10%"}, "page": {"2"},
	}
	wantFilter := transactions.Filter{Month: "2026-02", Currency: "EUR", Bank: "Bank B", Type: "cards", Direction: "debit", Category: "uncategorized", Day: "28", Merchant: "Shop / Café & Co", Q: "offer < 10%"}
	s := &listStoreStub{page: transactions.Page{Total: 101, Page: 2, Items: []transactions.ListItem{{ID: "abc", MerchantPayee: "Shop / Café & Co"}}}}
	path := "/transactions?" + values.Encode()
	w := httptest.NewRecorder()
	TransactionsHandler(s).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	doc := parseHTML(t, w.Body.String())
	if w.Code != http.StatusOK || s.gotFilter != wantFilter || s.gotPage != 2 {
		t.Fatalf("request: %d filter=%+v page=%d", w.Code, s.gotFilter, s.gotPage)
	}
	form := doc.Find(".tx-filters")
	if form.Find(`input[type=date][name=date]`).AttrOr("value", "") != "2026-02-28" || form.Find(`input[name=day]`).Length() != 0 {
		t.Fatal("exact date must be editable without a conflicting hidden day")
	}
	for key, want := range values {
		if key == "page" || key == "day" {
			continue
		}
		field := form.Find(`[name="` + key + `"]`)
		if field.Is("select") {
			field = field.Find("option[selected]")
		}
		if field.AttrOr("value", "") != want[0] {
			t.Errorf("wrong form value for %s: %q", key, field.AttrOr("value", ""))
		}
	}
	checkLink := func(raw, wantPath string, wantQuery url.Values) {
		t.Helper()
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Path != wantPath || !reflect.DeepEqual(parsed.Query(), wantQuery) {
			t.Errorf("wrong URL: %q, want %s?%s", raw, wantPath, wantQuery.Encode())
		}
	}
	detail := doc.Find(".tx-row").AttrOr("href", "")
	checkLink(detail, "/transactions/abc", url.Values{"return_to": {path}})
	values.Set("page", "3")
	next := doc.Find(".tx-pagination a").FilterFunction(func(_ int, link *goquery.Selection) bool { return link.Text() == "Next" })
	checkLink(next.AttrOr("href", ""), "/transactions", values)
	if next.AttrOr("hx-get", "") != next.AttrOr("href", "") || next.AttrOr("hx-push-url", "") != "true" {
		t.Error("HTMX pagination URL or history handling differed from native navigation")
	}
	values.Del("page")
	values.Del("merchant")
	checkLink(doc.Find(`.tx-filter-pill[aria-label^="Clear merchant filter"]`).AttrOr("href", ""), "/transactions", values)
}

func TestLedgerClearedMonthAndCurrencyCase(t *testing.T) {
	s := &listStoreStub{page: transactions.Page{Page: 1}}
	rec := httptest.NewRecorder()
	TransactionsHandler(s).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/transactions?month=&day=2&currency=sgd", nil))
	if rec.Code != 200 || s.gotFilter != (transactions.Filter{Currency: "SGD"}) {
		t.Fatalf("unexpected scope %+v", s.gotFilter)
	}
}

func TestLedgerExactDate(t *testing.T) {
	s := &listStoreStub{page: transactions.Page{Page: 1}}
	rec := httptest.NewRecorder()
	TransactionsHandler(s).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/transactions?month=2025-12&date=2024-02-09&currency=SGD&bank=A", nil))
	if rec.Code != 200 || s.gotFilter != (transactions.Filter{Month: "2024-02", Day: "9", Bank: "A", Currency: "SGD"}) {
		t.Fatalf("unexpected scope %+v", s.gotFilter)
	}
	doc := parseHTML(t, rec.Body.String())
	if !strings.Contains(doc.Find(".tx-context").Text(), "9 February 2024") || doc.Find(`a[aria-label^="Clear date filter"]`).AttrOr("href", "") != "/transactions?bank=A&currency=SGD&month=2024-02" {
		t.Fatal("date context or clearing link lost scope")
	}
	bad := httptest.NewRecorder()
	TransactionsHandler(s).ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/transactions?date=2025-02-29", nil))
	if bad.Code != http.StatusBadRequest {
		t.Fatal("invalid date must not widen the filter")
	}
}
