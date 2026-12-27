package dashboard

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

type sampleRepo struct {
	start, end time.Time
	rows       []Entry
}

func (r *sampleRepo) Entries(_ context.Context, start, end time.Time) ([]Entry, error) {
	r.start, r.end = start, end
	return r.rows, nil
}

func TestSingaporeCutoffAndMatchedPreviousPeriod(t *testing.T) {
	// The third in Singapore, but still the second in UTC.
	now := time.Date(2024, 3, 2, 17, 0, 0, 0, time.UTC)
	repo := &sampleRepo{rows: []Entry{
		{ID: "today", Currency: "SGD", Bank: "A", At: now},
		{ID: "other currency", Currency: "USD", Bank: "X", At: now},
		{ID: "other bank", Currency: "SGD", Bank: "B", At: now},
		{ID: "after cutoff", Currency: "SGD", Bank: "A", At: time.Date(2024, 2, 3, 16, 0, 0, 0, time.UTC)},
		{ID: "prior", Currency: "SGD", Bank: "A", At: now.AddDate(0, -1, 0)},
	}}
	got, err := Load(t.Context(), repo, Filter{Bank: "A"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if repo.start.UTC().Format(time.RFC3339) != "2024-01-31T16:00:00Z" || repo.end.UTC().Format(time.RFC3339) != "2024-03-03T16:00:00Z" {
		t.Fatalf("interval %v to %v", repo.start, repo.end)
	}
	if got.Days != 3 || got.Month.Month() != time.March || got.Currency != "SGD" || !slices.Equal(got.Banks, []string{"A", "B"}) || !slices.Equal(got.Currencies, []string{"SGD", "USD"}) {
		t.Fatalf("selection: %+v", got)
	}
	if len(got.Current) != 1 || got.Current[0].ID != "today" || got.Current[0].At.Day() != 3 || len(got.Previous) != 1 || got.Previous[0].ID != "prior" {
		t.Fatalf("periods: %+v", got)
	}
}
func TestReportSelectionAndSafety(t *testing.T) {
	now := time.Date(2024, 3, 31, 1, 0, 0, 0, Singapore)
	for _, filter := range []Filter{{Month: "2024-04"}, {Month: "2024-13"}, {Month: "0000-01"}, {Currency: "$$$"}, {Currency: "US"}} {
		if _, err := Load(t.Context(), nil, filter, now); !errors.Is(err, ErrSelection) {
			t.Fatalf("%+v: %v", filter, err)
		}
	}
	repo := &sampleRepo{}
	got, err := Load(t.Context(), repo, Filter{Month: "2024-02"}, now)
	if err != nil || got.Days != 29 || got.Currency != "SGD" || len(got.Current) != 0 {
		t.Fatalf("empty leap month: %+v, %v", got, err)
	}
	repo.rows = []Entry{{At: now, Currency: "EUR", Amount: math.MaxInt64}}
	got, err = Load(t.Context(), repo, Filter{}, now)
	if err != nil || got.Currency != "EUR" || len(got.Current) != 1 {
		t.Fatalf("single foreign currency: %+v, %v", got, err)
	}
	repo.rows = append(repo.rows, Entry{At: now, Currency: "EUR", Amount: 1})
	if _, err := Load(t.Context(), repo, Filter{}, now); err == nil {
		t.Fatal("overflow must not silently change totals")
	}
}
