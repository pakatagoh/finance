package web

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/pakatagoh/finance/internal/dashboard"
	"github.com/pakatagoh/finance/internal/web/ui"
)

// DashboardHandler serves the three read-only reports from the same monthly snapshot.
func DashboardHandler(repo dashboard.Repository, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		path := r.URL.Path
		nonce := CSPNonce(r.Context())
		filter := dashboard.Filter{Month: q.Get("month"), Bank: q.Get("bank"), Currency: strings.ToUpper(strings.TrimSpace(q.Get("currency")))}
		report, err := dashboard.Load(r.Context(), repo, filter, time.Now())
		if errors.Is(err, dashboard.ErrSelection) {
			renderHTML(w, r, http.StatusBadRequest, ui.DashboardError(nonce, path, "Choose a valid month and currency."))
			return
		}
		if err != nil {
			logger.ErrorContext(r.Context(), "load dashboard", "error", "report unavailable")
			renderHTML(w, r, http.StatusInternalServerError, ui.DashboardError(nonce, path, "We couldn’t load this report. Try again."))
			return
		}
		renderHTML(w, r, http.StatusOK, ui.DashboardPage(nonce, ui.Dashboard{
			Current: report.Current, Previous: report.Previous, Month: report.Month, Days: report.Days,
			Bank: report.Bank, Banks: report.Banks, Currency: report.Currency, Currencies: report.Currencies,
			Path: path, Params: q,
		}))
	})
}
