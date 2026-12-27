package ui

import (
	"math"
	"net/url"
	"testing"
	"time"
)

func TestMoney(t *testing.T) {
	for amount, want := range map[int64]string{0: "$0.00", 7: "$0.07", -888: "−$8.88", 123456789: "$1,234,567.89", math.MinInt64: "−$92,233,720,368,547,758.08"} {
		if got := Money(amount, "SGD"); got != want {
			t.Fatalf("%d = %s, want %s", amount, got, want)
		}
	}
	if got := Money(110, "EUR"); got != "EUR 1.10" {
		t.Fatal(got)
	}
}
func TestScopeURLs(t *testing.T) {
	d := Dashboard{Path: "/flow", Month: time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC), Bank: "A & B", Currency: "SGD", Params: url.Values{"mode": {"count"}, "channel": {"paynow"}, "secret": {"private"}}}
	if got := d.BankURL("C"); got != "/flow?bank=C&currency=SGD&mode=count&month=2024-03" {
		t.Fatalf("bank URL: %s", got)
	}
	if got := d.List("direction", "credit"); got != "/transactions?bank=A+%26+B&currency=SGD&direction=credit&month=2024-03" {
		t.Fatalf("list URL: %s", got)
	}
	u, err := url.Parse(d.Detail("123"))
	if err != nil || u.Query().Get("return_to") != "/flow?bank=A+%26+B&channel=paynow&currency=SGD&mode=count&month=2024-03" {
		t.Fatalf("return link: %v %v", u, err)
	}
}
