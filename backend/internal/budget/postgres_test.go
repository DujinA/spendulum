package budget_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/budget"
	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/platform/db"
	"github.com/DujinA/spendulum/backend/internal/platform/db/dbtest"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func month(t *testing.T, yearMonth string) time.Time {
	t.Helper()

	m, err := time.Parse("2006-01", yearMonth)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func newCategory(t *testing.T, d *db.DB, user uuid.UUID, kind category.Kind) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	if err := category.NewPostgres(d.Queries()).Create(t.Context(), user, category.Category{ID: id, Kind: kind, Name: "Other"}); err != nil {
		t.Fatalf("create category: %v", err)
	}

	return id
}

func save(t *testing.T, repo *budget.Postgres, user, categoryID uuid.UUID, startMonth string, target *budget.Target) {
	t.Helper()

	if err := repo.Save(t.Context(), user, categoryID, budget.Version{StartMonth: month(t, startMonth), Target: target}); err != nil {
		t.Fatalf("Save %s: %v", startMonth, err)
	}
}

func TestOneUserNeverReadsOrChangesAnotherUsersTargets(t *testing.T) {
	d := dbtest.Open(t)
	repo := budget.NewPostgres(d.Queries())
	a, b := dbtest.NewUser(t, d.Queries()), dbtest.NewUser(t, d.Queries())
	anas := newCategory(t, d, a, category.Expense)
	target := budget.Target{Amount: 4500000, Currency: "RSD"}
	march := month(t, "2026-03")
	save(t, repo, a, anas, "2026-03", &target)

	if got, err := repo.Versions(t.Context(), b, anas); !errors.Is(err, budget.ErrCategoryNotFound) {
		t.Errorf("B's Versions = %+v, %v; want ErrCategoryNotFound", got, err)
	}

	if got, err := repo.TargetsInMonth(t.Context(), b, march); err != nil || len(got) != 0 {
		t.Errorf("B's TargetsInMonth = %+v, %v; want none of A's", got, err)
	}

	if err := repo.Save(t.Context(), b, anas, budget.Version{StartMonth: march}); !errors.Is(err, budget.ErrCategoryNotFound) {
		t.Errorf("B's Save = %v, want ErrCategoryNotFound", err)
	}

	if err := repo.DeleteAfter(t.Context(), b, anas, month(t, "2026-02")); err != nil {
		t.Errorf("B's DeleteAfter: %v", err)
	}

	got, err := repo.Versions(t.Context(), a, anas)
	if err != nil || len(got) != 1 || !got[0].StartMonth.Equal(march) || got[0].Target == nil || *got[0].Target != target {
		t.Errorf("A's Versions = %+v, %v; want only %+v from March", got, err, target)
	}
}

func TestTheTargetOfAMonthIsTheLatestVersionStartingInOrBeforeItForBothKinds(t *testing.T) {
	d := dbtest.Open(t)
	repo := budget.NewPostgres(d.Queries())
	svc := budget.NewService(budget.Deps{Repo: repo})
	user := dbtest.NewUser(t, d.Queries())
	expense, income := newCategory(t, d, user, category.Expense), newCategory(t, d, user, category.Income)
	newCategory(t, d, dbtest.NewUser(t, d.Queries()), category.Expense)

	save(t, repo, user, expense, "2026-04", &budget.Target{Amount: 45000, Currency: "EUR"})
	save(t, repo, user, expense, "2026-01", &budget.Target{Amount: 4000000, Currency: "RSD"})
	save(t, repo, user, income, "2026-02", &budget.Target{Amount: 0, Currency: "USD"})
	save(t, repo, user, income, "2026-05", nil)

	for startMonth, want := range map[string]map[uuid.UUID]budget.Target{
		"2025-12": {},
		"2026-01": {expense: {Amount: 4000000, Currency: "RSD"}},
		"2026-03": {expense: {Amount: 4000000, Currency: "RSD"}, income: {Amount: 0, Currency: "USD"}},
		"2026-04": {expense: {Amount: 45000, Currency: "EUR"}, income: {Amount: 0, Currency: "USD"}},
		"2026-05": {expense: {Amount: 45000, Currency: "EUR"}},
		"2030-01": {expense: {Amount: 45000, Currency: "EUR"}},
	} {
		t.Run(startMonth, func(t *testing.T) {
			got, err := svc.TargetsInMonth(t.Context(), user, month(t, startMonth))
			if err != nil || !maps.Equal(got, want) {
				t.Errorf("TargetsInMonth = %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

func TestEndingATargetNowFollowsTheStoredTimeZoneAroundAMonthBoundary(t *testing.T) {
	for name, tc := range map[string]struct {
		zone string
		now  time.Time
		want string
	}{
		"already the next month":  {"Europe/Belgrade", time.Date(2026, 3, 31, 22, 30, 0, 0, time.UTC), "2026-04"},
		"still the month in UTC":  {"America/New_York", time.Date(2026, 3, 31, 22, 30, 0, 0, time.UTC), "2026-03"},
		"still the month before":  {"America/New_York", time.Date(2026, 4, 1, 3, 30, 0, 0, time.UTC), "2026-03"},
		"already in the new year": {"Pacific/Auckland", time.Date(2026, 12, 31, 11, 30, 0, 0, time.UTC), "2027-01"},
	} {
		t.Run(name, func(t *testing.T) {
			d := dbtest.Open(t)
			repo := budget.NewPostgres(d.Queries())
			settingsRepo := settings.NewPostgres(d.Queries())
			svc := budget.NewService(budget.Deps{Repo: repo, Tx: d, Settings: settings.NewService(settings.Deps{Repo: settingsRepo}), Now: func() time.Time { return tc.now }})
			user := dbtest.NewUser(t, d.Queries())
			groceries := newCategory(t, d, user, category.Expense)

			if err := settingsRepo.Create(t.Context(), user, settings.Settings{PrimaryCurrency: "RSD", TimeZone: tc.zone}); err != nil {
				t.Fatalf("create settings: %v", err)
			}

			save(t, repo, user, groceries, "2026-01", &budget.Target{Amount: 4000000, Currency: "RSD"})

			if err := svc.EndNow(t.Context(), user, groceries); err != nil {
				t.Fatalf("EndNow: %v", err)
			}

			got, err := svc.Versions(t.Context(), user, groceries)
			if err != nil || len(got) != 2 || !got[0].StartMonth.Equal(month(t, tc.want)) || got[0].Target != nil {
				t.Errorf("Versions = %+v, %v; want no target from %s", got, err, tc.want)
			}
		})
	}
}
