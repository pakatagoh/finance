package transactions

import (
	"context"
	"time"
)

const PageSize = 25

type Filter struct {
	Month     string // YYYY-MM in Singapore time
	Currency  string
	Bank      string
	Type      string // exact kind, or "cards" for card debits
	Direction string
	Category  string // slug, or "uncategorized" for no category
	Day       string // optional day of Month in Singapore time
	Merchant  string // exact displayed merchant/payee
	Q         string // case-insensitive literal substring
}

type CategoryOption struct {
	Value string
	Label string
}

type ListItem struct {
	ID                 string
	OccurredAt         time.Time
	Bank               string
	Type               string
	Kind               string
	MerchantPayee      string
	MaskedSuffix       string
	Category           string
	Currency           string
	Direction          string
	AmountMinor        int64
	CategorySource     string
	CategoryConfidence *float64
	CategoryModel      *string
}

type Page struct {
	Items      []ListItem
	Total      int
	Page       int
	Filter     Filter
	Banks      []string
	Categories []CategoryOption
}

type ListRepository interface {
	List(context.Context, Filter, int) (Page, error)
}

type ListUseCase struct {
	repository ListRepository
}

func NewListUseCase(repository ListRepository) ListUseCase {
	return ListUseCase{repository: repository}
}

func (u ListUseCase) Execute(ctx context.Context, filter Filter, page int) (Page, error) {
	if page < 1 {
		page = 1
	}
	return u.repository.List(ctx, filter, page)
}
