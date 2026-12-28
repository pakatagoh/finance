package web

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/pakatagoh/finance/internal/transactions"
	"github.com/pakatagoh/finance/internal/web/ui"
)

type transactionListQuerier interface {
	Execute(context.Context, transactions.Filter, int) (transactions.Page, error)
}

func TransactionsHandler(store transactionListQuerier) http.Handler {
	return transactionsHandler(store, slog.Default())
}

func TransactionsHandlerWithLogger(store transactionListQuerier, logger *slog.Logger) http.Handler {
	return transactionsHandler(store, logger)
}

func transactionsHandler(store transactionListQuerier, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		query := r.URL.Query()
		page, _ := strconv.Atoi(query.Get("page"))
		page = max(1, page)
		filter := transactions.Filter{
			Month:     query.Get("month"),
			Currency:  strings.ToUpper(strings.TrimSpace(query.Get("currency"))),
			Bank:      query.Get("bank"),
			Type:      query.Get("type"),
			Direction: query.Get("direction"),
			Category:  query.Get("category"),
			Day:       query.Get("day"),
			Merchant:  query.Get("merchant"),
			Q:         strings.TrimSpace(query.Get("q")),
		}
		// A native date picker supplies one ISO date. Use the same month/day
		// boundaries as calendar links, pagination and saved return URLs.
		if raw := query.Get("date"); raw != "" {
			date, err := time.Parse(time.DateOnly, raw)
			if err != nil || date.Year() < 1 {
				http.Error(w, "Choose a valid date (YYYY-MM-DD).", http.StatusBadRequest)
				return
			}
			filter.Month, filter.Day = date.Format("2006-01"), strconv.Itoa(date.Day())
		} else if query.Has("month") && filter.Month == "" {
			filter.Day = ""
		}
		w.Header().Add("Vary", "HX-Request")
		p, err := store.Execute(r.Context(), filter, page)
		if err != nil {
			logger.ErrorContext(r.Context(), "load transaction list", "error", "storage failure")
			p = transactions.Page{Filter: filter, Page: page}
			retryPage := page
			if query.Get("page") == "" {
				retryPage = 0
			}
			retryURL := ui.TransactionListURL(filter, retryPage)
			var component templ.Component = ui.TransactionsErrorPage(CSPNonce(r.Context()), p, retryURL)
			if isHTMX(r) {
				component = ui.TransactionsErrorResults(CSPNonce(r.Context()), p, retryURL)
			}
			renderHTML(w, r, http.StatusInternalServerError, component)
			return
		}
		p.Filter = filter
		var component templ.Component = ui.TransactionsPage(CSPNonce(r.Context()), p)
		if isHTMX(r) {
			component = ui.TransactionsResults(CSPNonce(r.Context()), p)
		}
		renderHTML(w, r, http.StatusOK, component)
	})
}
