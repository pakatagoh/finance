package ui

import (
	"context"
	"math"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/a-h/templ"
	"github.com/pakatagoh/finance/internal/dashboard"
)

func insightDashboard(path string) Dashboard {
	return Dashboard{
		Path: path, Currency: "EUR", Bank: "test-bank",
		Month: time.Date(2026, time.February, 1, 0, 0, 0, 0, dashboard.Singapore),
		Days:  10, Params: make(url.Values),
	}
}

func insightEntry(d Dashboard, kind, direction, name string, amount int64, day int) dashboard.Entry {
	return dashboard.Entry{Kind: kind, Direction: direction, Merchant: name, Amount: amount, At: d.Month.AddDate(0, 0, day-1)}
}

func insightDocument(t *testing.T, c templ.Component) *goquery.Document {
	t.Helper()
	var html strings.Builder
	if err := c.Render(context.Background(), &html); err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html.String()))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Find("[style], script, style").Length() != 0 || strings.Contains(doc.Text(), "Recent transactions") {
		t.Fatal("insights added an inline style, script, or recent transactions feed")
	}
	return doc
}

func insightLink(t *testing.T, selection *goquery.Selection, path, fragment string, params map[string]string) {
	t.Helper()
	href, ok := selection.Attr("href")
	if !ok {
		t.Fatal("missing link")
	}
	u, err := url.Parse(href)
	if err != nil || u.Path != path || u.Fragment != fragment || u.Host != "" || u.Scheme != "" {
		t.Fatalf("unexpected link: %s (%v)", href, err)
	}
	want := url.Values{"month": {"2026-02"}, "currency": {"EUR"}, "bank": {"test-bank"}}
	for name, v := range params {
		want.Set(name, v)
	}
	if !reflect.DeepEqual(u.Query(), want) {
		t.Errorf("link query: got %v, want %v", u.Query(), want)
	}
}

func TestFlowAmountAndCountUseOnlyDebitsForRibbons(t *testing.T) {
	d := insightDashboard("/flow")
	d.Current = []dashboard.Entry{
		insightEntry(d, "credit_card", "credit", "Refund", 201, 10),
		insightEntry(d, "credit_card", "debit", "Corner shop", 600, 9),
		insightEntry(d, "paynow", "debit", "Payment", 110, 8),
		insightEntry(d, "paynow", "debit", "Payment", 90, 7),
		insightEntry(d, "funds_transfer", "debit", "Transfer", 200, 6),
		insightEntry(d, "incoming_transfer", "credit", "Transfer", 1000, 5),
	}
	d.Previous = []dashboard.Entry{insightEntry(d, "paynow", "debit", "Prior period", 98765, 1)}

	f := makeFlow(d)
	if f.Metrics[0].Amount != 1201 || f.Metrics[1].Amount != 1000 || f.Metrics[2].Amount != 201 {
		t.Fatal("wrong incoming, outgoing or net amount")
	}
	if f.ByCount || f.DebitCount != 4 || len(f.Methods) != 3 || f.Methods[0].Kind != "credit_card" || f.Methods[0].Share != "60%" {
		t.Fatal("wrong amount grouping or order")
	}
	doc := insightDocument(t, Flow(d))
	if doc.Find(".ins-net b").Text() != "+EUR 2.01" || doc.Find(".ins-flow-total").Text() != "4 debits" {
		t.Fatal("wrong net or debit summary")
	}
	insightLink(t, doc.Find(".ins-incoming"), "/transactions", "", map[string]string{"direction": "credit"})
	insightLink(t, doc.Find(".ins-outgoing"), "/transactions", "", map[string]string{"direction": "debit"})
	insightLink(t, doc.Find(".ins-net"), "/transactions", "", nil)
	insightLink(t, doc.Find(".ins-flow-end .g-link"), "/transactions", "", map[string]string{"direction": "debit"})
	insightLink(t, doc.Find(".g-switch a").Last(), "/flow", "outgoing-methods", map[string]string{"mode": "count"})

	d.Params.Set("mode", "count")
	d.Params.Set("channel", "paynow")
	f = makeFlow(d)
	if !f.ByCount || f.Selected == nil || f.Methods[0].Kind != "paynow" || f.Methods[0].Share != "50%" {
		t.Fatal("wrong count grouping, order or selection")
	}
	doc = insightDocument(t, Flow(d))
	if dimmed, gradients := doc.Find(".ins-flow-art .ins-flow-dim").Length(), doc.Find(`.ins-flow-art [id^="insight-ribbon-"]`).Length(); dimmed != 2 || gradients != 3 {
		t.Fatalf("wrong ribbon selection or geometry: %d dimmed ribbons, %d gradients", dimmed, gradients)
	}
	if doc.Find(".ins-flow-end small").Text() != "PayNow · 2 entries" || doc.Find(".ins-flow-selected .ins-flow-method-meta b").Text() != "2" {
		t.Fatal("wrong selected method summary")
	}
	insightLink(t, doc.Find(".ins-flow-end .g-link"), "/transactions", "", map[string]string{"direction": "debit", "type": "paynow"})
	insightLink(t, doc.Find(".ins-flow-selected"), "/flow", "outgoing-methods", map[string]string{"mode": "count"})
	insightLink(t, doc.Find(".ins-flow-art a").First(), "/flow", "outgoing-methods", map[string]string{"mode": "count"})
}

func TestFlowEmptySingleAndZeroAmount(t *testing.T) {
	d := insightDashboard("/flow")
	d.Params.Set("channel", "credit_card")
	if doc := insightDocument(t, Flow(d)); doc.Find(".ins-flow-art").Length() != 0 || !strings.Contains(doc.Text(), "No debits in this period") {
		t.Fatal("empty flow should not render ribbons")
	}
	d.Current = []dashboard.Entry{insightEntry(d, "funds_transfer", "debit", "Payment", 125, 1)}
	f := makeFlow(d)
	if f.Selected != nil || f.Methods[0].Share != "100%" || flowMetricValue(f.Metrics[2], "EUR") != "−EUR 1.25" {
		t.Fatal("single flow or stale channel incorrect")
	}
	d.Current[0].Amount = 0
	f = makeFlow(d)
	m := f.Methods[0]
	if m.Share != "0%" || strings.Contains(m.Path, "NaN") || strings.Contains(m.Path, "Inf") {
		t.Fatal("zero amount generated an invalid ribbon")
	}
}

func TestMerchantRankingSeparatesSortSelectionAndHistory(t *testing.T) {
	d := insightDashboard("/merchants")
	name := "市場 & <Market>/West"
	d.Current = []dashboard.Entry{
		insightEntry(d, "credit_card", "debit", "Three", 180, 10),
		insightEntry(d, "debit_card", "debit", "Three", 150, 10),
		insightEntry(d, "credit_card", "debit", name, 502, 9),
		insightEntry(d, "credit_card", "credit", name, 13000, 8),
		insightEntry(d, "credit_card", "debit", "Only once", 5000, 7),
		insightEntry(d, "paynow", "debit", "Only once", 5000, 6),
		insightEntry(d, "credit_card", "debit", "Three", 160, 4),
		insightEntry(d, "debit_card", "debit", name, 499, 4),
		insightEntry(d, "credit_card", "debit", "—", 1000, 3),
		insightEntry(d, "credit_card", "debit", "—", 1000, 2),
	}
	v := makeMerchants(d)
	if v.Selected != 0 || len(v.Ranks) != 2 || v.Ranks[0].Name != "Three" || v.Ranks[0].Count != 3 || v.Ranks[0].Days[9] != 2 {
		t.Fatal("count ranking should group only repeat debit card charges by exact merchant")
	}
	d.Params.Set("shop", "2")
	doc := insightDocument(t, Merchants(d))
	if doc.Find("#merchant-ticket-title").Text() != name || doc.Find(".ins-ticket-no").Text() != "No. 02 / 2 regulars" || doc.Find(".ins-ticket-stamp").Text() != "市" {
		t.Fatal("wrong selected merchant or escaped ticket")
	}
	if doc.Find(".ins-ticket-totals strong").Text() != "EUR 10.01" || doc.Find(".ins-ticket-totals small").Text() != "· EUR 5.01 avg." {
		t.Fatal("wrong total or rounded average")
	}
	if doc.Find(".ins-stamp-filled").Length() != 2 || doc.Find(".ins-stamp-grid span").Length() != 10 || doc.Find(".ins-spark rect").Length() != 20 {
		t.Fatal("wrong ticket activity or displayed daily bars")
	}
	if title, _ := doc.Find(".ins-stamp-filled").First().Attr("title"); title != "Wed, 4 Feb · 1 charge" {
		t.Fatalf("wrong date and count for ticket stamp: %q", title)
	}
	insightLink(t, doc.Find(".ins-ticket-cta"), "/transactions", "", map[string]string{"type": "cards", "direction": "debit", "merchant": name})
	insightLink(t, doc.Find(".ins-rank-chosen"), "/merchants", "merchant-ticket", map[string]string{"shop": "2"})
	insightLink(t, doc.Find(".g-switch a").Last(), "/merchants", "merchant-ranking", map[string]string{"sort": "value"})

	d.Params.Set("sort", "value")
	d.Params.Set("shop", "999")
	v = makeMerchants(d)
	if v.Selected != 0 || v.Ranks[0].Name != name || v.Ranks[0].Total != 1001 || !v.Sorts[1].Active {
		t.Fatal("value ranking should use amount and fall back to first merchant for stale selection")
	}
	if average := (merchantRank{Total: math.MaxInt64, Count: 2}).average(); average != math.MaxInt64/2+1 {
		t.Fatal("large average lost precision")
	}
}

func TestMerchantsNoRepeat(t *testing.T) {
	d := insightDashboard("/merchants")
	d.Current = []dashboard.Entry{insightEntry(d, "credit_card", "debit", strings.Repeat("Long name ", 30), 222, 1)}
	if doc := insightDocument(t, Merchants(d)); doc.Find(".ins-ticket,.ins-rank").Length() != 0 || !strings.Contains(doc.Text(), "No repeat card merchants") {
		t.Fatal("single charge should be shown as no repeat merchants")
	}
	d.Current = append(d.Current, d.Current[0])
	if doc := insightDocument(t, Merchants(d)); doc.Find(".ins-rank").Length() != 1 || doc.Find(".ins-ticket-name").Text() != d.Current[0].Merchant {
		t.Fatal("one repeat merchant should keep its full name and be selected")
	}
}
