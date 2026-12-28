package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pakatagoh/finance/internal/dashboard"
)

type DashboardRepository struct{ Pool *pgxpool.Pool }

func (r DashboardRepository) Entries(ctx context.Context, start, end time.Time) ([]dashboard.Entry, error) {
	rows, err := r.Pool.Query(ctx, `SELECT t.id::text, t.bank, t.kind, t.direction,
   COALESCE(NULLIF(t.merchant, ''), NULLIF(t.payee, ''), '—'),
   COALESCE(c.name, 'Uncategorised'), COALESCE(c.slug, ''), t.currency, t.amount_minor, t.occurred_at,
   COALESCE(right(btrim(t.card_suffix), 4), '')
   FROM transactions t LEFT JOIN categories c ON c.id=t.category_id
   WHERE t.occurred_at >= $1 AND t.occurred_at < $2
   ORDER BY t.occurred_at DESC, t.id DESC`, start, end)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (dashboard.Entry, error) {
		var e dashboard.Entry
		err := row.Scan(&e.ID, &e.Bank, &e.Kind, &e.Direction, &e.Merchant, &e.Category, &e.Slug, &e.Currency, &e.Amount, &e.At, &e.CardSuffix)
		return e, err
	})
}
