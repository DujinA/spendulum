package settings_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/settings"
)

type fakeRepo struct{ settings.Repository }

func (fakeRepo) Get(context.Context, uuid.UUID) (settings.Settings, error) {
	return settings.Defaults(), nil
}

func (fakeRepo) Update(context.Context, uuid.UUID, settings.Change) (settings.Settings, error) {
	return settings.Settings{}, nil
}

type supported []string

func (s supported) Supports(_ context.Context, code string) (bool, error) {
	return slices.Contains(s, code), nil
}

func TestThePrimaryCurrencyMustBeSupportedOrAlreadyThePrimaryOne(t *testing.T) {
	for name, tc := range map[string]struct {
		supported supported
		code      string
		want      error
	}{
		"supported":                             {supported{"EUR", "RSD"}, "EUR", nil},
		"not supported":                         {supported{"EUR", "RSD"}, "HRK", settings.ErrUnknownCurrency},
		"the same one before the first sync":    {nil, "RSD", nil},
		"another one before the first sync":     {nil, "EUR", settings.ErrUnknownCurrency},
		"the same one the provider has dropped": {supported{"EUR"}, "RSD", nil},
	} {
		t.Run(name, func(t *testing.T) {
			svc := settings.NewService(settings.Deps{Repo: fakeRepo{}, Currencies: tc.supported})

			if _, err := svc.Update(t.Context(), uuid.New(), settings.Change{PrimaryCurrency: &tc.code}); !errors.Is(err, tc.want) {
				t.Errorf("Update = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestTheTimeZoneMustBeAnIANAName(t *testing.T) {
	for zone, want := range map[string]error{
		"Europe/Belgrade":             nil,
		"UTC":                         nil,
		"Asia/Calcutta":               nil, // Chromium lists this alias, not Asia/Kolkata.
		"":                            settings.ErrUnknownTimeZone,
		"Local":                       settings.ErrUnknownTimeZone,
		"localtime":                   settings.ErrUnknownTimeZone,
		"posix/Europe/Belgrade":       settings.ErrUnknownTimeZone,
		"Factory":                     settings.ErrUnknownTimeZone,
		"Europe/Beograd":              settings.ErrUnknownTimeZone,
		"../zoneinfo/Europe/Belgrade": settings.ErrUnknownTimeZone,
	} {
		t.Run(zone, func(t *testing.T) {
			svc := settings.NewService(settings.Deps{Repo: fakeRepo{}})

			if _, err := svc.Update(t.Context(), uuid.New(), settings.Change{TimeZone: &zone}); !errors.Is(err, want) {
				t.Errorf("Update = %v, want %v", err, want)
			}
		})
	}
}
