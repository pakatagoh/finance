package web

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pakatagoh/finance/internal/dashboard"
)

type reportRepo struct{ err error }

func (r reportRepo) Entries(_ context.Context, start, end time.Time) ([]dashboard.Entry, error) {
	if r.err != nil {
		return nil, r.err
	}
	rows := []dashboard.Entry{}
	for i, kind := range []string{"funds_transfer", "credit_card", "debit_card", "paynow"} {
		rows = append(rows, dashboard.Entry{ID: kind, Kind: kind, Direction: "debit", Merchant: "Corner shop", Bank: "A & B", Currency: "SGD", Amount: 1000, At: start.AddDate(0, 1, 8-i)})
	}
	return rows, nil
}

func TestDashboardPages(t *testing.T) {
	h := UIHandler("", DashboardHandler(reportRepo{}, slog.Default()))
	for _, tc := range []struct{ path, title, unique string }{{"/", "Spending overview", "#ov-trend"}, {"/flow", "Money flow", "#outgoing-methods"}, {"/merchants", "Repeat merchants", "#merchant-ranking"}} {
		t.Run(tc.title, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path+"?month=2024-02&bank=A+%26+B", nil))
			doc := parseHTML(t, rec.Body.String())
			if rec.Code != 200 || doc.Find("h1").Text() != tc.title || doc.Find(tc.unique).Length() != 1 || doc.Find("#ov-trend, #outgoing-methods, #merchant-ranking").Length() != 1 {
				t.Fatalf("wrong dashboard: %d %s", rec.Code, doc.Find("h1").Text())
			}
			if doc.Find("[style],script:not([nonce])").Length() != 0 || rec.Header().Get("Content-Security-Policy") == "" {
				t.Fatal("missing CSP compliance")
			}
			for _, n := range doc.Find(".g-nav a").Nodes {
				u, err := url.Parse(doc.FindNodes(n).AttrOr("href", ""))
				if err != nil || u.Query().Get("bank") != "A & B" || u.Query().Get("month") != "2024-02" || u.Query().Get("currency") != "SGD" {
					t.Fatalf("navigation lost scope: %v %v", u, err)
				}
			}
			if tc.path == "/" {
				if doc.Find(".ov-entry").Length() != 3 || doc.Find("#ov-trend .ov-big").Text() != "$40.00" || doc.Find("#ov-calendar-heading").Length() != 1 {
					t.Fatal("expected outgoing totals, three recent entries and calendar")
				}
			} else if doc.Find("#ov-recent-heading").Length() != 0 {
				t.Fatal("duplicate transaction feed")
			}
		})
	}
}
func TestDashboardFailure(t *testing.T) {
	var logs bytes.Buffer
	h := DashboardHandler(reportRepo{errors.New("privatedata")}, slog.New(slog.NewTextHandler(&logs, nil)))
	for uri, status := range map[string]int{"/?month=invalid": 400, "/flow": 500} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, uri, nil))
		if w.Code != status || !strings.Contains(w.Body.String(), `role="alert"`) || strings.Contains(w.Body.String()+logs.String(), "privatedata") {
			t.Fatalf("bad response or leaked error: %s, %d", uri, w.Code)
		}
	}
}
