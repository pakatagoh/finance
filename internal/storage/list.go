package storage

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const TransactionPageSize = 25

type TransactionFilter struct {
	Month, Currency, Bank, Type, Direction, Category, Day, Merchant, Q string
}

type TransactionCategoryOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type TransactionListItem struct {
	ID                                                                           string
	OccurredAt                                                                   time.Time
	Bank, Type, Kind, MerchantPayee, MaskedSuffix, Category, Currency, Direction string
	AmountMinor                                                                  int64
	CategorySource                                                               string
	CategoryConfidence                                                           *float64
	CategoryModel                                                                *string
}
type TransactionPage struct {
	Items       []TransactionListItem
	Total, Page int
	Filter      TransactionFilter
	Banks       []string
	Categories  []TransactionCategoryOption
}

type transactionQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

var listSingapore = time.FixedZone("Singapore", 8*60*60)

const (
	listMerchant = `COALESCE(NULLIF(t.merchant, ''), NULLIF(t.payee, ''), '—')`
	listCategory = `COALESCE(c.name, 'Uncategorised')`
	listSearch   = `concat_ws(' ', ` + listMerchant + `, t.payee, t.bank, ` + listCategory + `, t.kind,
		CASE t.kind WHEN 'funds_transfer' THEN 'Fund transfer' ELSE replace(t.kind, '_', ' ') END, t.notes)`
)

// transactionListPeriod returns a half-open, SGT month or day range. Like the
// dashboard, a scoped list never includes dates after today in Singapore.
func transactionListPeriod(month, day string, now time.Time) (start, end time.Time, ok bool) {
	start, err := time.ParseInLocation("2006-01", month, listSingapore)
	if err != nil || start.Year() < 1 || start.Format("2006-01") != month {
		return time.Time{}, time.Time{}, false
	}
	end = start.AddDate(0, 1, 0)
	if day != "" {
		n, err := strconv.Atoi(day)
		if err != nil || n < 1 || n > end.AddDate(0, 0, -1).Day() {
			return time.Time{}, time.Time{}, false
		}
		start = start.AddDate(0, 0, n-1)
		end = start.AddDate(0, 0, 1)
	}
	local := now.In(listSingapore)
	tomorrow := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, listSingapore)
	if end.After(tomorrow) {
		end = tomorrow
	}
	return start, end, start.Before(end)
}

func transactionListWhere(filter TransactionFilter, now time.Time) (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	exact := func(column, value string) {
		if value != "" {
			add(column+" = $%d", value)
		}
	}
	exact("t.bank", filter.Bank)
	if filter.Type == "cards" {
		where = append(where, "t.kind IN ('credit_card', 'debit_card')", "t.direction = 'debit'")
	} else {
		exact("t.kind", filter.Type)
	}
	if filter.Category == "uncategorized" {
		where = append(where, "t.category_id IS NULL")
	} else {
		exact("c.slug", filter.Category)
	}
	exact("t.currency", filter.Currency)
	exact("t.direction", filter.Direction)
	if filter.Month != "" || filter.Day != "" {
		start, end, ok := transactionListPeriod(filter.Month, filter.Day, now)
		if !ok {
			where = append(where, "FALSE")
		} else {
			add("t.occurred_at >= $%d", start)
			add("t.occurred_at < $%d", end)
		}
	}
	exact(listMerchant, filter.Merchant)
	if text := strings.TrimSpace(filter.Q); text != "" {
		add(`strpos(lower(`+listSearch+`), lower($%d::text)) > 0`, text)
	}
	return strings.Join(where, " AND "), args
}

// ListTransactions returns one stable, offset-paginated page and filter choices.
func ListTransactions(ctx context.Context, q transactionQuerier, filter TransactionFilter, page int) (TransactionPage, error) {
	whereSQL, args := transactionListWhere(filter, time.Now())
	const from = " FROM transactions t LEFT JOIN categories c ON c.id=t.category_id WHERE "
	var out TransactionPage
	// Keep choices independent of the active filters so users can change them
	// without having to clear the field first. Include archived categories used in history.
	if err := q.QueryRow(ctx, `SELECT count(*),
		ARRAY(SELECT DISTINCT bank FROM transactions ORDER BY bank),
		(SELECT COALESCE(jsonb_agg(jsonb_build_object('value', slug, 'label', name) ORDER BY name, slug), '[]'::jsonb) FROM categories)`+
		from+whereSQL, args...).Scan(&out.Total, &out.Banks, &out.Categories); err != nil {
		return TransactionPage{}, err
	}
	pages := 1
	if out.Total > 0 {
		pages = (out.Total-1)/TransactionPageSize + 1
	}
	page = max(1, min(page, pages))
	out.Page, out.Filter = page, filter
	if out.Total == 0 {
		return out, nil
	}
	offset := (page - 1) * TransactionPageSize
	rows, err := q.Query(ctx, `SELECT t.id, t.occurred_at, t.bank, t.source_type, t.kind, `+listMerchant+`,
		COALESCE(NULLIF(t.card_suffix, ''), NULLIF(t.from_account_suffix, ''), ''), `+listCategory+`,
		t.currency, t.direction, t.amount_minor, COALESCE(t.category_source, ''), t.category_confidence::double precision, t.category_model`+
		from+whereSQL+fmt.Sprintf(" ORDER BY t.occurred_at DESC, t.id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2), append(args, TransactionPageSize, offset)...)
	if err != nil {
		return TransactionPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item TransactionListItem
		if err := rows.Scan(&item.ID, &item.OccurredAt, &item.Bank, &item.Type, &item.Kind, &item.MerchantPayee, &item.MaskedSuffix, &item.Category, &item.Currency, &item.Direction, &item.AmountMinor, &item.CategorySource, &item.CategoryConfidence, &item.CategoryModel); err != nil {
			return TransactionPage{}, err
		}
		out.Items = append(out.Items, item)
	}
	if err := rows.Err(); err != nil {
		return TransactionPage{}, err
	}
	return out, nil
}
