// Package dashboard builds a currency-isolated, Singapore calendar view of the ledger.
package dashboard

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

var Singapore = time.FixedZone("SGT", 8*60*60)
var ErrSelection = errors.New("invalid dashboard selection")

// Entry contains only the fields used by the dashboard, in minor currency units.
type Entry struct {
	ID, Bank, Kind, Direction, Merchant, Category, Slug, Currency string
	CardSuffix                                                    string // At most the final four digits, if supplied by the bank.
	Amount                                                        int64
	At                                                            time.Time
}

func (e Entry) Card() bool {
	return e.Direction == "debit" && (e.Kind == "credit_card" || e.Kind == "debit_card")
}

type Repository interface {
	// Entries returns rows in [start,end), newest first, including all banks and currencies.
	Entries(ctx context.Context, start, end time.Time) ([]Entry, error)
}

type Filter struct{ Month, Bank, Currency string }

type Report struct {
	Month             time.Time
	Days              int
	Bank, Currency    string
	Banks, Currencies []string
	Current, Previous []Entry
}

// Load uses a single time-bounded read, not the ledger's paginated list. Current
// month comparisons include today and stop at the same day of the prior month.
func Load(ctx context.Context, repo Repository, filter Filter, now time.Time) (Report, error) {
	now = now.In(Singapore)
	thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, Singapore)
	start := thisMonth
	if filter.Month != "" {
		var err error
		start, err = time.ParseInLocation("2006-01", filter.Month, Singapore)
		if err != nil || start.Year() < 1 || start.After(thisMonth) {
			return Report{}, ErrSelection
		}
	}
	if filter.Currency != "" && (len(filter.Currency) != 3 || strings.Trim(filter.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "") {
		return Report{}, ErrSelection
	}
	end := start.AddDate(0, 1, 0)
	if start.Equal(thisMonth) {
		end = start.AddDate(0, 0, now.Day())
	}
	r := Report{Month: start, Days: end.AddDate(0, 0, -1).Day(), Currency: filter.Currency, Bank: filter.Bank}
	prior := start.AddDate(0, -1, 0)
	rows, err := repo.Entries(ctx, prior, end)
	if err != nil {
		return Report{}, err
	}
	// Choose the default currency before applying a bank filter. Never add
	// different currencies or silently change an explicit currency selection.
	currencies := map[string]bool{}
	for _, e := range rows {
		if !e.At.Before(start) {
			currencies[e.Currency] = true
		}
	}
	for c := range currencies {
		r.Currencies = append(r.Currencies, c)
	}
	slices.Sort(r.Currencies)
	if r.Currency == "" {
		r.Currency = "SGD"
		if !currencies[r.Currency] && len(r.Currencies) > 0 {
			r.Currency = r.Currencies[0]
		}
	}
	if !currencies[r.Currency] {
		r.Currencies = append(r.Currencies, r.Currency)
	}
	banks := map[string]bool{}
	var currentTotal, priorTotal int64
	for _, e := range rows {
		if e.Currency != r.Currency {
			continue
		}
		e.At = e.At.In(Singapore)
		previous := e.At.Before(start)
		if previous && e.At.Day() > r.Days {
			continue
		}
		if !previous {
			banks[e.Bank] = true
		}
		if r.Bank != "" && e.Bank != r.Bank {
			continue
		}
		// All amounts are positive. Bounding the sum also bounds every subset
		// (including card totals) used by the views.
		total := &currentTotal
		if previous {
			total = &priorTotal
		}
		if e.Amount < 0 || math.MaxInt64-*total < e.Amount {
			return Report{}, errors.New("dashboard total outside supported range")
		}
		*total += e.Amount
		if previous {
			r.Previous = append(r.Previous, e)
		} else {
			r.Current = append(r.Current, e)
		}
	}
	for b := range banks {
		r.Banks = append(r.Banks, b)
	}
	if r.Bank != "" && !banks[r.Bank] {
		r.Banks = append(r.Banks, r.Bank)
	}
	slices.Sort(r.Banks)
	return r, nil
}
