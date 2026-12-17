package entry_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

func TestAnExportIsNamedByTodayInTheUsersOwnTimeZone(t *testing.T) {
	svc := entry.NewService(entry.Deps{
		Repo:     newFakeRepo(),
		Settings: fakeSettings{settings.Settings{PrimaryCurrency: "RSD", TimeZone: "America/New_York"}},
		Rates:    &fakeRates{currencies: supported()},
		// 23:59:59 on 28 February in New York.
		Now: func() time.Time { return time.Date(2026, 3, 1, 4, 59, 59, 0, time.UTC) },
	})

	got, err := svc.Export(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "")
	if want := "spendulum-entries-2026-02-28.csv"; err != nil || got.Name != want {
		t.Errorf("Export is named %q, %v; want %q", got.Name, err, want)
	}
}
