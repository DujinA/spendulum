package entry

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/fx"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

type Repository interface {
	// Create answers ErrUnknownCategory when the user has no category with that id and kind.
	Create(ctx context.Context, userID uuid.UUID, e Entry) error
	// Update stores e's amount, currency, category, vendor, entry date and note; ErrNotFound when the entry is deleted.
	Update(ctx context.Context, userID uuid.UUID, e Entry) error
	// Delete keeps the time of the first delete; deleting a deleted entry is no error.
	Delete(ctx context.Context, userID, id uuid.UUID, at time.Time) error
	Restore(ctx context.Context, userID, id uuid.UUID) error
	// ReplaceVendor gives every entry with the vendor from, deleted ones too, the vendor to.
	ReplaceVendor(ctx context.Context, userID, from, to uuid.UUID) error
	Get(ctx context.Context, userID, id uuid.UUID) (Entry, error)
	List(ctx context.Context, userID uuid.UUID, f Filter, after *Cursor, limit int) ([]Entry, error)
	// DayTotals answers one DayTotal per kind, currency and entry date that f matches, ordered by them.
	DayTotals(ctx context.Context, userID uuid.UUID, f Filter) ([]DayTotal, error)
	// RecentCurrencies answers the currencies of the user's entries, the one of the latest created entry first.
	RecentCurrencies(ctx context.Context, userID uuid.UUID, limit int) ([]string, error)
	// EarliestEntryDate reads across users; false when there is no entry.
	EarliestEntryDate(ctx context.Context) (time.Time, bool, error)
}

type Keys interface {
	DeleteExpiredKeys(ctx context.Context, userID uuid.UUID, createdBefore time.Time) error
	// ClaimKey answers false when the user already holds the key.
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
	// Currencies lists the currencies the rate provider supports.
	Currencies(ctx context.Context) ([]fx.Currency, error)
	// Book holds the rates that convert amounts in these currencies dated from through to.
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

// Create records the entry once per key: a retry with the same key and request answers the entry the first one created.
func (s *Service) Create(ctx context.Context, userID uuid.UUID, key string, n NewEntry) (Entry, error) {
	n, err := n.normalized()
	if err != nil {
		return Entry{}, err
	}

	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return Entry{}, fmt.Errorf("entry: read settings: %w", err)
	}

	if n.Currency, err = s.otherCurrency(ctx, n.Currency, st.PrimaryCurrency); err != nil {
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

// Update edits the entry in place: its kind and creation time stay as recorded.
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

// Delete hides the entry from every list and report until Restore; deleted entries are never purged.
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

// ReplaceVendor moves every entry of a vendor, deleted ones too, to another vendor, for a vendor merge.
func (s *Service) ReplaceVendor(ctx context.Context, userID, from, to uuid.UUID) error {
	if err := s.d.Repo.ReplaceVendor(ctx, userID, from, to); err != nil {
		return fmt.Errorf("entry: replace vendor: %w", err)
	}

	return nil
}

func (s *Service) Get(ctx context.Context, userID, id uuid.UUID) (Entry, error) {
	return s.d.Repo.Get(ctx, userID, id) //nolint:wrapcheck // ErrNotFound must reach the caller as is
}

// List answers one page of the entries f matches in list order: newest entry date first, then newest created first.
// With a display currency, each entry also has its amount converted at its own entry date's rate.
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

	var (
		currencies = []string{display}
		from, to   time.Time
	)

	// The list is newest entry date first.
	if n := len(page.Entries); n > 0 {
		from, to = page.Entries[n-1].EntryDate, page.Entries[0].EntryDate
	}

	for _, e := range page.Entries {
		currencies = append(currencies, e.Currency)
	}

	book, err := s.book(ctx, userID, display, currencies, from, to)
	if err != nil {
		return Page{}, err
	}

	for i, e := range page.Entries {
		c, ok, err := converted(book, e, display)
		if err != nil {
			return Page{}, err
		}

		if ok {
			page.Entries[i].Converted = &c
		}
	}

	return page, nil
}

// Summarize counts the entries f matches and sums their amounts as typed per kind and currency, and with a display currency also in it.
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

	var (
		currencies = []string{display}
		from, to   time.Time
	)

	for _, d := range days {
		currencies = append(currencies, d.Currency)

		if from.IsZero() || d.EntryDate.Before(from) {
			from = d.EntryDate
		}

		if d.EntryDate.After(to) {
			to = d.EntryDate
		}
	}

	book, err := s.book(ctx, userID, display, currencies, from, to)
	if err != nil {
		return Summary{}, err
	}

	if sum.DisplayTotals, err = displayTotals(book, days, display); err != nil {
		return Summary{}, err
	}

	return sum, nil
}

// RecentCurrencies answers up to 5 currencies of the user's entries, the most recently recorded first.
func (s *Service) RecentCurrencies(ctx context.Context, userID uuid.UUID) ([]string, error) {
	codes, err := s.d.Repo.RecentCurrencies(ctx, userID, recentCurrencies)
	if err != nil {
		return nil, fmt.Errorf("entry: recent currencies: %w", err)
	}

	return codes, nil
}

const recentCurrencies = 5

// book loads the rates for amounts in currencies dated from through to, once the display currency is known to be one amounts may be shown in.
func (s *Service) book(ctx context.Context, userID uuid.UUID, display string, currencies []string, from, to time.Time) (*fx.RateBook, error) {
	slices.Sort(currencies)

	book, err := s.d.Rates.Book(ctx, slices.Compact(currencies), from, to)
	if err != nil {
		return nil, fmt.Errorf("entry: load rates: %w", err)
	}

	if book.Supports(display) {
		return book, nil
	}

	if err := s.acceptCurrency(ctx, userID, display, ErrUnknownDisplayCurrency); err != nil {
		return nil, err
	}

	return book, nil
}

// otherCurrency answers a currency other than the primary one, or empty: naming the primary currency is the same request as naming none, so a retry from an older client still replays.
func (s *Service) otherCurrency(ctx context.Context, code, primary string) (string, error) {
	if code == "" || code == primary {
		return "", nil
	}

	ok, err := s.supported(ctx, code)

	switch {
	case err != nil:
		return "", err
	case !ok:
		return "", ErrUnknownCurrency
	}

	return code, nil
}

func (s *Service) supported(ctx context.Context, code string) (bool, error) {
	cs, err := s.d.Rates.Currencies(ctx)
	if err != nil {
		return false, fmt.Errorf("entry: supported currencies: %w", err)
	}

	return slices.ContainsFunc(cs, func(c fx.Currency) bool { return c.Code == code }), nil
}

// acceptCurrency answers refused unless the rate provider supports the currency or it is the primary currency, which holds before the first sync too.
func (s *Service) acceptCurrency(ctx context.Context, userID uuid.UUID, code string, refused RuleError) error {
	ok, err := s.supported(ctx, code)
	if err != nil || ok {
		return err
	}

	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("entry: read settings: %w", err)
	}

	if code != st.PrimaryCurrency {
		return refused
	}

	return nil
}

// EarliestEntryDate is the earliest entry date of any user, for the exchange-rate backfill (#35).
func (s *Service) EarliestEntryDate(ctx context.Context) (time.Time, bool, error) {
	return s.d.Repo.EarliestEntryDate(ctx) //nolint:wrapcheck // the repository already says what failed
}
