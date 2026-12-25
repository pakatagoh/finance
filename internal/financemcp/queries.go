package financemcp

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type queries struct{ pool *pgxpool.Pool }

type Filter struct {
	Start         string `json:"start" jsonschema:"Inclusive RFC3339 timestamp with timezone offset"`
	End           string `json:"end" jsonschema:"Exclusive RFC3339 timestamp; range at most 367 days"`
	Direction     string `json:"direction,omitempty" jsonschema:"debit or credit"`
	Currency      string `json:"currency,omitempty" jsonschema:"Three-letter uppercase currency code"`
	Kind          string `json:"kind,omitempty" jsonschema:"Exact transaction kind e.g. paynow or debit_card"`
	Category      string `json:"category,omitempty" jsonschema:"Exact category slug"`
	Uncategorized bool   `json:"uncategorized,omitempty" jsonschema:"Only rows without a category"`
	Counterparty  string `json:"counterparty,omitempty" jsonschema:"Literal case-insensitive substring of merchant or payee"`
}

type Page struct {
	Offset int `json:"offset,omitempty" jsonschema:"Number of rows to skip (0 to 100000)"`
}

type ListInput struct {
	Filter
	Page
}

type SummaryInput struct {
	Filter
	Page
	Group string `json:"group_by,omitempty" jsonschema:"Optional additional grouping: category, counterparty or kind"`
}

type Lookup struct {
	ID string `json:"id"`
}

type Transaction struct {
	ID           string    `json:"id"`
	OccurredAt   time.Time `json:"occurred_at"`
	Bank         string    `json:"bank"`
	Kind         string    `json:"kind"`
	Direction    string    `json:"direction"`
	Currency     string    `json:"currency"`
	AmountMinor  string    `json:"amount_minor"`
	Counterparty string    `json:"counterparty"`
	Category     string    `json:"category" jsonschema:"Slug or empty if uncategorized"`
}

type Total struct {
	Currency    string `json:"currency"`
	Direction   string `json:"direction"`
	Group       string `json:"group" jsonschema:"Empty for no grouping or missing value"`
	Count       int64  `json:"count"`
	AmountMinor string `json:"amount_minor"`
}

type Category struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

type Results[T any] struct {
	Rows    []T  `json:"rows"`
	HasMore bool `json:"has_more" jsonschema:"If true advance offset by the number of rows returned"`
}

const source = ` FROM transactions t LEFT JOIN categories c ON c.id=t.category_id `
const fields = `SELECT t.id::text,t.occurred_at,t.bank,t.kind,t.direction,t.currency::text,t.amount_minor::text,coalesce(nullif(t.merchant,''),t.payee,''),coalesce(c.slug,'') ` + source
const where = `WHERE t.occurred_at >= $1 AND t.occurred_at < $2
 AND ($3::text='' OR t.direction=$3) AND ($4::text='' OR t.currency::text=$4)
 AND ($5::text='' OR t.kind=$5) AND ($6::text='' OR c.slug=$6)
 AND (NOT $7::bool OR t.category_id IS NULL)
 AND ($8::text='' OR strpos(lower(t.merchant),lower($8))>0 OR strpos(lower(t.payee),lower($8))>0) `

func (f Filter) args() ([]any, error) {
	a, e1 := time.Parse(time.RFC3339, f.Start)
	b, e2 := time.Parse(time.RFC3339, f.End)
	if e1 != nil || e2 != nil || !b.After(a) || b.Sub(a) > 367*24*time.Hour {
		return nil, errors.New("expected increasing RFC3339 start and end within 367 days")
	}
	if f.Direction != "" && f.Direction != "debit" && f.Direction != "credit" {
		return nil, errors.New("direction must be debit or credit")
	}
	if f.Uncategorized && f.Category != "" {
		return nil, errors.New("category conflicts with uncategorized")
	}
	return []any{a, b, f.Direction, f.Currency, f.Kind, f.Category, f.Uncategorized, f.Counterparty}, nil
}

// Each query fetches one extra row to detect a following page without a count query.
const pageSize = 50

var errQuery = errors.New("finance query unavailable")

func page[T any](ctx context.Context, q queries, p Page, sql string, args []any, err error) (*mcp.CallToolResult, Results[T], error) {
	var out Results[T]
	if err != nil {
		return nil, out, err
	}
	if p.Offset < 0 || p.Offset > 100000 {
		return nil, out, errors.New("offset out of range; narrow the query")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	rows, err := q.pool.Query(ctx, sql, append(args, p.Offset)...)
	if err != nil {
		return nil, out, errQuery
	}
	data, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if err != nil {
		return nil, out, errQuery
	}
	if len(data) > pageSize {
		out.HasMore = true
		data = data[:pageSize]
	}
	out.Rows = data
	return nil, out, nil
}

func (q queries) list(ctx context.Context, _ *mcp.CallToolRequest, in ListInput) (*mcp.CallToolResult, Results[Transaction], error) {
	args, err := in.args()
	return page[Transaction](ctx, q, in.Page, fields+where+`ORDER BY t.occurred_at DESC,t.id DESC LIMIT 51 OFFSET $9`, args, err)
}

func (q queries) get(ctx context.Context, _ *mcp.CallToolRequest, in Lookup) (*mcp.CallToolResult, Transaction, error) {
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, Transaction{}, errors.New("invalid transaction UUID")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	rows, err := q.pool.Query(ctx, fields+`WHERE t.id=$1`, id.String())
	if err != nil {
		return nil, Transaction{}, errQuery
	}
	row, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[Transaction])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, Transaction{}, errors.New("transaction not found")
	}
	if err != nil {
		return nil, Transaction{}, errQuery
	}
	return nil, row, nil
}

func (q queries) summary(ctx context.Context, _ *mcp.CallToolRequest, in SummaryInput) (*mcp.CallToolResult, Results[Total], error) {
	switch in.Group {
	case "", "category", "counterparty", "kind":
	default:
		return nil, Results[Total]{}, errors.New("unsupported group_by")
	}
	args, err := in.args()
	const sql = `SELECT t.currency::text,t.direction,CASE $9::text
 WHEN 'category' THEN coalesce(c.slug,'') WHEN 'kind' THEN t.kind
 WHEN 'counterparty' THEN coalesce(nullif(t.merchant,''),t.payee,'') ELSE '' END,
 count(*),sum(t.amount_minor)::text` + source + where + `GROUP BY 1,2,3 ORDER BY 1,2,sum(t.amount_minor) DESC,3 LIMIT 51 OFFSET $10`
	return page[Total](ctx, q, in.Page, sql, append(args, in.Group), err)
}

func (q queries) categories(ctx context.Context, _ *mcp.CallToolRequest, in Page) (*mcp.CallToolResult, Results[Category], error) {
	return page[Category](ctx, q, in, `SELECT slug,name,archived_at IS NOT NULL FROM categories ORDER BY slug LIMIT 51 OFFSET $1`, nil, nil)
}
