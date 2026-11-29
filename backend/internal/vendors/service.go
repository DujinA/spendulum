package vendors

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/platform/namekey"
)

type Repository interface {
	// List answers every vendor of the user, archived or not, with its use for entries of the kind, or of either kind for "".
	List(ctx context.Context, userID uuid.UUID, kind category.Kind) ([]Vendor, error)
	// Use answers the id of the user's vendor with v's key, unarchived, and creates v when there is none.
	Use(ctx context.Context, userID uuid.UUID, v Vendor) (uuid.UUID, error)
	// Get answers the vendor with its use count of either kind, or ErrNotFound.
	Get(ctx context.Context, userID, id uuid.UUID) (Vendor, error)
	ByKey(ctx context.Context, userID uuid.UUID, key string) (Vendor, error)
	// Update writes name, key and archived; it answers ErrNotFound, or errNameTaken when another vendor has the key.
	Update(ctx context.Context, userID uuid.UUID, v Vendor) error
	// Delete answers ErrInUse while any entry, a deleted one too, has the vendor.
	Delete(ctx context.Context, userID, id uuid.UUID) error
}

type Transactor interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

var errNameTaken = errors.New("vendors: name taken")

type Deps struct {
	Repo Repository
	Tx   Transactor
	// MoveEntries is the entry service's ReplaceVendor; a func, so wiring can close over the entry service, which needs this one first.
	MoveEntries func(ctx context.Context, userID, from, to uuid.UUID) error
}

type Service struct {
	d Deps
}

func NewService(d Deps) *Service {
	return &Service{d: d}
}

func (s *Service) Search(ctx context.Context, userID uuid.UUID, kind category.Kind, name string, includeArchived bool) (Matches, error) {
	all, err := s.d.Repo.List(ctx, userID, kind)
	if err != nil {
		return Matches{}, fmt.Errorf("vendors: list: %w", err)
	}

	return Search(all, name, includeArchived), nil
}

// Use answers the vendor an entry names: the one with the name's key, which it unarchives, or a new one.
func (s *Service) Use(ctx context.Context, userID uuid.UUID, name string) (uuid.UUID, error) {
	name = strings.TrimSpace(name)

	key := namekey.Of(name)
	if key == "" {
		return uuid.Nil, ErrBlankName
	}

	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("vendors: new id: %w", err)
	}

	return s.d.Repo.Use(ctx, userID, Vendor{ID: id, Name: name, Key: key}) //nolint:wrapcheck // the repository already says what failed
}

// Update renames, archives or unarchives the vendor; its entries name it by id, so they follow a rename.
func (s *Service) Update(ctx context.Context, userID, id uuid.UUID, ch Change) (Vendor, error) {
	v, err := s.d.Repo.Get(ctx, userID, id)
	if err != nil {
		return Vendor{}, err //nolint:wrapcheck // ErrNotFound must reach the caller as is
	}

	v, err = v.with(ch)
	if err != nil {
		return Vendor{}, err
	}

	err = s.d.Repo.Update(ctx, userID, v)

	switch {
	case errors.Is(err, errNameTaken):
		return Vendor{}, s.nameTakenBy(ctx, userID, v.Key)
	case err != nil:
		return Vendor{}, err //nolint:wrapcheck // ErrNotFound must reach the caller as is
	}

	return v, nil
}

func (s *Service) nameTakenBy(ctx context.Context, userID uuid.UUID, key string) error {
	holder, err := s.d.Repo.ByKey(ctx, userID, key)
	if err != nil {
		return fmt.Errorf("vendors: read the vendor with the same key: %w", err)
	}

	return NameTakenError{Vendor: holder}
}

func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	return s.d.Repo.Delete(ctx, userID, id) //nolint:wrapcheck // ErrNotFound and ErrInUse must reach the caller as is
}

// Merge folds the vendor into the survivor in one transaction: the survivor takes every entry, deleted ones too, and the vendor stops existing.
func (s *Service) Merge(ctx context.Context, userID, id, survivorID uuid.UUID) error {
	err := s.d.Tx.InTx(ctx, func(ctx context.Context) error {
		// Another user's vendor answers ErrNotFound before any rule, so it never shows it exists.
		for _, v := range []uuid.UUID{id, survivorID} {
			if _, err := s.d.Repo.Get(ctx, userID, v); err != nil {
				return err //nolint:wrapcheck // ErrNotFound must reach the caller as is
			}
		}

		if id == survivorID {
			return ErrMergeIntoItself
		}

		if err := s.d.MoveEntries(ctx, userID, id, survivorID); err != nil {
			return err
		}

		return s.d.Repo.Delete(ctx, userID, id)
	})

	switch {
	case errors.Is(err, ErrNotFound):
		return ErrNotFound
	case errors.Is(err, ErrMergeIntoItself):
		return ErrMergeIntoItself
	case err != nil:
		return fmt.Errorf("vendors: merge: %w", err)
	}

	return nil
}
