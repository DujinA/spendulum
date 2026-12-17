package entry

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/fx"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

type Repository interface {
	Create(ctx context.Context, userID uuid.UUID, e Entry) error
	Update(ctx context.Context, userID uuid.UUID, e Entry) error
	// Delete keeps the time of the first delete; deleting a deleted entry is no error.
	Delete(ctx context.Context, userID, id uuid.UUID, at time.Time) error
	Restore(ctx context.Context, userID, id uuid.UUID) error
	// ReplaceVendor gives every entry with the vendor from, deleted ones too, the vendor to.
	ReplaceVendor(ctx context.Context, userID, from, to uuid.UUID) error
	Get(ctx context.Context, userID, id uuid.UUID) (Entry, error)
	List(ctx context.Context, userID uuid.UUID, f Filter, after *Cursor, limit int) ([]Entry, error)
	DayTotals(ctx context.Context, userID uuid.UUID, f Filter) ([]DayTotal, error)
	RecentCurrencies(ctx context.Context, userID uuid.UUID, limit int) ([]string, error)
	Dates
}

type Dates interface {
	FirstEntryDate(ctx context.Context, userID uuid.UUID) (time.Time, bool, error)
	// EarliestEntryDate is the earliest of any user, deleted entries included.
	EarliestEntryDate(ctx context.Context) (time.Time, bool, error)
}

type Keys interface {
	DeleteExpiredKeys(ctx context.Context, userID uuid.UUID, createdBefore time.Time) error
	ClaimKey(ctx context.Context, userID uuid.UUID, key string, requestHash []byte, entryID uuid.UUID, at time.Time) (bool, error)
	Key(ctx context.Context, userID uuid.UUID, key string) (requestHash []byte, entryID uuid.UUID, err error)
}

type Vendors interface {
	Use(ctx context.Context, userID uuid.UUID, name string) (uuid.UUID, error)
}

type Transactor interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Settings interface {
	Get(ctx context.Context, userID uuid.UUID) (settings.Settings, error)
}

type Rates interface {
	Supports(ctx context.Context, code string) (bool, error)
	Book(ctx context.Context, currencies []string, from, to time.Time) (*fx.RateBook, error)
}

type Deps struct {
	Repo     Repository
	Keys     Keys
	Vendors  Vendors
	Tx       Transactor
	Settings Settings
	Rates    Rates
	Now      func() time.Time
}

type Service struct {
	d Deps
}

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}

	return &Service{d: d}
}

var errKeyHeld = errors.New("entry: idempotency key already held")

func (s *Service) Create(ctx context.Context, userID uuid.UUID, key string, n NewEntry) (Entry, error) {
	n, err := n.normalized()
	if err != nil {
		return Entry{}, err
	}

	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return Entry{}, fmt.Errorf("entry: read settings: %w", err)
	}

	if err := s.acceptNewEntryCurrency(ctx, n.Currency, st.PrimaryCurrency); err != nil {
		return Entry{}, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return Entry{}, fmt.Errorf("entry: new id: %w", err)
	}

	now := s.d.Now()
	hash := n.fingerprint()
	e := Entry{
		ID: id, Kind: n.Kind, Amount: n.Amount, Currency: cmp.Or(n.Currency, st.PrimaryCurrency),
		CategoryID: n.CategoryID, EntryDate: n.EntryDate, Note: n.Note, CreatedAt: now,
	}

	// Inserting before claiming the key lets a concurrent retry wait on the key, then roll back its own insert.
	err = s.d.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.d.Keys.DeleteExpiredKeys(ctx, userID, now.Add(-KeyLifetime)); err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		if n.VendorName != "" {
			vendorID, err := s.d.Vendors.Use(ctx, userID, n.VendorName)
			if err != nil {
				return err //nolint:wrapcheck // wrapped below
			}

			e.VendorID = vendorID
		}

		if err := s.d.Repo.Create(ctx, userID, e); err != nil {
			return err //nolint:wrapcheck // ErrUnknownCategory must reach the caller as is
		}

		claimed, err := s.d.Keys.ClaimKey(ctx, userID, key, hash, id, now)

		switch {
		case err != nil:
			return err //nolint:wrapcheck // wrapped below
		case !claimed:
			return errKeyHeld
		}

		return nil
	})

	switch {
	case errors.Is(err, errKeyHeld):
		return s.replay(ctx, userID, key, hash)
	case err != nil:
		return Entry{}, fmt.Errorf("entry: create: %w", err)
	}

	return s.Get(ctx, userID, id)
}

func (s *Service) replay(ctx context.Context, userID uuid.UUID, key string, hash []byte) (Entry, error) {
	held, entryID, err := s.d.Keys.Key(ctx, userID, key)
	if err != nil {
		return Entry{}, fmt.Errorf("entry: read idempotency key: %w", err)
	}

	if !bytes.Equal(held, hash) {
		return Entry{}, ErrKeyReused
	}

	e, err := s.Get(ctx, userID, entryID)
	if errors.Is(err, ErrNotFound) {
		return Entry{}, ErrKeyEntryDeleted
	}

	return e, err
}

func (s *Service) Update(ctx context.Context, userID, id uuid.UUID, c Change) (Entry, error) {
	err := s.d.Tx.InTx(ctx, func(ctx context.Context) error {
		e, err := s.d.Repo.Get(ctx, userID, id)
		if err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		c, err := c.normalized(e.Kind)
		if err != nil {
			return err
		}

		e.Amount, e.CategoryID, e.EntryDate, e.Note = c.Amount, c.CategoryID, c.EntryDate, c.Note

		if c.Currency != "" && c.Currency != e.Currency {
			if err := s.acceptCurrency(ctx, userID, c.Currency, ErrUnknownCurrency); err != nil {
				return err
			}

			e.Currency = c.Currency
		}

		// The entry's own vendor is kept as it is, so an edit of other fields never unarchives it.
		switch {
		case c.VendorName == "":
			e.VendorID = uuid.Nil
		case c.VendorName != e.VendorName:
			if e.VendorID, err = s.d.Vendors.Use(ctx, userID, c.VendorName); err != nil {
				return err //nolint:wrapcheck // wrapped below
			}
		}

		return s.d.Repo.Update(ctx, userID, e)
	})
	if err != nil {
		return Entry{}, fmt.Errorf("entry: update: %w", err)
	}

	return s.Get(ctx, userID, id)
}

func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	if err := s.d.Repo.Delete(ctx, userID, id, s.d.Now()); err != nil {
		return fmt.Errorf("entry: delete: %w", err)
	}

	return nil
}

func (s *Service) Restore(ctx context.Context, userID, id uuid.UUID) (Entry, error) {
	if err := s.d.Repo.Restore(ctx, userID, id); err != nil {
		return Entry{}, fmt.Errorf("entry: restore: %w", err)
	}

	return s.Get(ctx, userID, id)
}

func (s *Service) ReplaceVendor(ctx context.Context, userID, from, to uuid.UUID) error {
	if err := s.d.Repo.ReplaceVendor(ctx, userID, from, to); err != nil {
		return fmt.Errorf("entry: replace vendor: %w", err)
	}

	return nil
}

func (s *Service) Get(ctx context.Context, userID, id uuid.UUID) (Entry, error) {
	return s.d.Repo.Get(ctx, userID, id) //nolint:wrapcheck // ErrNotFound must reach the caller as is
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, f Filter, display string, after *Cursor, limit int) (Page, error) {
	if err := f.check(); err != nil {
		return Page{}, err
	}

	entries, err := s.d.Repo.List(ctx, userID, f, after, limit+1)
	if err != nil {
		return Page{}, fmt.Errorf("entry: list: %w", err)
	}

	page := Page{Entries: entries}

	if len(entries) > limit {
		last := entries[limit-1]
		page = Page{Entries: entries[:limit], Next: &Cursor{EntryDate: last.EntryDate, CreatedAt: last.CreatedAt, ID: last.ID}}
	}

	if display == "" {
		return page, nil
	}

	if _, err := s.convert(ctx, userID, page.Entries, display); err != nil {
		return Page{}, err
	}

	return page, nil
}

// convert sets the converted amount of each entry that has a rate, and answers the rates it used.
func (s *Service) convert(ctx context.Context, userID uuid.UUID, entries []Entry, display string) (*fx.RateBook, error) {
	currencies, dates := make([]string, len(entries), len(entries)+1), make([]time.Time, len(entries))
	for i, e := range entries {
		currencies[i], dates[i] = e.Currency, e.EntryDate
	}

	book, err := s.book(ctx, userID, display, append(currencies, display), dates)
	if err != nil {
		return nil, err
	}

	for i, e := range entries {
		c, ok, err := converted(book, e, display)
		if err != nil {
			return nil, err
		}

		if ok {
			entries[i].Converted = &c
		}
	}

	return book, nil
}

// Export converts into the primary currency when the display currency is empty.
func (s *Service) Export(ctx context.Context, userID uuid.UUID, f Filter, display string) (File, error) {
	if err := f.check(); err != nil {
		return File{}, err
	}

	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return File{}, fmt.Errorf("entry: read settings: %w", err)
	}

	zone, err := time.LoadLocation(st.TimeZone)
	if err != nil {
		return File{}, fmt.Errorf("entry: time zone: %w", err)
	}

	// One statement, not page by page, so an edit meanwhile never skips or repeats an entry.
	entries, err := s.d.Repo.List(ctx, userID, f, nil, math.MaxInt32)
	if err != nil {
		return File{}, fmt.Errorf("entry: export: %w", err)
	}

	book, err := s.convert(ctx, userID, entries, cmp.Or(display, st.PrimaryCurrency))
	if err != nil {
		return File{}, err
	}

	return File{
		Name:    "spendulum-entries-" + s.d.Now().In(zone).Format(time.DateOnly) + ".csv",
		Content: toCSV(entries, book),
	}, nil
}

func (s *Service) Summarize(ctx context.Context, userID uuid.UUID, f Filter, display string) (Summary, error) {
	if err := f.check(); err != nil {
		return Summary{}, err
	}

	days, err := s.d.Repo.DayTotals(ctx, userID, f)
	if err != nil {
		return Summary{}, fmt.Errorf("entry: totals: %w", err)
	}

	sum := Summary{Totals: typedTotals(days)}

	for _, d := range days {
		sum.Count += d.Count
	}

	if display == "" {
		return sum, nil
	}

	converted, err := s.convertDays(ctx, userID, days, display)
	if err != nil {
		return Summary{}, err
	}

	if sum.DisplayTotals, err = displayTotals(converted, display); err != nil {
		return Summary{}, err
	}

	return sum, nil
}

// ConvertedDays totals the period's entries per category, currency and entry date, each total converted at its own date's rate.
func (s *Service) ConvertedDays(ctx context.Context, userID uuid.UUID, from, to time.Time, display string) ([]ConvertedDay, error) {
	days, err := s.d.Repo.DayTotals(ctx, userID, Filter{From: from, To: to})
	if err != nil {
		return nil, fmt.Errorf("entry: totals: %w", err)
	}

	return s.convertDays(ctx, userID, days, display)
}

func (s *Service) convertDays(ctx context.Context, userID uuid.UUID, days []DayTotal, display string) ([]ConvertedDay, error) {
	currencies, dates := make([]string, len(days), len(days)+1), make([]time.Time, len(days))
	for i, d := range days {
		currencies[i], dates[i] = d.Currency, d.EntryDate
	}

	book, err := s.book(ctx, userID, display, append(currencies, display), dates)
	if err != nil {
		return nil, err
	}

	return convertDays(book, days, display)
}

func (s *Service) RecentCurrencies(ctx context.Context, userID uuid.UUID) ([]string, error) {
	codes, err := s.d.Repo.RecentCurrencies(ctx, userID, recentCurrencyLimit)
	if err != nil {
		return nil, fmt.Errorf("entry: recent currencies: %w", err)
	}

	return codes, nil
}

const recentCurrencyLimit = 5

func (s *Service) book(ctx context.Context, userID uuid.UUID, display string, currencies []string, dates []time.Time) (*fx.RateBook, error) {
	var from, to time.Time
	if len(dates) > 0 {
		from, to = slices.MinFunc(dates, time.Time.Compare), slices.MaxFunc(dates, time.Time.Compare)
	}

	slices.Sort(currencies)

	book, err := s.d.Rates.Book(ctx, slices.Compact(currencies), from, to)
	if err != nil {
		return nil, fmt.Errorf("entry: load rates: %w", err)
	}

	if book.Supports(display) {
		return book, nil
	}

	if err := s.acceptPrimary(ctx, userID, display, ErrUnknownDisplayCurrency); err != nil {
		return nil, err
	}

	return book, nil
}

// acceptNewEntryCurrency leaves the request as sent, so its fingerprint never depends on the primary currency at the time.
func (s *Service) acceptNewEntryCurrency(ctx context.Context, code, primary string) error {
	if code == "" || code == primary {
		return nil
	}

	ok, err := s.supports(ctx, code)

	switch {
	case err != nil:
		return err
	case !ok:
		return ErrUnknownCurrency
	}

	return nil
}

func (s *Service) supports(ctx context.Context, code string) (bool, error) {
	ok, err := s.d.Rates.Supports(ctx, code)
	if err != nil {
		return false, fmt.Errorf("entry: supported currencies: %w", err)
	}

	return ok, nil
}

func (s *Service) acceptCurrency(ctx context.Context, userID uuid.UUID, code string, refused RuleError) error {
	ok, err := s.supports(ctx, code)
	if err != nil || ok {
		return err
	}

	return s.acceptPrimary(ctx, userID, code, refused)
}

// acceptPrimary answers refused unless the currency is the primary one, which needs no rate even before the first sync.
func (s *Service) acceptPrimary(ctx context.Context, userID uuid.UUID, code string, refused RuleError) error {
	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("entry: read settings: %w", err)
	}

	if code != st.PrimaryCurrency {
		return refused
	}

	return nil
}

func (s *Service) EarliestEntryDate(ctx context.Context) (time.Time, bool, error) {
	return s.d.Repo.EarliestEntryDate(ctx) //nolint:wrapcheck // the repository already says what failed
}

func (s *Service) FirstEntryDate(ctx context.Context, userID uuid.UUID) (time.Time, bool, error) {
	return s.d.Repo.FirstEntryDate(ctx, userID) //nolint:wrapcheck // the repository already says what failed
}
