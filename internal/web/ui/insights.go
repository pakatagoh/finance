package ui

import (
	"fmt"
	"sort"
	"strconv"
	"unicode/utf8"
)

const (
	flowFragment   = "#outgoing-methods"
	rankFragment   = "#merchant-ranking"
	ticketFragment = "#merchant-ticket"
)

type insightChoice struct {
	Label  string
	URL    string
	Active bool
}

type flowMetric struct {
	Label  string
	Amount int64
	URL    string
	Class  string
}

type flowMethod struct {
	Kind, Label, Class, URL string
	Count                   int
	Total                   int64
	Selected                bool
	Share                   string
	Path, Y, Height         string
	Gradient                string
}

type flowView struct {
	Metrics    []flowMetric
	Modes      []insightChoice
	Methods    []flowMethod
	DebitCount int
	ByCount    bool
	Selected   *flowMethod
	ListURL    string
}

type flowKind struct {
	Kind, Class string
}

// Match payment method order for ties, irrespective of transaction fetch order.
var flowKinds = []flowKind{
	{"credit_card", "ins-rib0"},
	{"debit_card", "ins-rib1"},
	{"paynow", "ins-rib2"},
	{"funds_transfer", "ins-rib3"},
	{"incoming_transfer", "ins-rib3"},
	{"reversal", "ins-rib3"},
}

func makeFlow(d Dashboard) flowView {
	f := flowView{ByCount: d.Param("mode") == "count", ListURL: d.List("direction", "debit")}
	f.Modes = []insightChoice{
		{"Amount", d.URL("mode", "") + flowFragment, !f.ByCount},
		{"Count", d.URL("mode", "count") + flowFragment, f.ByCount},
	}
	groups := make(map[string]*flowMethod)
	var incoming, outgoing int64
	for _, e := range d.Current {
		switch e.Direction {
		case "credit":
			incoming += e.Amount
		case "debit":
			outgoing += e.Amount
			f.DebitCount++
			if groups[e.Kind] == nil {
				groups[e.Kind] = &flowMethod{Kind: e.Kind, Label: transactionKind(e.Kind), Class: "ins-rib3"}
			}
			groups[e.Kind].Total += e.Amount
			groups[e.Kind].Count++
		}
	}
	f.Metrics = []flowMetric{
		{"Incoming", incoming, d.List("direction", "credit"), "ins-incoming"},
		{"Outgoing", outgoing, f.ListURL, "ins-outgoing"},
		{"Net flow", incoming - outgoing, d.List(), "ins-net"},
	}

	for _, kind := range flowKinds {
		if m := groups[kind.Kind]; m != nil {
			m.Class = kind.Class
			f.Methods = append(f.Methods, *m)
			delete(groups, kind.Kind)
		}
	}
	// Current kinds are enumerated above; keep any newly added methods visible.
	others := make([]string, 0, len(groups))
	for kind := range groups {
		others = append(others, kind)
	}
	sort.Strings(others)
	for _, kind := range others {
		f.Methods = append(f.Methods, *groups[kind])
	}
	sort.SliceStable(f.Methods, func(i, j int) bool {
		a, b := f.Methods[i], f.Methods[j]
		if f.ByCount && a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Total > b.Total
	})

	if len(f.Methods) == 0 {
		return f
	}
	step, start := 280/float64(len(f.Methods)), 44.0
	for i := range f.Methods {
		m := &f.Methods[i]
		key := m.Kind
		if m.Kind == d.Param("channel") && m.Kind != "" {
			m.Selected = true
			f.Selected = m
			f.ListURL = d.List("direction", "debit", "type", m.Kind)
			key = ""
		}
		m.URL = d.URL("channel", key) + flowFragment
		part, whole := m.Total, outgoing
		if f.ByCount {
			part, whole = int64(m.Count), int64(f.DebitCount)
		}
		m.Share = reportPercent(part, whole)
		var p float64
		if whole > 0 {
			p = float64(part) / float64(whole)
		}
		// A zero-valued debit remains selectable even without width at its origin.
		end := start + 192*p
		h := step * p * .82
		y := step*(float64(i)+.5) - h/2
		m.Path = fmt.Sprintf("M10 %.3f C150 %.3f 150 %.3f 296 %.3f V%.3f C150 %.3f 150 %.3f 10 %.3f Z", start, start, y, y, y+h, y+h, end, end)
		m.Y = fmt.Sprintf("%.3f", y)
		m.Height = fmt.Sprintf("%.3f", max(h, 1))
		m.Gradient = "insight-ribbon-" + strconv.Itoa(i)
		start = end
	}
	return f
}

func flowMetricValue(m flowMetric, currency string) string {
	prefix := ""
	if m.Class == "ins-net" && m.Amount > 0 {
		prefix = "+"
	}
	return prefix + Money(m.Amount, currency)
}

func insightEntries(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return strconv.Itoa(count) + " " + many
}

type merchantRank struct {
	Name  string
	Count int
	Total int64
	Days  []int
}

func (m merchantRank) average() int64 {
	if m.Count == 0 {
		return 0
	}
	// Round to the nearest minor unit without converting money to a float.
	n := int64(m.Count)
	q, r := m.Total/n, m.Total%n
	if r >= n-r {
		q++
	}
	return q
}

func (m merchantRank) initial() string {
	r, _ := utf8.DecodeRuneInString(m.Name)
	return string(r)
}

func (m merchantRank) activeDays() int {
	var n int
	for _, count := range m.Days {
		if count > 0 {
			n++
		}
	}
	return n
}

type merchantView struct {
	Sorts    []insightChoice
	Ranks    []*merchantRank
	Selected int
}

func makeMerchants(d Dashboard) merchantView {
	byValue := d.Param("sort") == "value"
	v := merchantView{Sorts: []insightChoice{
		{"Count", d.URL("sort", "", "shop", "") + rankFragment, !byValue},
		{"Value", d.URL("sort", "value", "shop", "") + rankFragment, byValue},
	}}
	n := max(0, min(d.Days, 31))
	byName := make(map[string]*merchantRank)
	var charges []*merchantRank
	for _, e := range d.Current {
		if !e.Card() || e.Merchant == "" || e.Merchant == "—" {
			continue
		}
		m := byName[e.Merchant]
		if m == nil {
			m = &merchantRank{Name: e.Merchant, Days: make([]int, n)}
			byName[e.Merchant] = m
			charges = append(charges, m)
		}
		m.Count++
		m.Total += e.Amount
		if day := e.At.Day(); day <= n {
			m.Days[day-1]++
		}
	}
	for _, m := range charges {
		if m.Count > 1 {
			v.Ranks = append(v.Ranks, m)
		}
	}
	sort.SliceStable(v.Ranks, func(i, j int) bool {
		a, b := v.Ranks[i], v.Ranks[j]
		if !byValue && a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Total > b.Total
	})
	if rank, err := strconv.Atoi(d.Param("shop")); err == nil && rank > 0 && rank <= len(v.Ranks) {
		v.Selected = rank - 1
	}
	return v
}

func merchantStampTitle(d Dashboard, offset, count int) string {
	return d.Month.AddDate(0, 0, offset).Format("Mon, 2 Jan") + " · " + insightEntries(count, "charge", "charges")
}

func merchantSparkHeight(count int) int {
	switch count {
	case 0:
		return 2
	case 1:
		return 13
	case 2:
		return 20
	case 3:
		return 27
	default:
		return 29
	}
}
