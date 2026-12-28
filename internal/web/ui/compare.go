package ui

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/pakatagoh/finance/internal/dashboard"
)

const (
	ovMaxLines = 4
	ovCombined = "combined"
)

type ovSource struct{ Bank, Kind, Suffix string }

func ovPayment(e dashboard.Entry) ovSource {
	s := ovSource{Bank: e.Bank, Kind: e.Kind}
	if e.Card() && len(e.CardSuffix) <= 4 && strings.Trim(e.CardSuffix, "0123456789") == "" {
		s.Suffix = e.CardSuffix
	}
	return s
}

// Use stable selectors instead of putting card digits into navigation URLs.
func (s ovSource) ID() string {
	digest := sha256.Sum256([]byte(s.Bank + "\x00" + s.Kind + "\x00" + s.Suffix))
	return fmt.Sprintf("%x", digest[:8])
}
func (s ovSource) Label() string {
	if s.Kind == "" {
		return s.Bank
	}
	label := transactionKind(s.Kind)
	if s.Kind == "credit_card" || s.Kind == "debit_card" {
		if s.Suffix == "" {
			return label + " · ending unavailable"
		}
		return label + " ••" + s.Suffix
	}
	return label
}
func (s ovSource) Name() string {
	if s.Kind == "" {
		return s.Bank + " · All methods"
	}
	return s.Bank + " · " + s.Label()
}

type ovSeries struct {
	ovSource
	Total    int64
	Values   []int64
	Selected bool
}
type ovBankGroup struct {
	Whole   *ovSeries
	Methods []*ovSeries
}
type ovComparison struct {
	Groups                      []ovBankGroup
	Lines                       []*ovSeries
	SelectedTotal, MaxLineValue int64
}

// Only use the outgoing rows already scoped and dated by ovModel. A bank total
// and its components are mutually exclusive, so the selected sum never overlaps.
func ovCompare(d Dashboard, m ovOverview, daily bool) ovComparison {
	series := map[ovSource]*ovSeries{}
	for i, day := range m.Days[:m.Elapsed] {
		for _, e := range day.Rows {
			for _, key := range []ovSource{{Bank: e.Bank}, ovPayment(e)} {
				line := series[key]
				if line == nil {
					line = &ovSeries{ovSource: key, Values: make([]int64, m.Elapsed)}
					series[key] = line
				}
				line.Total += e.Amount
				line.Values[i] += e.Amount
			}
		}
	}
	// Bank rows sort before their methods. Keep the same order for the picker,
	// colour key and data table, regardless of the input or checkbox order.
	keys := make([]ovSource, 0, len(series))
	for key := range series {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b ovSource) int {
		if a.Bank != b.Bank {
			return strings.Compare(a.Bank, b.Bank)
		}
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		return strings.Compare(a.Suffix, b.Suffix)
	})
	var c ovComparison
	requested := d.Params["line"]
	byBank := len(requested) == 0
	for _, key := range keys {
		line := series[key]
		if key.Kind == "" {
			c.Groups = append(c.Groups, ovBankGroup{Whole: line})
		} else {
			group := &c.Groups[len(c.Groups)-1]
			group.Methods = append(group.Methods, line)
			if group.Whole.Selected {
				continue
			}
		}
		if len(c.Lines) == ovMaxLines || !(byBank && key.Kind == "" || slices.Contains(requested, key.ID())) {
			continue
		}
		line.Selected = true
		c.Lines = append(c.Lines, line)
		c.SelectedTotal += line.Total
		for i := range line.Values {
			if !daily && i > 0 {
				line.Values[i] += line.Values[i-1]
			}
			c.MaxLineValue = max(c.MaxLineValue, line.Values[i])
		}
	}
	return c
}

func (t ovTrend) SeriesPath(line *ovSeries) string {
	var path strings.Builder
	path.WriteString("M0 180")
	for i, n := range line.Values {
		fmt.Fprintf(&path, "L%s %s", ovCoord(t.X(i+1)), ovCoord(t.Y(n)))
	}
	return path.String()
}
