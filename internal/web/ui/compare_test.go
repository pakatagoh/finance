package ui

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/pakatagoh/finance/internal/dashboard"
)

func comparisonData() Dashboard {
	d := ovTestDashboard(3)
	d.Bank = ""
	row := func(day int, bank, kind, suffix string, amount int64) dashboard.Entry {
		e := ovTestRow(d.Month, day, "sample", kind, "debit", "", amount)
		e.Bank, e.CardSuffix = bank, suffix
		return e
	}
	d.Current = []dashboard.Entry{
		row(3, "A", "credit_card", "0123", 201), row(3, "A", "debit_card", "0123", 100),
		row(2, "B", "credit_card", "0123", 440), row(2, "B", "paynow", "", 380),
		row(2, "A", "paynow", "", 200), row(2, "A", "funds_transfer", "", 4000),
		row(1, "A", "credit_card", "0123", 350), row(1, "A", "credit_card", "1111", 359),
		row(1, "B", "credit_card", "", 99), row(1, "A", "credit_card", "0123", 50),
	}
	d.Current[9].Direction = "credit"
	d.Previous = []dashboard.Entry{ovTestRow(d.Month.AddDate(0, -1, 0), 1, "prior", "paynow", "debit", "", 60000)}
	return d
}

func TestComparisonSourcesAndScale(t *testing.T) {
	d := comparisonData()
	m := ovModel(d)
	if m.Total != 6129 || m.Trend.TotalPrior != 60000 || len(m.Trend.Lines) != 2 || m.Trend.SelectedTotal != m.Total || len(m.Trend.Groups) != 2 {
		t.Fatalf("wrong default or bank groups: %d %+v", m.Total, m.Trend)
	}
	a, b := m.Trend.Groups[0], m.Trend.Groups[1]
	if a.Whole.Total != 5210 || b.Whole.Total != 919 || len(a.Methods) != 5 || len(b.Methods) != 3 {
		t.Fatal("bank grouping merged cards or methods")
	}
	if !strings.Contains(b.Methods[0].Name(), "unavailable") || b.Methods[0].Total != 99 {
		t.Fatal("missing suffix was assigned to a known card")
	}
	card := ovSource{"A", "credit_card", "0123"}
	paynow := ovSource{"B", "paynow", ""}
	d.Params = url.Values{"line": {paynow.ID(), card.ID()}}
	selected := ovModel(d)
	trend := selected.Trend
	if len(trend.Lines) != 2 || trend.SelectedTotal != 931 || trend.MaxLineValue != 551 || trend.Axis[0] != ovAxisTop(551) {
		t.Fatalf("selected totals/scale: %+v", trend)
	}
	if !slices.Equal(trend.Lines[0].Values, []int64{350, 350, 551}) || !slices.Equal(trend.Lines[1].Values, []int64{0, 380, 380}) {
		t.Fatal("cumulative lines incorrect")
	}
	if selected.Total != m.Total || selected.Peak != m.Peak || selected.Uncategorised.Total != m.Total {
		t.Fatal("chart selection changed the rest of overview")
	}
	d.Params.Set("plot", "daily")
	trend = ovModel(d).Trend
	if !slices.Equal(trend.Lines[0].Values, []int64{350, 0, 201}) || !slices.Equal(trend.Lines[1].Values, []int64{0, 380, 0}) || trend.MaxLineValue != 380 {
		t.Fatal("daily values or scale incorrect")
	}
}

func TestComparisonDoesNotDoubleCount(t *testing.T) {
	d := comparisonData()
	a := ovSource{Bank: "A"}
	b := ovSource{Bank: "B"}
	d.Params = url.Values{"line": {a.ID(), a.ID(), ovSource{"A", "funds_transfer", ""}.ID(), b.ID()}}
	m := ovModel(d)
	if len(m.Trend.Lines) != 2 || m.Trend.SelectedTotal != m.Total {
		t.Fatal("a whole bank must supersede its component methods")
	}
	d.Params = url.Values{"line": {ovCombined}}
	if len(ovModel(d).Trend.Lines) != 0 {
		t.Fatal("combined option should not draw separate lines")
	}
	for _, method := range m.Trend.Groups[0].Methods {
		d.Params.Add("line", method.ID())
	}
	if got := len(ovModel(d).Trend.Lines); got != ovMaxLines {
		t.Fatalf("%d lines after limit", got)
	}
}

func TestComparisonControlsAndDrilldowns(t *testing.T) {
	d := comparisonData()
	ids := []string{ovSource{"A", "credit_card", "0123"}.ID(), ovSource{"A", "funds_transfer", ""}.ID()}
	d.Params = url.Values{"line": ids}
	doc := ovTestRender(t, d)
	if doc.Find("#ov-lines fieldset").Length() != 2 || doc.Find("#ov-lines input[checked]").Length() != 2 || doc.Find(".ov-plot .ov-series").Length() != 2 || doc.Find(".ov-prior-line,.ov-now-line").Length() != 0 {
		t.Fatal("comparison plot or picker is incorrect")
	}
	if !strings.Contains(doc.Find(".ov-lines-key").Text(), "A · Credit card ••0123") || !strings.Contains(doc.Find(".ov-data").Text(), "$40.00") || doc.Find(".ov-data th[scope=col]").Length() != 3 {
		t.Fatal("missing exact per-line data")
	}
	toggle := ovTestHref(t, doc.Find(".ov-plot-switch a").Last())
	if !slices.Equal(toggle.Query()["line"], ids) || toggle.Query().Get("plot") != "daily" {
		t.Fatalf("lost line selection: %s", toggle)
	}
	if got := ovTestHref(t, doc.Find(".ov-reset")).Query().Get("line"); got != ovCombined {
		t.Fatalf("combined reset = %s", got)
	}
	for _, raw := range []string{d.BankURL("B"), ovTestHref(t, doc.Find("#ov-day-1")).String(), ovTestHref(t, doc.Find(".ov-flow")).String()} {
		if strings.Contains(raw, "line=") {
			t.Fatalf("selection leaked into %s", raw)
		}
	}
}
