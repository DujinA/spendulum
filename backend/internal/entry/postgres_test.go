package entry_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/platform/db"
	"github.com/DujinA/spendulum/backend/internal/platform/db/dbtest"
	"github.com/DujinA/spendulum/backend/internal/platform/namekey"
	"github.com/DujinA/spendulum/backend/internal/vendors"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

type fixture struct {
	repo *entry.Postgres
	d    *db.DB
}

func newFixture(t *testing.T) fixture {
	t.Helper()

	d := dbtest.Open(t)

	return fixture{repo: entry.NewPostgres(d.Queries()), d: d}
}

func (f fixture) category(t *testing.T, userID uuid.UUID, kind category.Kind, name string) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	if err := category.NewPostgres(f.d.Queries()).Create(t.Context(), userID, category.Category{ID: id, Kind: kind, Name: name}); err != nil {
		t.Fatalf("create category: %v", err)
	}

	return id
}

func (f fixture) entry(t *testing.T, userID, categoryID uuid.UUID, date string, createdAt time.Time) entry.Entry {
	t.Helper()

	e := entry.Entry{
		ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Amount: 1000, Currency: "RSD",
		CategoryID: categoryID, EntryDate: day(t, date), Note: "fake note", CreatedAt: createdAt,
	}
	if err := f.repo.Create(t.Context(), userID, e); err != nil {
		t.Fatalf("Create: %v", err)
	}

	return e
}

func (f fixture) vendor(t *testing.T, userID uuid.UUID, name string) uuid.UUID {
	t.Helper()

	id, err := vendors.NewPostgres(f.d.Queries()).Use(t.Context(), userID, vendors.Vendor{ID: uuid.Must(uuid.NewV7()), Name: name, Key: namekey.Of(name)})
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}

	return id
}

func day(t *testing.T, date string) time.Time {
	t.Helper()

	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

func TestCreatedEntryIsReadBackWithItsCategoryName(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	cat := f.category(t, user, category.Expense, "Groceries")
	created := time.Date(2026, 3, 2, 9, 30, 0, 0, time.UTC)

	want := f.entry(t, user, cat, "2026-03-02", created)

	got, err := f.repo.Get(t.Context(), user, want.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	want.CategoryName = "Groceries"
	if got.ID != want.ID || got.Kind != want.Kind || got.Amount != want.Amount || got.Currency != want.Currency ||
		got.CategoryID != want.CategoryID || got.CategoryName != want.CategoryName || !got.EntryDate.Equal(want.EntryDate) ||
		got.Note != want.Note || !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("Get = %+v, want %+v", got, want)
	}
}

func TestEntriesAreListedNewestEntryDateFirstThenNewestCreatedFirst(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	cat := f.category(t, user, category.Expense, "Groceries")
	at := func(hour int) time.Time { return time.Date(2026, 3, 5, hour, 0, 0, 0, time.UTC) }

	older := f.entry(t, user, cat, "2026-03-01", at(12))
	firstOnTheSecond := f.entry(t, user, cat, "2026-03-02", at(8))
	newest := f.entry(t, user, cat, "2026-03-03", at(7))
	laterOnTheSecond := f.entry(t, user, cat, "2026-03-02", at(9))
	want := []uuid.UUID{newest.ID, laterOnTheSecond.ID, firstOnTheSecond.ID, older.ID}

	all, err := f.repo.List(t.Context(), user, entry.Filter{}, nil, 10)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	assertIDs(t, all, want)

	last := all[1]
	after, err := f.repo.List(t.Context(), user, entry.Filter{}, &entry.Cursor{EntryDate: last.EntryDate, CreatedAt: last.CreatedAt, ID: last.ID}, 10)
	if err != nil {
		t.Fatalf("List after: %v", err)
	}

	assertIDs(t, after, want[2:])
}

func TestOneUserNeverReadsAnotherUsersEntries(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	aEntry := f.entry(t, a, f.category(t, a, category.Expense, "Groceries"), "2026-03-02", time.Now())

	if _, err := f.repo.Get(t.Context(), b, aEntry.ID); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("B's Get of A's entry = %v, want ErrNotFound", err)
	}

	if got, err := f.repo.List(t.Context(), b, entry.Filter{}, nil, 10); err != nil || len(got) != 0 {
		t.Errorf("B's List = %+v, %v; want none of A's entries", got, err)
	}

	bEntry := f.entry(t, b, f.category(t, b, category.Expense, "Groceries"), "2026-03-02", time.Now())

	if got, err := f.repo.List(t.Context(), a, entry.Filter{}, nil, 10); err != nil || len(got) != 1 || got[0].ID != aEntry.ID {
		t.Errorf("A's List = %+v, %v; want only A's entry", got, err)
	}

	if _, err := f.repo.Get(t.Context(), a, bEntry.ID); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("A's Get of B's entry = %v, want ErrNotFound", err)
	}
}

func TestEarliestEntryDateIsTheEarliestOfAnyUser(t *testing.T) {
	f := newFixture(t)
	svc := entry.NewService(entry.Deps{Repo: f.repo})

	if _, ok, err := svc.EarliestEntryDate(t.Context()); ok || err != nil {
		t.Errorf("EarliestEntryDate with no entries = %v, %v; want none", ok, err)
	}

	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	aCat, bCat := f.category(t, a, category.Expense, "Groceries"), f.category(t, b, category.Expense, "Groceries")
	f.entry(t, a, aCat, "2026-03-05", time.Now())
	f.entry(t, b, bCat, "2026-02-10", time.Now())
	f.entry(t, a, aCat, "2026-01-20", time.Now())
	f.entry(t, b, bCat, "2026-04-01", time.Now())

	if got, ok, err := svc.EarliestEntryDate(t.Context()); !ok || err != nil || !got.Equal(day(t, "2026-01-20")) {
		t.Errorf("EarliestEntryDate = %s, %v, %v; want A's 2026-01-20", got, ok, err)
	}

	f.entry(t, b, bCat, "2025-12-31", time.Now())

	if got, _, _ := svc.EarliestEntryDate(t.Context()); !got.Equal(day(t, "2025-12-31")) {
		t.Errorf("EarliestEntryDate = %s, want B's 2025-12-31", got)
	}
}

func TestTheFirstEntryDateIsTheUsersOwnWithoutDeletedEntries(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	aCat, bCat := f.category(t, a, category.Expense, "Groceries"), f.category(t, b, category.Expense, "Groceries")
	f.entry(t, a, aCat, "2026-03-05", time.Now())
	f.entry(t, a, aCat, "2026-02-10", time.Now())
	deleted := f.entry(t, a, aCat, "2026-01-20", time.Now())

	if err := f.repo.Delete(t.Context(), a, deleted.ID, time.Now()); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if got, ok, err := f.repo.FirstEntryDate(t.Context(), a); !ok || err != nil || !got.Equal(day(t, "2026-02-10")) {
		t.Errorf("A's FirstEntryDate = %s, %v, %v; want 2026-02-10", got, ok, err)
	}

	if _, ok, err := f.repo.FirstEntryDate(t.Context(), b); ok || err != nil {
		t.Errorf("B's FirstEntryDate = %v, %v; want none", ok, err)
	}

	f.entry(t, b, bCat, "2026-04-01", time.Now())

	if got, _, _ := f.repo.FirstEntryDate(t.Context(), b); !got.Equal(day(t, "2026-04-01")) {
		t.Errorf("B's FirstEntryDate = %s, want B's own 2026-04-01", got)
	}
}

func TestAnEntryNeedsACategoryOfTheSameUserAndKind(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	salary := f.category(t, a, category.Income, "Salary")
	bGroceries := f.category(t, b, category.Expense, "Groceries")

	for name, categoryID := range map[string]uuid.UUID{
		"another kind's category": salary,
		"another user's category": bGroceries,
		"no such category":        uuid.Must(uuid.NewV7()),
	} {
		t.Run(name, func(t *testing.T) {
			e := entry.Entry{
				ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Amount: 1000, Currency: "RSD",
				CategoryID: categoryID, EntryDate: day(t, "2026-03-02"), CreatedAt: time.Now(),
			}

			if err := f.repo.Create(t.Context(), a, e); !errors.Is(err, entry.ErrUnknownCategory) {
				t.Errorf("Create = %v, want ErrUnknownCategory", err)
			}
		})
	}
}

func TestAnEntryIsReadBackWithItsVendorName(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	maxi := f.vendor(t, user, "Maxi")
	e := entry.Entry{
		ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Amount: 1000, Currency: "RSD", VendorID: maxi,
		CategoryID: f.category(t, user, category.Expense, "Groceries"), EntryDate: day(t, "2026-03-02"), CreatedAt: time.Now(),
	}

	if err := f.repo.Create(t.Context(), user, e); err != nil {
		t.Fatalf("Create: %v", err)
	}

	without := f.entry(t, user, e.CategoryID, "2026-03-01", time.Now())

	if got, err := f.repo.Get(t.Context(), user, e.ID); err != nil || got.VendorID != maxi || got.VendorName != "Maxi" {
		t.Errorf("Get = %+v, %v; want vendor Maxi %v", got, err, maxi)
	}

	if got, err := f.repo.Get(t.Context(), user, without.ID); err != nil || got.VendorID != uuid.Nil || got.VendorName != "" {
		t.Errorf("Get = %+v, %v; want no vendor", got, err)
	}
}

func TestAnEntryNeverNamesAnotherUsersVendor(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	e := entry.Entry{
		ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Amount: 1000, Currency: "RSD", VendorID: f.vendor(t, b, "Maxi"),
		CategoryID: f.category(t, a, category.Expense, "Groceries"), EntryDate: day(t, "2026-03-02"), CreatedAt: time.Now(),
	}

	if err := f.repo.Create(t.Context(), a, e); err == nil || errors.Is(err, entry.ErrUnknownCategory) {
		t.Errorf("Create with B's vendor = %v, want a refusal that is not about the category", err)
	}
}

func TestIdempotencyKeysAreScopedByUserAndFreedWhenExpired(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	claimedAt := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	aEntry := f.entry(t, a, f.category(t, a, category.Expense, "Groceries"), "2026-03-02", claimedAt)
	bEntry := f.entry(t, b, f.category(t, b, category.Expense, "Groceries"), "2026-03-02", claimedAt)

	claim := func(user, entryID uuid.UUID, hash string) bool {
		t.Helper()

		ok, err := f.repo.ClaimKey(t.Context(), user, "the-key", []byte(hash), entryID, claimedAt)
		if err != nil {
			t.Fatalf("ClaimKey: %v", err)
		}

		return ok
	}

	if !claim(a, aEntry.ID, "a") || claim(a, aEntry.ID, "a") {
		t.Fatal("A could not claim the key once, or claimed it twice")
	}

	if !claim(b, bEntry.ID, "b") {
		t.Error("B could not claim a key that only A holds")
	}

	if hash, id, err := f.repo.Key(t.Context(), b, "the-key"); err != nil || !bytes.Equal(hash, []byte("b")) || id != bEntry.ID {
		t.Errorf("B's Key = %q, %v, %v; want B's own", hash, id, err)
	}

	if err := f.repo.DeleteExpiredKeys(t.Context(), a, claimedAt); err != nil {
		t.Fatalf("DeleteExpiredKeys: %v", err)
	}

	if !claim(a, aEntry.ID, "a again") {
		t.Error("A could not claim its key again after it expired")
	}

	if claim(b, bEntry.ID, "b") {
		t.Error("A's expiry freed B's key")
	}
}

func TestUpdateReplacesAmountCurrencyCategoryVendorDateAndNoteButKeepsKind(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	groceries := f.category(t, user, category.Expense, "Groceries")
	eatingOut := f.category(t, user, category.Expense, "Eating out")
	maxi := f.vendor(t, user, "Maxi")
	created := f.entry(t, user, groceries, "2026-03-02", time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC))

	change := created
	change.Amount, change.CategoryID, change.VendorID, change.EntryDate, change.Note = -2500, eatingOut, maxi, day(t, "2026-02-27"), "returned"
	change.Kind, change.Currency = category.Income, "EUR"

	if err := f.repo.Update(t.Context(), user, change); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err := f.repo.Get(t.Context(), user, created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if got.Amount != -2500 || got.CategoryID != eatingOut || got.CategoryName != "Eating out" || got.VendorID != maxi ||
		!got.EntryDate.Equal(day(t, "2026-02-27")) || got.Note != "returned" ||
		got.Kind != category.Expense || got.Currency != "EUR" || !got.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("Get after Update = %+v, want the change in EUR on an expense", got)
	}

	change.VendorID = uuid.Nil
	if err := f.repo.Update(t.Context(), user, change); err != nil {
		t.Fatalf("Update without a vendor: %v", err)
	}

	if got, _ := f.repo.Get(t.Context(), user, created.ID); got.VendorID != uuid.Nil {
		t.Errorf("vendor after an Update without one = %v, want none", got.VendorID)
	}
}

func TestUpdateToACategoryOfTheOtherKindIsAnUnknownCategory(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	e := f.entry(t, user, f.category(t, user, category.Expense, "Groceries"), "2026-03-02", time.Now())

	e.CategoryID = f.category(t, user, category.Income, "Salary")
	if err := f.repo.Update(t.Context(), user, e); !errors.Is(err, entry.ErrUnknownCategory) {
		t.Errorf("Update = %v, want ErrUnknownCategory", err)
	}
}

func TestADeletedEntryLeavesEveryReadUntilRestoredWithTheSameID(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	cat := f.category(t, user, category.Expense, "Groceries")
	kept := f.entry(t, user, cat, "2026-03-01", time.Now())
	deleted := f.entry(t, user, cat, "2026-03-02", time.Now())
	at := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)

	if err := f.repo.Delete(t.Context(), user, deleted.ID, at); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if err := f.repo.Delete(t.Context(), user, deleted.ID, at.Add(time.Minute)); err != nil {
		t.Errorf("Delete of a deleted entry = %v, want nil", err)
	}

	if _, err := f.repo.Get(t.Context(), user, deleted.ID); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("Get of a deleted entry = %v, want ErrNotFound", err)
	}

	all, err := f.repo.List(t.Context(), user, entry.Filter{}, nil, 10)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	assertIDs(t, all, []uuid.UUID{kept.ID})

	after, err := f.repo.List(t.Context(), user, entry.Filter{}, &entry.Cursor{EntryDate: day(t, "2026-03-03"), CreatedAt: time.Now(), ID: uuid.Max}, 10)
	if err != nil {
		t.Fatalf("List after: %v", err)
	}

	assertIDs(t, after, []uuid.UUID{kept.ID})

	if err := f.repo.Update(t.Context(), user, deleted); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("Update of a deleted entry = %v, want ErrNotFound", err)
	}

	if err := f.repo.Restore(t.Context(), user, deleted.ID); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	got, err := f.repo.Get(t.Context(), user, deleted.ID)
	if err != nil || got.Amount != deleted.Amount || got.Note != deleted.Note {
		t.Errorf("Get after Restore = %+v, %v; want the same entry back", got, err)
	}

	if err := f.repo.Restore(t.Context(), user, deleted.ID); err != nil {
		t.Errorf("Restore of an entry that is not deleted = %v, want nil", err)
	}
}

func TestOneUserNeverEditsDeletesNorRestoresAnotherUsersEntry(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	aEntry := f.entry(t, a, f.category(t, a, category.Expense, "Groceries"), "2026-03-02", time.Now())
	bGroceries := f.category(t, b, category.Expense, "Groceries")

	change := aEntry
	change.Amount = 999
	if err := f.repo.Update(t.Context(), b, change); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("B's Update of A's entry = %v, want ErrNotFound", err)
	}

	change.CategoryID = bGroceries
	if err := f.repo.Update(t.Context(), a, change); err == nil {
		t.Error("A's Update into B's category succeeded")
	}

	if err := f.repo.Delete(t.Context(), b, aEntry.ID, time.Now()); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("B's Delete of A's entry = %v, want ErrNotFound", err)
	}

	if got, err := f.repo.Get(t.Context(), a, aEntry.ID); err != nil || got.Amount != aEntry.Amount {
		t.Errorf("A's entry after B's attempts = %+v, %v; want it unchanged", got, err)
	}

	if err := f.repo.Delete(t.Context(), a, aEntry.ID, time.Now()); err != nil {
		t.Fatalf("A's Delete: %v", err)
	}

	if err := f.repo.Restore(t.Context(), b, aEntry.ID); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("B's Restore of A's entry = %v, want ErrNotFound", err)
	}

	if _, err := f.repo.Get(t.Context(), a, aEntry.ID); !errors.Is(err, entry.ErrNotFound) {
		t.Errorf("A's entry after B's Restore = %v, want it still deleted", err)
	}
}

func assertIDs(t *testing.T, got []entry.Entry, want []uuid.UUID) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("listed %d entries, want %d", len(got), len(want))
	}

	for i := range want {
		if got[i].ID != want[i] {
			t.Errorf("entry %d = %v (%s), want %v", i, got[i].ID, got[i].EntryDate.Format(time.DateOnly), want[i])
		}
	}
}

func TestReplaceVendorMovesEveryEntryOfTheVendorDeletedOnesTooButNeverAnotherUsers(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	groceries := f.category(t, a, category.Expense, "Groceries")
	maxy, maxi, bLidl := f.vendor(t, a, "Maxy"), f.vendor(t, a, "Maxi"), f.vendor(t, b, "Lidl")
	withMaxy := func() uuid.UUID {
		t.Helper()

		e := entry.Entry{
			ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Amount: 1000, Currency: "RSD", VendorID: maxy,
			CategoryID: groceries, EntryDate: day(t, "2026-03-02"), CreatedAt: time.Now(),
		}
		if err := f.repo.Create(t.Context(), a, e); err != nil {
			t.Fatalf("Create: %v", err)
		}

		return e.ID
	}
	live, gone := withMaxy(), withMaxy()

	if err := f.repo.Delete(t.Context(), a, gone, time.Now()); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if err := f.repo.ReplaceVendor(t.Context(), b, maxy, bLidl); err != nil {
		t.Errorf("B's ReplaceVendor of A's vendor = %v, want nothing moved and no error", err)
	}

	if got, err := f.repo.Get(t.Context(), a, live); err != nil || got.VendorID != maxy {
		t.Fatalf("A's entry after B's ReplaceVendor = %+v, %v; want it still on Maxy", got, err)
	}

	if err := f.repo.ReplaceVendor(t.Context(), a, maxy, maxi); err != nil {
		t.Fatalf("ReplaceVendor: %v", err)
	}

	if err := f.repo.Restore(t.Context(), a, gone); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	for _, id := range []uuid.UUID{live, gone} {
		if got, err := f.repo.Get(t.Context(), a, id); err != nil || got.VendorID != maxi || got.VendorName != "Maxi" {
			t.Errorf("entry %v = %+v, %v; want it moved to Maxi", id, got, err)
		}
	}
}
