package ui

import (
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pakatagoh/finance/internal/dashboard"
)

const ovCategoryLimit = 4

var ovWeekdays = [...]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

type ovDay struct {
	Date  time.Time
	Total int64
	Rows  []dashboard.Entry
}

type ovCategory struct {
	Name, Slug string
	Total      int64
	Count      int
	Color      string
}

type ovOverview struct {
	Days                            []ovDay // Entire month, including disabled future days.
	Elapsed, Offset, Selected, Peak int
	Total                           int64
	Count                           int
	Week                            [7]int64
	WeekMax                         int64
	Categories                      []ovCategory
	Uncategorised                   ovCategory
	Recent                          []dashboard.Entry
	Trend                           ovTrend
}

func ovMonthLast(month time.Time) int {
	return month.AddDate(0, 1, -1).Day()
}

func ovWeekIndex(t time.Time) int {
	return (int(t.Weekday()) + 6) % 7
}

func ovModel(d Dashboard) ovOverview {
	m := ovOverview{
		Elapsed: min(max(d.Days, 0), ovMonthLast(d.Month)),
		Offset:  ovWeekIndex(d.Month),
		Recent:  d.Current[:min(len(d.Current), 3)],
	}
	m.Days = make([]ovDay, ovMonthLast(d.Month))
	for i := range m.Days {
		m.Days[i].Date = d.Month.AddDate(0, 0, i)
	}
	groups := make(map[string]ovCategory)
	for _, r := range d.Current {
		at := r.At.In(d.Month.Location())
		if !r.Card() || at.Before(d.Month) || at.Day() > m.Elapsed || !at.Before(d.Month.AddDate(0, 1, 0)) {
			continue
		}
		day := &m.Days[at.Day()-1]
		day.Total += r.Amount
		day.Rows = append(day.Rows, r)
		m.Total += r.Amount
		m.Count++
		g := groups[r.Slug]
		if g.Count == 0 {
			g.Name, g.Slug = r.Category, r.Slug
		}
		g.Total += r.Amount
		g.Count++
		groups[r.Slug] = g
	}
	for i, day := range m.Days[:m.Elapsed] {
		if day.Total > 0 && (m.Peak == 0 || day.Total > m.Days[m.Peak-1].Total) {
			m.Peak = i + 1
		}
		w := ovWeekIndex(day.Date)
		m.Week[w] += day.Total
		m.WeekMax = max(m.WeekMax, m.Week[w])
	}
	sel, _ := strconv.Atoi(d.Param("day"))
	if sel < 1 || sel > m.Elapsed {
		sel = m.Peak
		if sel == 0 && m.Elapsed > 0 {
			sel = 1
		}
	}
	m.Selected = sel
	for slug, g := range groups {
		if slug == "" {
			g.Color = "ov-uncat"
			m.Uncategorised = g
		} else {
			m.Categories = append(m.Categories, g)
		}
	}
	sort.Slice(m.Categories, func(i, j int) bool {
		a, b := m.Categories[i], m.Categories[j]
		if a.Total != b.Total {
			return a.Total > b.Total
		}
		return a.Slug < b.Slug
	})
	for i := range m.Categories {
		m.Categories[i].Color = fmt.Sprintf("ov-cat-%d", i%8)
	}
	m.Trend = ovBuildTrend(d, m)
	return m
}

func (m ovOverview) OverflowCategories() ovCategory {
	g := ovCategory{Name: "Other categories", Color: "ov-other"}
	for _, cat := range m.Categories[min(len(m.Categories), ovCategoryLimit):] {
		g.Total += cat.Total
		g.Count++
	}
	return g
}

type ovStripPart struct {
	Color, X, Width string
}

func (m ovOverview) Strip() []ovStripPart {
	if m.Total == 0 {
		return nil
	}
	groups := append([]ovCategory(nil), m.Categories[:min(len(m.Categories), ovCategoryLimit)]...)
	if other := m.OverflowCategories(); other.Count > 0 {
		groups = append(groups, other)
	}
	if m.Uncategorised.Count > 0 {
		groups = append(groups, m.Uncategorised)
	}
	var parts []ovStripPart
	var sum int64
	for _, g := range groups {
		start := ovScale(sum, m.Total, 500)
		sum += g.Total
		end := ovScale(sum, m.Total, 500)
		gap := min(3, (end-start)*0.15)
		if sum == m.Total {
			gap = 0
		}
		parts = append(parts, ovStripPart{g.Color, ovCoord(start), ovCoord(end - start - gap)})
	}
	return parts
}

const ovGraphW, ovGraphH, ovRangeH = 510.0, 180.0, 165.0

type ovPoint struct {
	Now, Before int64
	Day         int
	HasBefore   bool
}

type ovTrend struct {
	Daily        bool
	PriorMonth   time.Time
	PriorThrough int
	TotalPrior   int64
	Points       []ovPoint
	Ticks        []int
	Axis         [4]int64
}

func ovBuildTrend(d Dashboard, m ovOverview) ovTrend {
	previous := d.Month.AddDate(0, -1, 0)
	t := ovTrend{
		Daily:        d.Param("plot") == "daily",
		PriorMonth:   previous,
		PriorThrough: min(m.Elapsed, ovMonthLast(previous)),
		Points:       make([]ovPoint, m.Elapsed),
	}
	for _, r := range d.Previous {
		at := r.At.In(previous.Location())
		if r.Card() && !at.Before(previous) && at.Before(d.Month) && at.Day() <= t.PriorThrough {
			t.Points[at.Day()-1].Before += r.Amount
			t.TotalPrior += r.Amount
		}
	}
	var current, prior, maxValue int64
	for i := range t.Points {
		p := &t.Points[i]
		p.Day = i + 1
		p.HasBefore = t.TotalPrior > 0 && p.Day <= t.PriorThrough
		p.Now = m.Days[i].Total
		if !t.Daily {
			current += p.Now
			prior += p.Before
			p.Now, p.Before = current, prior
		}
		maxValue = max(maxValue, p.Now, p.Before)
	}
	top := ovAxisTop(maxValue)
	for i := range t.Axis {
		n := int64(len(t.Axis) - 1 - i)
		t.Axis[i] = top/3*n + (top%3)*n/3
	}
	for _, day := range []int{1, 7, 14, 21, m.Elapsed} {
		if day <= m.Elapsed && day > 0 && (len(t.Ticks) == 0 || day > t.Ticks[len(t.Ticks)-1]) {
			// Omit an intermediate tick very close to the final day.
			if day != 1 && day != m.Elapsed && m.Elapsed-day < 3 {
				continue
			}
			t.Ticks = append(t.Ticks, day)
		}
	}
	return t
}

// Round the graph ceiling to a multiple of three simple tick intervals.
func ovAxisTop(peak int64) int64 {
	if peak <= 0 {
		return 300
	}
	step := (peak-1)/3 + 1
	power := int64(1)
	for step/power > 9 {
		power *= 10
	}
	for _, mult := range []int64{1, 2, 5, 10} {
		if (step-1)/power >= mult {
			continue
		}
		if power > math.MaxInt64/3/mult {
			return math.MaxInt64
		}
		return 3 * mult * power
	}
	return peak
}

func ovScale(value, total int64, extent float64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(value) / float64(total) * extent
}

func ovCoord(n float64) string { return strconv.FormatFloat(n, 'f', 3, 64) }

func (t ovTrend) X(i int) float64 {
	return ovScale(int64(i), int64(len(t.Points)), ovGraphW)
}

func (t ovTrend) Y(amount int64) float64 {
	return ovGraphH - ovScale(amount, t.Axis[0], ovRangeH)
}

func (t ovTrend) Line(previous bool) string {
	var b strings.Builder
	b.WriteString("M0 180")
	for _, p := range t.Points {
		v := p.Now
		if previous {
			if !p.HasBefore {
				break
			}
			v = p.Before
		}
		fmt.Fprintf(&b, "L%s %s", ovCoord(t.X(p.Day)), ovCoord(t.Y(v)))
	}
	return b.String()
}

func (p ovPoint) Label(t ovTrend, d Dashboard) string {
	lbl := strconv.Itoa(p.Day) + " " + d.Month.Format("Jan") + " · " + Money(p.Now, d.Currency)
	if p.HasBefore {
		lbl += " / " + strconv.Itoa(p.Day) + " " + t.PriorMonth.Format("Jan") + " · " + Money(p.Before, d.Currency)
	}
	if !t.Daily {
		return "Through " + lbl
	}
	return lbl
}

func ovDelta(now, prior int64) string {
	switch {
	case now == prior:
		return "No change"
	case now < prior:
		return "↘ " + reportPercent(prior-now, prior) + " lower"
	default:
		return "↗ " + reportPercent(now-prior, prior) + " higher"
	}
}

func ovPeriod(days int, month time.Time) string {
	if days <= 1 {
		return "1 " + month.Format("Jan")
	}
	return fmt.Sprintf("1–%d %s", days, month.Format("Jan"))
}

func ovCharges(count int) string {
	if count == 1 {
		return "1 charge"
	}
	return strconv.Itoa(count) + " charges"
}

func ovSigned(r dashboard.Entry, currency string) string {
	if r.Direction == "credit" {
		return "+" + Money(r.Amount, currency)
	}
	return Money(-r.Amount, currency)
}

func ovFlow(d Dashboard) string {
	q := url.Values{"month": {d.Month.Format("2006-01")}, "currency": {d.Currency}}
	if d.Bank != "" {
		q.Set("bank", d.Bank)
	}
	return "/flow?" + q.Encode()
}

func ovSelectDay(d Dashboard, day int) string {
	id := strconv.Itoa(day)
	return d.URL("day", id) + "#ov-day-" + id
}

// Calendar shading matches the legend: $0, below $25/$50/$100/$200, and $200+.
func ovShade(amount int64) int {
	switch {
	case amount == 0:
		return 0
	case amount < 2500:
		return 1
	case amount < 5000:
		return 2
	case amount < 10000:
		return 3
	case amount < 20000:
		return 4
	default:
		return 5
	}
}

func ovDayClass(shade int) string { return "ov-heat-" + strconv.Itoa(shade) }

func ovRound(n, unit int64) int64 {
	return n/unit + (n%unit+unit/2)/unit
}

// The calendar, mini-bars and axes use compact rounded labels. Their day links,
// point titles and data table retain the exact amounts, including the currency.
func ovCompact(amount int64, currency string) string {
	prefix := ""
	if currency == "SGD" {
		prefix = "$"
	}
	for _, s := range []struct {
		minor  int64
		suffix string
	}{{100_000_000_000_000, "T"}, {100_000_000_000, "B"}, {100_000_000, "M"}, {100_000, "k"}} {
		if ovRound(amount, 100) >= s.minor/100 {
			n := ovRound(amount, s.minor/10)
			if n%10 == 0 {
				return fmt.Sprintf("%s%d%s", prefix, n/10, s.suffix)
			}
			return fmt.Sprintf("%s%d.%d%s", prefix, n/10, n%10, s.suffix)
		}
	}
	return prefix + strconv.FormatInt(ovRound(amount, 100), 10)
}

func ovAxisLabel(value int64, t ovTrend, currency string) string {
	if t.Axis[0] < 300 {
		if currency != "SGD" {
			return strings.TrimPrefix(Money(value, currency), currency+" ")
		}
		return Money(value, currency)
	}
	return ovCompact(value, currency)
}

func ovWeekBar(total, maxTotal int64) float64 {
	return 2 + ovScale(total, maxTotal, 55)
}
