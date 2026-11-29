package entry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/settings"
)

type Repository interface {
	// Create answers ErrUnknownCategory when the user has no category with that id and kind.
	Create(ctx context.Context, userID uuid.UUID, e Entry) error
	// Update stores e's amount, category, vendor, entry date and note; ErrNotFound when the entry is deleted.
	Update(ctx context.Context, userID uuid.UUID, e Entry) error
	// Delete keeps the time of the first delete; deleting a deleted entry is no error.
	Delete(ctx context.Context, userID, id uuid.UUID, at time.Time) error
	Restore(ctx context.Context, userID, id uuid.UUID) error
	// ReplaceVendor gives every entry with the vendor from, deleted ones too, the vendor to.
	ReplaceVendor(ctx context.Context, userID, from, to uuid.UUID) error
	Get(ctx context.Context, userID, id uuid.UUID) (Entry, error)
	List(ctx context.Context, userID uuid.UUID, f Filter, after *Cursor, limit int) ([]Entry, error)
	// Totals answers one Total per kind and currency that f matches, expense first, each kind by currency code.
	Totals(ctx context.Context, userID uuid.UUID, f Filter) ([]Total, error)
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

type Deps struct {
	Repo     Repository
	Keys     Keys
	Vendors  Vendors
	Tx       Transactor
	Settings Settings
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

	id, err := uuid.NewV7()
	if err != nil {
		return Entry{}, fmt.Errorf("entry: new id: %w", err)
	}

	now := s.d.Now()
	hash := n.fingerprint()
	e := Entry{
		ID: id, Kind: n.Kind, Amount: n.Amount, Currency: st.PrimaryCurrency,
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

// Update edits the entry in place: its kind, currency and creation time stay as recorded.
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
func (s *Service) List(ctx context.Context, userID uuid.UUID, f Filter, after *Cursor, limit int) (Page, error) {
	if err := f.check(); err != nil {
		return Page{}, err
	}

	entries, err := s.d.Repo.List(ctx, userID, f, after, limit+1)
	if err != nil {
		return Page{}, fmt.Errorf("entry: list: %w", err)
	}

	if len(entries) <= limit {
		return Page{Entries: entries}, nil
	}

	last := entries[limit-1]

	return Page{
		Entries: entries[:limit],
		Next:    &Cursor{EntryDate: last.EntryDate, CreatedAt: last.CreatedAt, ID: last.ID},
	}, nil
}

// Summarize counts the entries f matches and sums their amounts as typed per kind and currency (#36 converts them).
func (s *Service) Summarize(ctx context.Context, userID uuid.UUID, f Filter) (Summary, error) {
	if err := f.check(); err != nil {
		return Summary{}, err
	}

	totals, err := s.d.Repo.Totals(ctx, userID, f)
	if err != nil {
		return Summary{}, fmt.Errorf("entry: totals: %w", err)
	}

	sum := Summary{Totals: totals}
	for _, t := range totals {
		sum.Count += t.Count
	}

	return sum, nil
}

// EarliestEntryDate is the earliest entry date of any user, for the exchange-rate backfill (#35).
func (s *Service) EarliestEntryDate(ctx context.Context) (time.Time, bool, error) {
	return s.d.Repo.EarliestEntryDate(ctx) //nolint:wrapcheck // the repository already says what failed
}
