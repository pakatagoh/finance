package storage

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTransactionListWhereFiltersAndParameterOrder(t *testing.T) {
	where, args := transactionListWhere(TransactionFilter{Bank: "DBS", Type: "credit_card", Category: "food"}, time.Now())
	want := "1=1 AND t.bank = $1 AND t.kind = $2 AND c.slug = $3"
	if where != want {
		t.Fatalf("where = %q, want %q", where, want)
	}
	if !reflect.DeepEqual(args, []any{"DBS", "credit_card", "food"}) {
		t.Fatalf("args = %#v", args)
	}
}

func TestTransactionListPeriodUsesSGTAndCapsAtToday(t *testing.T) {
	// 28 February just started in Singapore, including when UTC is still 27 February.
	now := time.Date(2024, 2, 27, 17, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ month, day, lo, hi string }{
		{"2024-02", "", "2024-01-31T16:00:00Z", "2024-02-28T16:00:00Z"},
		{"2024-02", "28", "2024-02-27T16:00:00Z", "2024-02-28T16:00:00Z"},
		{"2024-01", "31", "2024-01-30T16:00:00Z", "2024-01-31T16:00:00Z"},
		{"2024-01", "", "2023-12-31T16:00:00Z", "2024-01-31T16:00:00Z"},
	} {
		t.Run(tc.month+"/"+tc.day, func(t *testing.T) {
			lo, hi, ok := transactionListPeriod(tc.month, tc.day, now)
			if !ok || lo.UTC().Format(time.RFC3339) != tc.lo || hi.UTC().Format(time.RFC3339) != tc.hi {
				t.Fatalf("got %s to %s valid %v, want %s to %s", lo, hi, ok, tc.lo, tc.hi)
			}
		})
	}
	for _, tc := range []TransactionFilter{
		{Month: "2024-02", Day: "29"}, // future day in current month
		{Month: "2024-02", Day: "30"},
		{Month: "2023-02", Day: "29"},
		{Month: "2024-03"},
		{Month: "2024-1"},
		{Month: "2024-01", Day: "0"},
		{Day: "1"},
	} {
		where, _ := transactionListWhere(tc, now)
		if !strings.Contains(where, "FALSE") {
			t.Errorf("invalid or future period %+v widened results: %s", tc, where)
		}
	}
}

func TestTransactionListWhereDrilldownAndLiteralSearch(t *testing.T) {
	const merchant = "Café % _ '"
	const query = "50%_s"
	filter := TransactionFilter{Bank: "Bank B", Month: "2024-02", Currency: "EUR", Type: "cards", Direction: "debit", Category: "uncategorized", Day: "1", Merchant: merchant, Q: " " + query + " "}
	where, args := transactionListWhere(filter, time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC))
	for _, want := range []string{
		"t.bank = $1", "t.kind IN ('credit_card', 'debit_card')", "t.direction = 'debit'", "t.category_id IS NULL",
		"t.currency = $2", "t.direction = $3", "t.occurred_at >= $4", "t.occurred_at < $5",
		listMerchant + " = $6", "strpos(lower(", "lower($7::text)) > 0", "t.payee", "t.notes",
	} {
		if !strings.Contains(where, want) {
			t.Errorf("missing %q in %s", want, where)
		}
	}
	if strings.Contains(where, query) || strings.Contains(where, merchant) {
		t.Fatalf("values injected in SQL: %s", where)
	}
	want := []any{"Bank B", "EUR", "debit", time.Date(2024, 2, 1, 0, 0, 0, 0, listSingapore), time.Date(2024, 2, 2, 0, 0, 0, 0, listSingapore), merchant, query}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
}

func TestTransactionPageSizeIsFixed(t *testing.T) {
	if TransactionPageSize != 25 {
		t.Fatalf("page size = %d", TransactionPageSize)
	}
}
