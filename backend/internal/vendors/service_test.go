package vendors_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/platform/db/dbtest"
	"github.com/DujinA/spendulum/backend/internal/vendors"
)

// failingDelete is the real repository, except that deleting a vendor fails after everything before it ran.
type failingDelete struct {
	*vendors.Postgres
}

var errDeleteFailed = errors.New("delete failed")

func (failingDelete) Delete(context.Context, uuid.UUID, uuid.UUID) error { return errDeleteFailed }

func TestAMergeThatFailsPartWayMovesNoEntryAndKeepsTheVendor(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	groceries := f.category(t, user, category.Expense, "Groceries")
	maxy := f.use(t, user, "Maxy")
	maxi := f.use(t, user, "Maxi")
	at := time.Date(2026, 3, 5, 8, 0, 0, 0, time.UTC)

	f.entry(t, user, fakeEntry{category.Expense, groceries, maxy, "RSD", "2026-03-01", at})
	f.entry(t, user, fakeEntry{category.Expense, groceries, maxi, "RSD", "2026-03-01", at})

	entries := entry.NewService(entry.Deps{Repo: entry.NewPostgres(f.d.Queries())})
	svc := vendors.NewService(vendors.Deps{Repo: failingDelete{f.repo}, Tx: f.d, MoveEntries: entries.ReplaceVendor})
	if err := svc.Merge(t.Context(), user, maxy, maxi); !errors.Is(err, errDeleteFailed) {
		t.Fatalf("Merge = %v, want the delete's error", err)
	}

	got := f.list(t, user, category.Expense)
	if got["Maxy"].UseCount != 1 || got["Maxi"].UseCount != 1 {
		t.Errorf("after the failed merge Maxy has %d uses and Maxi %d, want 1 each", got["Maxy"].UseCount, got["Maxi"].UseCount)
	}
}
