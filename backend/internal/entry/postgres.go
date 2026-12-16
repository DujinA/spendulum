package entry

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/platform/db/gen"
)

const (
	foreignKeyViolation = "23503"
	categoryForeignKey  = "entries_user_id_category_id_kind_fkey"
)

type Postgres struct {
	q *gen.Queries
}

func NewPostgres(q *gen.Queries) *Postgres {
	return &Postgres{q: q}
}

func (p *Postgres) DeleteExpiredKeys(ctx context.Context, userID uuid.UUID, createdBefore time.Time) error {
	err := p.q.DeleteExpiredIdempotencyKeys(ctx, gen.DeleteExpiredIdempotencyKeysParams{UserID: userID, CreatedAt: createdBefore})
	if err != nil {
		return fmt.Errorf("entry: delete expired idempotency keys: %w", err)
	}

	return nil
}

func (p *Postgres) Create(ctx context.Context, userID uuid.UUID, e Entry) error {
	err := p.q.CreateEntry(ctx, gen.CreateEntryParams{
		ID: e.ID, UserID: userID, Kind: string(e.Kind), Amount: e.Amount, Currency: e.Currency,
		CategoryID: e.CategoryID, VendorID: vendorRef(e.VendorID), EntryDate: e.EntryDate, Note: e.Note, CreatedAt: e.CreatedAt,
	})
	if isCategoryViolation(err) {
		return ErrUnknownCategory
	}

	if err != nil {
		return fmt.Errorf("entry: insert: %w", err)
	}

	return nil
}

func (p *Postgres) Update(ctx context.Context, userID uuid.UUID, e Entry) error {
	n, err := p.q.UpdateEntry(ctx, gen.UpdateEntryParams{
		Amount: e.Amount, Currency: e.Currency, CategoryID: e.CategoryID, VendorID: vendorRef(e.VendorID), EntryDate: e.EntryDate, Note: e.Note,
		UserID: userID, ID: e.ID,
	})
	if isCategoryViolation(err) {
		return ErrUnknownCategory
	}

	return changedOne(n, err, "update")
}

func (p *Postgres) Delete(ctx context.Context, userID, id uuid.UUID, at time.Time) error {
	n, err := p.q.DeleteEntry(ctx, gen.DeleteEntryParams{DeletedAt: at, UserID: userID, ID: id})

	return changedOne(n, err, "delete")
}

func (p *Postgres) Restore(ctx context.Context, userID, id uuid.UUID) error {
	n, err := p.q.RestoreEntry(ctx, gen.RestoreEntryParams{UserID: userID, ID: id})

	return changedOne(n, err, "restore")
}

func (p *Postgres) ReplaceVendor(ctx context.Context, userID, from, to uuid.UUID) error {
	if err := p.q.ReplaceEntriesVendor(ctx, gen.ReplaceEntriesVendorParams{UserID: userID, FromID: from, ToID: to}); err != nil {
		return fmt.Errorf("entry: replace vendor: %w", err)
	}

	return nil
}

func changedOne(n int64, err error, action string) error {
	switch {
	case err != nil:
		return fmt.Errorf("entry: %s: %w", action, err)
	case n == 0:
		return ErrNotFound
	}

	return nil
}

func (p *Postgres) ClaimKey(ctx context.Context, userID uuid.UUID, key string, requestHash []byte, entryID uuid.UUID, at time.Time) (bool, error) {
	n, err := p.q.CreateIdempotencyKey(ctx, gen.CreateIdempotencyKeyParams{
		UserID: userID, Key: key, RequestHash: requestHash, EntryID: entryID, CreatedAt: at,
	})
	if err != nil {
		return false, fmt.Errorf("entry: insert idempotency key: %w", err)
	}

	return n == 1, nil
}

func (p *Postgres) Key(ctx context.Context, userID uuid.UUID, key string) ([]byte, uuid.UUID, error) {
	row, err := p.q.IdempotencyKey(ctx, gen.IdempotencyKeyParams{UserID: userID, Key: key})
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("entry: select idempotency key: %w", err)
	}

	return row.RequestHash, row.EntryID, nil
}

func (p *Postgres) Get(ctx context.Context, userID, id uuid.UUID) (Entry, error) {
	row, err := p.q.Entry(ctx, gen.EntryParams{UserID: userID, ID: id})

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Entry{}, ErrNotFound
	case err != nil:
		return Entry{}, fmt.Errorf("entry: select: %w", err)
	}

	return fromRow(gen.EntriesRow(row)), nil
}

func (p *Postgres) List(ctx context.Context, userID uuid.UUID, f Filter, after *Cursor, limit int) ([]Entry, error) {
	m := matching(userID, f)
	params := gen.EntriesParams{
		UserID: m.UserID, Kind: m.Kind, CategoryIds: m.CategoryIds, VendorID: m.VendorID, FromDate: m.FromDate, ToDate: m.ToDate,
		RefundsOnly: m.RefundsOnly, Pattern: m.Pattern, Number: m.Number,
		MaxRows: int32(limit), //nolint:gosec // a page of at most 100 entries, or MaxInt32 for every entry
	}

	if after != nil {
		params.AfterDate, params.AfterCreatedAt, params.AfterID = &after.EntryDate, &after.CreatedAt, &after.ID
	}

	rows, err := p.q.Entries(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("entry: select page: %w", err)
	}

	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}

	return out, nil
}

func (p *Postgres) DayTotals(ctx context.Context, userID uuid.UUID, f Filter) ([]DayTotal, error) {
	rows, err := p.q.EntryDayTotals(ctx, matching(userID, f))
	if err != nil {
		return nil, fmt.Errorf("entry: select totals: %w", err)
	}

	out := make([]DayTotal, len(rows))
	for i, r := range rows {
		out[i] = DayTotal{
			Kind: category.Kind(r.Kind), CategoryID: r.CategoryID, Currency: r.Currency, EntryDate: r.EntryDate,
			Count: int(r.EntryCount), Amount: r.Total,
		}
	}

	return out, nil
}

func (p *Postgres) RecentCurrencies(ctx context.Context, userID uuid.UUID, limit int) ([]string, error) {
	codes, err := p.q.RecentEntryCurrencies(ctx, gen.RecentEntryCurrenciesParams{
		UserID:  userID,
		MaxRows: int32(limit), //nolint:gosec // the service asks for a handful
	})
	if err != nil {
		return nil, fmt.Errorf("entry: select recent currencies: %w", err)
	}

	return codes, nil
}

func matching(userID uuid.UUID, f Filter) gen.EntryDayTotalsParams {
	return gen.EntryDayTotalsParams{
		UserID:      userID,
		Kind:        nonEmpty(string(f.Kind)),
		CategoryIds: f.CategoryIDs,
		VendorID:    vendorRef(f.VendorID),
		FromDate:    dateRef(f.From),
		ToDate:      dateRef(f.To),
		RefundsOnly: f.RefundsOnly,
		Pattern:     containing(f.Text),
		Number:      nonEmpty(f.number()),
	}
}

func containing(text string) *string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	pattern := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(text) + "%"

	return &pattern
}

func dateRef(d time.Time) *time.Time {
	if d.IsZero() {
		return nil
	}

	return &d
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

func (p *Postgres) EarliestEntryDate(ctx context.Context) (time.Time, bool, error) {
	d, err := p.q.EarliestEntryDate(ctx)

	return foundDate(d, err)
}

func (p *Postgres) FirstEntryDate(ctx context.Context, userID uuid.UUID) (time.Time, bool, error) {
	d, err := p.q.FirstEntryDate(ctx, userID)

	return foundDate(d, err)
}

func foundDate(d time.Time, err error) (time.Time, bool, error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return time.Time{}, false, nil
	case err != nil:
		return time.Time{}, false, fmt.Errorf("entry: select earliest entry date: %w", err)
	}

	return d, true, nil
}

func vendorRef(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}

	return &id
}

func isCategoryViolation(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)

	return ok && pgErr.Code == foreignKeyViolation && pgErr.ConstraintName == categoryForeignKey
}

func fromRow(r gen.EntriesRow) Entry {
	e := Entry{
		ID: r.ID, Kind: category.Kind(r.Kind), Amount: r.Amount, Currency: r.Currency, CategoryID: r.CategoryID,
		CategoryName: r.CategoryName, EntryDate: r.EntryDate, Note: r.Note, CreatedAt: r.CreatedAt,
	}

	if r.VendorID != nil && r.VendorName != nil {
		e.VendorID, e.VendorName = *r.VendorID, *r.VendorName
	}

	return e
}
