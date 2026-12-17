package settings_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/platform/db/dbtest"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestSettingsAreReadBackForTheirUser(t *testing.T) {
	d := dbtest.Open(t)
	repo := settings.NewPostgres(d.Queries())
	user := dbtest.NewUser(t, d.Queries())
	want := settings.Settings{PrimaryCurrency: "EUR", TimeZone: "Europe/Vienna"}

	if err := repo.Create(t.Context(), user, want); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.Get(t.Context(), user)
	if err != nil || got != want {
		t.Errorf("Get = %+v, %v; want %+v", got, err, want)
	}
}

func TestOneUserNeverReadsAnotherUsersSettings(t *testing.T) {
	d := dbtest.Open(t)
	repo := settings.NewPostgres(d.Queries())
	a, b := dbtest.NewUser(t, d.Queries()), dbtest.NewUser(t, d.Queries())

	if err := repo.Create(t.Context(), a, settings.Defaults()); err != nil {
		t.Fatalf("Create for A: %v", err)
	}

	if _, err := repo.Get(t.Context(), b); !errors.Is(err, settings.ErrNotFound) {
		t.Errorf("B's Get with only A's settings stored = %v, want ErrNotFound", err)
	}

	bs := settings.Settings{PrimaryCurrency: "USD", TimeZone: "America/New_York"}
	if err := repo.Create(t.Context(), b, bs); err != nil {
		t.Fatalf("Create for B: %v", err)
	}

	if got, _ := repo.Get(t.Context(), b); got != bs {
		t.Errorf("B reads %+v, want B's own %+v", got, bs)
	}

	if got, _ := repo.Get(t.Context(), a); got != settings.Defaults() {
		t.Errorf("A reads %+v, want A's own %+v", got, settings.Defaults())
	}
}

func TestUpdateChangesOnlyTheFieldsSentAndOnlyForThatUser(t *testing.T) {
	d := dbtest.Open(t)
	repo := settings.NewPostgres(d.Queries())
	a, b := dbtest.NewUser(t, d.Queries()), dbtest.NewUser(t, d.Queries())

	for _, user := range []uuid.UUID{a, b} {
		if err := repo.Create(t.Context(), user, settings.Defaults()); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	for _, step := range []struct {
		change settings.Change
		want   settings.Settings
	}{
		{settings.Change{PrimaryCurrency: new("EUR")}, settings.Settings{PrimaryCurrency: "EUR", TimeZone: "Europe/Belgrade"}},
		{settings.Change{TimeZone: new("Europe/Vienna")}, settings.Settings{PrimaryCurrency: "EUR", TimeZone: "Europe/Vienna"}},
		{settings.Change{}, settings.Settings{PrimaryCurrency: "EUR", TimeZone: "Europe/Vienna"}},
	} {
		if got, err := repo.Update(t.Context(), b, step.change); err != nil || got != step.want {
			t.Errorf("Update = %+v, %v; want %+v", got, err, step.want)
		}

		if got, err := repo.Get(t.Context(), b); err != nil || got != step.want {
			t.Errorf("B reads %+v, %v; want %+v", got, err, step.want)
		}
	}

	if got, err := repo.Get(t.Context(), a); err != nil || got != settings.Defaults() {
		t.Errorf("A reads %+v, %v after B's changes; want A's own %+v", got, err, settings.Defaults())
	}
}
