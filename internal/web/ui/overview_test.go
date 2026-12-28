package ui

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/pakatagoh/finance/internal/dashboard"
)

func ovTestDashboard(days int) Dashboard {
	return Dashboard{
		Month: time.Date(2025, time.March, 1, 0, 0, 0, 0, dashboard.Singapore),
		Days:  days, Bank: "Sample Bank", Currency: "SGD", Path: "/",
	}
}

func ovTestRow(month time.Time, day int, id, kind, dir, slug string, amount int64) dashboard.Entry {
	name := slug
	if name == "" {
		name = "Uncategorised"
	}
	return dashboard.Entry{
		At: month.AddDate(0, 0, day-1).Add(12 * time.Hour), ID: id, Kind: kind,
		Direction: dir, Merchant: id, Bank: "Sample Bank", Currency: "SGD",
		Slug: slug, Category: name, Amount: amount,
	}
}

func TestOverviewModelUsesAllDebitsForCharts(t *testing.T) {
	d := ovTestDashboard(30)
	prior := d.Month.AddDate(0, -1, 0)
	d.Current = []dashboard.Entry{
		ovTestRow(d.Month, 30, "in", "incoming_transfer", "credit", "", 40000),
		ovTestRow(d.Month, 29, "pay", "paynow", "debit", "", 6000),
		ovTestRow(d.Month, 29, "late-card", "credit_card", "debit", "dining", 300),
		ovTestRow(d.Month, 2, "refund", "credit_card", "credit", "dining", 50000),
		ovTestRow(d.Month, 2, "untagged", "debit_card", "debit", "", 250),
		ovTestRow(d.Month, 1, "early-card", "credit_card", "debit", "dining", 100),
	}
	d.Previous = []dashboard.Entry{
		ovTestRow(prior, 28, "prev-card", "debit_card", "debit", "dining", 500),
		ovTestRow(prior, 27, "prev-pay", "paynow", "debit", "dining", 1000),
	}
	m := ovModel(d)
	if m.Total != 6650 || m.Count != 4 || m.Uncategorised.Total != 6250 || len(m.Categories) != 1 || m.Categories[0].Total != 400 {
		t.Fatalf("wrong outgoing totals or categories: total=%d count=%d categorised=%v uncategorised=%v", m.Total, m.Count, m.Categories, m.Uncategorised)
	}
	if m.Elapsed != 30 || len(m.Days) != 31 || m.Offset != 5 || m.Peak != 29 {
		t.Fatalf("wrong calendar: elapsed=%d length=%d offset=%d peak=%d", m.Elapsed, len(m.Days), m.Offset, m.Peak)
	}
	if m.Week[5] != 6400 || m.Week[6] != 250 || m.WeekMax != 6400 {
		t.Fatalf("wrong weekday totals: %v (max %d)", m.Week, m.WeekMax)
	}
	if len(m.Recent) != 3 || m.Recent[0].ID != "in" || m.Recent[1].ID != "pay" || m.Recent[2].ID != "late-card" {
		t.Fatalf("wrong recent entries: %v", m.Recent)
	}
	trend := m.Trend
	if trend.Daily || trend.PriorThrough != 28 || trend.TotalPrior != 1500 || !trend.Points[27].HasBefore || trend.Points[28].HasBefore || trend.Points[28].Now != 6650 {
		t.Fatalf("wrong cumulative trend: prior=%d through=%d, points 28–29: %v", trend.TotalPrior, trend.PriorThrough, trend.Points[27:29])
	}
	if got := ovDelta(m.Total, trend.TotalPrior); got != "↗ 343% higher" {
		t.Fatalf("delta = %q", got)
	}
	d.Params = url.Values{"plot": {"daily"}}
	m = ovModel(d)
	if !m.Trend.Daily || m.Trend.Points[28].Now != 6300 || m.Trend.Points[27].Before != 500 || len(m.Days[1].Rows) != 1 {
		t.Fatalf("wrong daily trend: points 28–29=%v", m.Trend.Points[27:29])
	}
}

func ovTestRender(t *testing.T, d Dashboard) *goquery.Document {
	t.Helper()
	var b strings.Builder
	if err := Overview(d).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Find("[style], style, script, [onclick]").Length() != 0 {
		t.Fatal("overview must work without inline styles or scripts")
	}
	return doc
}

func ovTestHref(t *testing.T, selected *goquery.Selection) *url.URL {
	t.Helper()
	href, ok := selected.Attr("href")
	if !ok {
		t.Fatal("missing href")
	}
	u, err := url.Parse(href)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestOverviewRenderInteractionsAndExactValues(t *testing.T) {
	d := ovTestDashboard(3)
	d.Currency = "EUR"
	d.Params = url.Values{"plot": {"daily"}}
	d.Current = []dashboard.Entry{
		ovTestRow(d.Month, 3, "incoming", "incoming_transfer", "credit", "", 40000),
		ovTestRow(d.Month, 3, "payment", "paynow", "debit", "", 6500),
		ovTestRow(d.Month, 2, "first-card", "credit_card", "debit", "largest", 6000),
		ovTestRow(d.Month, 2, "card-two", "credit_card", "debit", "second", 5000),
		ovTestRow(d.Month, 2, "card-three", "credit_card", "debit", "third", 4000),
		ovTestRow(d.Month, 2, "card-four", "credit_card", "debit", "fourth", 3000),
		ovTestRow(d.Month, 2, "card-five", "debit_card", "debit", "fifth", 2000),
		ovTestRow(d.Month, 1, "for-review", "debit_card", "debit", "", 100),
	}
	d.Current[2].Merchant = "Long display name <strong>is just text</strong>"
	doc := ovTestRender(t, d)

	toggle := ovTestHref(t, doc.Find(".ov-plot-switch a").First())
	if toggle.Query().Has("plot") || toggle.Query().Has("day") || toggle.Fragment != "ov-trend" {
		t.Fatalf("total toggle = %s", toggle)
	}
	if doc.Find(".ov-plot-switch .active").Text() != "Daily" || doc.Find(".ov-plot .ov-now-bar").Length() != 3 || !strings.Contains(doc.Find(".ov-data").Text(), "EUR 200.00") {
		t.Fatal("daily chart or its accessible data table has the wrong values")
	}
	flow := ovTestHref(t, doc.Find(".ov-flow"))
	if flow.Path != "/flow" || flow.Query().Get("bank") != d.Bank || flow.Query().Get("currency") != d.Currency || flow.Query().Has("plot") || flow.Query().Has("day") {
		t.Fatalf("flow link = %s", flow)
	}

	other := doc.Find(".ov-more .ov-other-items a")
	u := ovTestHref(t, other)
	if other.Length() != 1 || u.Query().Get("category") != "fifth" || u.Query().Get("direction") != "debit" || u.Query().Has("type") {
		t.Fatalf("other categories must link to actual category filters, got %s", u)
	}
	review := ovTestHref(t, doc.Find(".ov-review"))
	if review.Query().Get("category") != "uncategorized" || review.Query().Get("direction") != "debit" || review.Query().Has("type") {
		t.Fatalf("review link = %s", review)
	}

	all := ovTestHref(t, doc.Find(".ov-recent .g-link"))
	if all.Path != "/transactions" || all.Query().Get("month") != "2025-03" || all.Query().Get("currency") != "EUR" || all.Query().Has("type") || all.Query().Has("day") {
		t.Fatalf("recent See all = %s", all)
	}
	entries := doc.Find(".ov-feed .ov-entry")
	if entries.Length() != 3 || ovTestHref(t, entries.First()).Path != "/transactions/incoming" || !strings.Contains(entries.First().Text(), "+EUR 400.00") || !strings.Contains(entries.Eq(1).Text(), "PayNow") {
		t.Fatal("recent must include the newest transfers and card charges with signed values")
	}
	entry := entries.Last().Find(".ov-entry-name")
	if entry.Find("strong").Length() != 0 || entry.Text() != d.Current[2].Merchant {
		t.Fatal("merchant name must render as text")
	}

	day := doc.Find("#ov-day-2")
	label, _ := day.Attr("aria-label")
	drill := ovTestHref(t, day)
	if !strings.Contains(label, "EUR 200.00") || drill.Path != "/transactions" || drill.RawQuery != "bank=Sample+Bank&currency=EUR&day=2&month=2025-03" {
		t.Fatalf("calendar drilldown = %s (%s)", drill, label)
	}
	if doc.Find(".ov-unavailable").Length() != 28 || doc.Find(".ov-unavailable[href]").Length() != 0 {
		t.Fatal("future dates must not be selectable")
	}
	more := ovTestHref(t, doc.Find(".ov-receipt-body .g-link"))
	if doc.Find(".ov-receipt-row").Length() != 4 || more.Query().Get("direction") != "debit" || more.Query().Has("type") || more.Query().Get("day") != "2" {
		t.Fatalf("selected-day receipt link = %s", more)
	}
	if doc.Find(".ov-weekday").Length() != 7 || !strings.Contains(doc.Find(".ov-weekday").Last().Text(), "Sun · EUR 200.00") {
		t.Fatal("weekday chart must expose its exact values")
	}
}

func TestOverviewEmptyAndSingleDay(t *testing.T) {
	d := ovTestDashboard(1)
	doc := ovTestRender(t, d)
	if doc.Find(".ov-review, .ov-peak, .ov-week-peak, .ov-entry").Length() != 0 || doc.Find(".ov-plot-hit").Length() != 1 || doc.Find(".ov-receipt").Length() != 0 {
		t.Fatal("empty day should have no peak receipt and no peak or review links")
	}
	d.Current = []dashboard.Entry{ovTestRow(d.Month, 1, "tiny", "debit_card", "debit", "small", 1)}
	doc = ovTestRender(t, d)
	if doc.Find(".ov-ticks span").Length() != 1 || !strings.Contains(doc.Find(".ov-axis").Text(), "$0.01") || !strings.Contains(doc.Find("#ov-day-1").AttrOr("aria-label", ""), "$0.01") {
		t.Fatal("a one-cent charge must produce readable ticks and an exact selected day value")
	}
}
