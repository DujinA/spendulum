package settings

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

type Repository interface {
	Create(ctx context.Context, userID uuid.UUID, s Settings) error
	Get(ctx context.Context, userID uuid.UUID) (Settings, error)
	Update(ctx context.Context, userID uuid.UUID, c Change) (Settings, error)
}

type Currencies interface {
	Supports(ctx context.Context, code string) (bool, error)
}

type Deps struct {
	Repo       Repository
	Currencies Currencies
}

type Service struct {
	d Deps
}

func NewService(d Deps) *Service {
	return &Service{d: d}
}

func (s *Service) Get(ctx context.Context, userID uuid.UUID) (Settings, error) {
	return s.d.Repo.Get(ctx, userID) //nolint:wrapcheck // the repository already says what failed
}

func (s *Service) CreateDefaults(ctx context.Context, userID uuid.UUID) error {
	if err := s.d.Repo.Create(ctx, userID, Defaults()); err != nil {
		return fmt.Errorf("settings: create defaults: %w", err)
	}

	return nil
}

func (s *Service) Update(ctx context.Context, userID uuid.UUID, c Change) (Settings, error) {
	if c.TimeZone != nil {
		if err := checkTimeZone(*c.TimeZone); err != nil {
			return Settings{}, err
		}
	}

	if c.PrimaryCurrency != nil {
		if err := s.acceptCurrency(ctx, userID, *c.PrimaryCurrency); err != nil {
			return Settings{}, err
		}
	}

	return s.d.Repo.Update(ctx, userID, c) //nolint:wrapcheck // the repository already says what failed
}

// acceptCurrency also takes the current primary currency, which the supported list lacks before the first sync.
func (s *Service) acceptCurrency(ctx context.Context, userID uuid.UUID, code string) error {
	ok, err := s.d.Currencies.Supports(ctx, code)
	if err != nil {
		return fmt.Errorf("settings: supported currencies: %w", err)
	}

	if ok {
		return nil
	}

	current, err := s.Get(ctx, userID)
	if err != nil {
		return err
	}

	if code != current.PrimaryCurrency {
		return ErrUnknownCurrency
	}

	return nil
}
