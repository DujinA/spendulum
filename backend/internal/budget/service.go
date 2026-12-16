package budget

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/settings"
)

type Repository interface {
	// Versions are newest first.
	Versions(ctx context.Context, userID, categoryID uuid.UUID) ([]Version, error)
	TargetsInMonth(ctx context.Context, userID uuid.UUID, month time.Time) (map[uuid.UUID]Target, error)
	// Save replaces the version that starts in the same month.
	Save(ctx context.Context, userID, categoryID uuid.UUID, v Version) error
	DeleteFrom(ctx context.Context, userID, categoryID uuid.UUID, month time.Time) error
}

type Transactor interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Settings interface {
	Get(ctx context.Context, userID uuid.UUID) (settings.Settings, error)
}

type Currencies interface {
	Supports(ctx context.Context, code string) (bool, error)
}

type Deps struct {
	Repo       Repository
	Tx         Transactor
	Settings   Settings
	Currencies Currencies
	Now        func() time.Time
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

func (s *Service) Versions(ctx context.Context, userID, categoryID uuid.UUID) ([]Version, error) {
	return s.d.Repo.Versions(ctx, userID, categoryID) //nolint:wrapcheck // ErrCategoryNotFound must reach the caller as is
}

// TargetsInMonth answers each category's target in the month, leaving out the categories that have none.
func (s *Service) TargetsInMonth(ctx context.Context, userID uuid.UUID, month time.Time) (map[uuid.UUID]Target, error) {
	return s.d.Repo.TargetsInMonth(ctx, userID, month) //nolint:wrapcheck // the repository already says what failed
}

func (s *Service) Set(ctx context.Context, userID, categoryID uuid.UUID, month time.Time, t Target) error {
	if err := t.check(); err != nil {
		return err
	}

	if err := s.acceptCurrency(ctx, userID, t.Currency); err != nil {
		return err
	}

	return s.d.Repo.Save(ctx, userID, categoryID, Version{StartMonth: month, Target: &t}) //nolint:wrapcheck // ErrCategoryNotFound must reach the caller as is
}

// acceptCurrency takes the primary currency too, which needs no rate even before the first sync.
func (s *Service) acceptCurrency(ctx context.Context, userID uuid.UUID, code string) error {
	ok, err := s.d.Currencies.Supports(ctx, code)
	if err != nil {
		return fmt.Errorf("budget: supported currencies: %w", err)
	}

	if ok {
		return nil
	}

	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("budget: read settings: %w", err)
	}

	if code != st.PrimaryCurrency {
		return ErrUnknownCurrency
	}

	return nil
}

// End removes the versions from month on too, so none of them brings the target back.
func (s *Service) End(ctx context.Context, userID, categoryID uuid.UUID, month time.Time) error {
	err := s.d.Tx.InTx(ctx, func(ctx context.Context) error {
		versions, err := s.d.Repo.Versions(ctx, userID, categoryID)
		if err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		if !hasTargetFrom(versions, month) {
			return nil
		}

		if err := s.d.Repo.DeleteFrom(ctx, userID, categoryID, month); err != nil {
			return err //nolint:wrapcheck // wrapped below
		}

		return s.d.Repo.Save(ctx, userID, categoryID, Version{StartMonth: month})
	})
	if err != nil {
		return fmt.Errorf("budget: end target: %w", err)
	}

	return nil
}

// EndNow ends the target from the current month in the user's time zone.
func (s *Service) EndNow(ctx context.Context, userID, categoryID uuid.UUID) error {
	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("budget: read settings: %w", err)
	}

	zone, err := time.LoadLocation(st.TimeZone)
	if err != nil {
		return fmt.Errorf("budget: load time zone: %w", err)
	}

	now := s.d.Now().In(zone)

	return s.End(ctx, userID, categoryID, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC))
}
