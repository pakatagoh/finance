package ui

import (
	"math/big"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/pakatagoh/finance/internal/dashboard"
)

type Dashboard struct {
	Current, Previous []dashboard.Entry
	Month             time.Time
	Days              int
	Bank, Currency    string
	Banks, Currencies []string
	Path              string
	Params            url.Values
}

func (d Dashboard) Param(key string) string { return d.Params.Get(key) }

func (d Dashboard) scope() url.Values {
	return scopeValues(d.Month.Format("2006-01"), d.Bank, d.Currency)
}
func scopeValues(month, bank, currency string) url.Values {
	v := url.Values{}
	if month != "" {
		v.Set("month", month)
	}
	if bank != "" {
		v.Set("bank", bank)
	}
	if currency != "" {
		v.Set("currency", currency)
	}
	return v
}
func withParams(path string, v url.Values, pairs ...string) string {
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			v.Del(pairs[i])
		} else {
			v.Set(pairs[i], pairs[i+1])
		}
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}
func (d Dashboard) URL(pairs ...string) string {
	v := d.scope()
	if d.Path == "/" {
		for _, id := range d.Params["line"] {
			if (len(id) == 16 || id == ovCombined) && len(v["line"]) < ovMaxLines {
				v.Add("line", id)
			}
		}
	}
	for _, key := range []string{"plot", "mode", "channel", "sort", "shop"} {
		if value := d.Param(key); value != "" {
			v.Set(key, value)
		}
	}
	return withParams(d.Path, v, pairs...)
}
func (d Dashboard) List(pairs ...string) string {
	return withParams("/transactions", d.scope(), pairs...)
}
func (d Dashboard) Detail(id string) string {
	return withParams("/transactions/"+url.PathEscape(id), url.Values{}, "return_to", d.URL())
}
func (d Dashboard) BankURL(bank string) string {
	return d.URL("bank", bank, "shop", "", "channel", "", "line", "")
}

// Money formats minor units without approximation, including MinInt64.
func Money(minor int64, currency string) string {
	n := strconv.FormatInt(minor, 10)
	symbol := currency + " "
	if currency == "SGD" {
		symbol = "$"
	}
	if minor < 0 {
		symbol = "−" + symbol
		n = strings.TrimPrefix(n, "-")
	}
	if len(n) < 3 {
		n = strings.Repeat("0", 3-len(n)) + n
	}
	units, cents := n[:len(n)-2], n[len(n)-2:]
	for i := len(units) - 3; i > 0; i -= 3 {
		units = units[:i] + "," + units[i:]
	}
	return symbol + units + "." + cents
}

func reportPercent(portion, total int64) string {
	if total <= 0 {
		return "0%"
	}
	v := new(big.Int).Mul(big.NewInt(portion), big.NewInt(100))
	v.Add(v, big.NewInt(total/2))
	v.Quo(v, big.NewInt(total))
	return v.String() + "%"
}
