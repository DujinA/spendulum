package entry_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/fx"
	"github.com/DujinA/spendulum/backend/internal/platform/db/dbtest"
)

func (f fixture) add(t *testing.T, userID uuid.UUID, e entry.Entry) uuid.UUID {
	t.Helper()

	e.ID = uuid.Must(uuid.NewV7())
	if e.Kind == "" {
		e.Kind = category.Expense
	}

	if e.Amount == 0 {
		e.Amount = 1000
	}

	if e.Currency == "" {
		e.Currency = "RSD"
	}

	if e.EntryDate.IsZero() {
		e.EntryDate = day(t, "2026-03-02")
	}

	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}

	if err := f.repo.Create(t.Context(), userID, e); err != nil {
		t.Fatalf("Create: %v", err)
	}

	return e.ID
}

func (f fixture) search(t *testing.T, userID uuid.UUID, filter entry.Filter) []entry.Entry {
	t.Helper()

	got, err := f.repo.List(t.Context(), userID, filter, nil, 100)
	if err != nil {
		t.Fatalf("List(%+v): %v", filter, err)
	}

	return got
}

func TestSearchMatchesVendorCategoryAndNoteIgnoringCaseAndDiacritics(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	groceries := f.category(t, user, category.Expense, "Groceries")
	kafici := f.category(t, user, category.Expense, "Kafići")
	byVendor := f.add(t, user, entry.Entry{CategoryID: groceries, VendorID: f.vendor(t, user, "Kafeterija"), EntryDate: day(t, "2026-03-04")})
	byCategory := f.add(t, user, entry.Entry{CategoryID: kafici, EntryDate: day(t, "2026-03-03")})
	byNote := f.add(t, user, entry.Entry{CategoryID: groceries, Note: "Šoljica kafe", EntryDate: day(t, "2026-03-02")})
	percent := f.add(t, user, entry.Entry{CategoryID: groceries, Note: "100% juice", EntryDate: day(t, "2026-03-01")})

	for text, want := range map[string][]uuid.UUID{
		"kafe":             {byVendor, byNote},
		"KAFIC":            {byCategory},
		"soljica":          {byNote},
		"  ŠOLJICA kafe  ": {byNote},
		"%":                {percent},
		"_":                {},
		"":                 {byVendor, byCategory, byNote, percent},
	} {
		t.Run(text, func(t *testing.T) {
			assertIDs(t, f.search(t, user, entry.Filter{Text: text}), want)
		})
	}
}

func TestSearchIgnoresCaseInEveryScriptAndReadsDWithStrokeAsD(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	groceries := f.category(t, user, category.Expense, "Groceries")
	kafana := f.add(t, user, entry.Entry{CategoryID: f.category(t, user, category.Expense, "Кафана"), EntryDate: day(t, "2026-03-02")})
	durdevac := f.add(t, user, entry.Entry{CategoryID: groceries, VendorID: f.vendor(t, user, "Đurđevac"), EntryDate: day(t, "2026-03-01")})
	note := f.add(t, user, entry.Entry{CategoryID: groceries, Note: "ЧАЈ и ђевреци", EntryDate: day(t, "2026-02-28")})
	kafes := f.add(t, user, entry.Entry{CategoryID: groceries, Note: "δύο καφές", EntryDate: day(t, "2026-02-27")})

	for text, want := range map[string][]uuid.UUID{
		"КАФАНА":   {kafana},
		"кафана":   {kafana},
		"чај":      {note},
		"durdevac": {durdevac},
		"ĐURĐ":     {durdevac},
		"đurđevac": {durdevac},
		"ΚΑΦΕΣ":    {kafes},
		"Σ":        {kafes},
	} {
		t.Run(text, func(t *testing.T) {
			assertIDs(t, f.search(t, user, entry.Filter{Text: text}), want)
		})
	}
}

func TestANumericSearchAlsoMatchesTheAmountAsTypedIgnoringItsSign(t *testing.T) {
	f := newFixture(t)
	currencies := []fx.Currency{{Code: "RSD", MinorUnits: 2}, {Code: "JPY", MinorUnits: 0}, {Code: "KWD", MinorUnits: 3}}
	if err := fx.NewPostgres(f.d.Queries()).SaveCurrencies(t.Context(), currencies); err != nil {
		t.Fatalf("SaveCurrencies: %v", err)
	}

	user := dbtest.NewUser(t, f.d.Queries())
	cat := f.category(t, user, category.Expense, "Groceries")
	at := func(date string, amount int64, currency string) entry.Entry {
		return entry.Entry{CategoryID: cat, Amount: amount, Currency: currency, EntryDate: day(t, date)}
	}
	dinars := f.add(t, user, at("2026-03-09", 178080, "RSD"))
	refund := f.add(t, user, at("2026-03-08", -178080, "RSD"))
	wholeDinars := f.add(t, user, at("2026-03-07", 178000, "RSD"))
	yen := f.add(t, user, at("2026-03-06", 1780, "JPY"))
	kuwaitiDinars := f.add(t, user, at("2026-03-05", 1780800, "KWD"))
	f.add(t, user, at("2026-03-04", 17808000, "RSD"))
	f.add(t, user, at("2026-03-03", 17808, "RSD"))
	invoice := f.add(t, user, entry.Entry{CategoryID: cat, Amount: 5000, Note: "invoice 1780", EntryDate: day(t, "2026-03-02")})

	for text, want := range map[string][]uuid.UUID{
		"1780":      {dinars, refund, wholeDinars, yen, kuwaitiDinars, invoice},
		"1780.8":    {dinars, refund, kuwaitiDinars},
		"1,780.80":  {dinars, refund, kuwaitiDinars},
		"1780.80":   {dinars, refund, kuwaitiDinars},
		"1780.81":   {},
		"780":       {invoice},
		"1.780,80":  {},
		"-1780":     {dinars, refund, wholeDinars, yen, kuwaitiDinars},
		"−1,780.80": {dinars, refund, kuwaitiDinars},
		"+1780.8":   {dinars, refund, kuwaitiDinars},
	} {
		t.Run(text, func(t *testing.T) {
			assertIDs(t, f.search(t, user, entry.Filter{Text: text}), want)
		})
	}
}

func TestFiltersCombineKindCategoriesVendorPeriodAndRefundsOnly(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	groceries := f.category(t, user, category.Expense, "Groceries")
	eatingOut := f.category(t, user, category.Expense, "Eating out")
	salary := f.category(t, user, category.Income, "Salary")
	maxi := f.vendor(t, user, "Maxi")

	groceriesAtMaxi := f.add(t, user, entry.Entry{CategoryID: groceries, VendorID: maxi, EntryDate: day(t, "2026-03-10")})
	lunch := f.add(t, user, entry.Entry{CategoryID: eatingOut, EntryDate: day(t, "2026-03-05")})
	pay := f.add(t, user, entry.Entry{Kind: category.Income, CategoryID: salary, Amount: 100000, EntryDate: day(t, "2026-03-01")})
	groceriesRefund := f.add(t, user, entry.Entry{CategoryID: groceries, VendorID: maxi, Amount: -500, EntryDate: day(t, "2026-02-15")})
	lunchRefund := f.add(t, user, entry.Entry{CategoryID: eatingOut, VendorID: maxi, Amount: -300, EntryDate: day(t, "2026-01-31")})

	for name, tc := range map[string]struct {
		filter entry.Filter
		want   []uuid.UUID
	}{
		"income":                 {entry.Filter{Kind: category.Income}, []uuid.UUID{pay}},
		"expenses":               {entry.Filter{Kind: category.Expense}, []uuid.UUID{groceriesAtMaxi, lunch, groceriesRefund, lunchRefund}},
		"any of two categories":  {entry.Filter{CategoryIDs: []uuid.UUID{groceries, salary}}, []uuid.UUID{groceriesAtMaxi, pay, groceriesRefund}},
		"vendor":                 {entry.Filter{VendorID: maxi}, []uuid.UUID{groceriesAtMaxi, groceriesRefund, lunchRefund}},
		"one month":              {entry.Filter{From: day(t, "2026-02-01"), To: day(t, "2026-02-28")}, []uuid.UUID{groceriesRefund}},
		"from a day on":          {entry.Filter{From: day(t, "2026-03-01")}, []uuid.UUID{groceriesAtMaxi, lunch, pay}},
		"up to a day, inclusive": {entry.Filter{To: day(t, "2026-02-15")}, []uuid.UUID{groceriesRefund, lunchRefund}},
		"refunds only":           {entry.Filter{RefundsOnly: true}, []uuid.UUID{groceriesRefund, lunchRefund}},
		"income refunds":         {entry.Filter{Kind: category.Income, RefundsOnly: true}, []uuid.UUID{}},
		"from after to":          {entry.Filter{From: day(t, "2026-03-10"), To: day(t, "2026-03-01")}, []uuid.UUID{}},
		"every filter and a text": {
			entry.Filter{
				Text: "eating", Kind: category.Expense, CategoryIDs: []uuid.UUID{eatingOut, groceries}, VendorID: maxi,
				From: day(t, "2026-01-01"), To: day(t, "2026-03-31"), RefundsOnly: true,
			},
			[]uuid.UUID{lunchRefund},
		},
	} {
		t.Run(name, func(t *testing.T) {
			assertIDs(t, f.search(t, user, tc.filter), tc.want)
		})
	}
}

func TestDayTotalsCountAndSumTheMatchingEntriesPerKindCurrencyAndEntryDate(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	groceries := f.category(t, user, category.Expense, "Groceries")
	salary := f.category(t, user, category.Income, "Salary")
	f.add(t, user, entry.Entry{CategoryID: groceries, Amount: 178080, Note: "kafe"})
	f.add(t, user, entry.Entry{CategoryID: groceries, Amount: -19900, Note: "kafe refund"})
	f.add(t, user, entry.Entry{CategoryID: groceries, Amount: 2500, Note: "kafe", EntryDate: day(t, "2026-03-01")})
	f.add(t, user, entry.Entry{CategoryID: groceries, Amount: 1250, Currency: "EUR", Note: "kafe abroad"})
	f.add(t, user, entry.Entry{Kind: category.Income, CategoryID: salary, Amount: 14500000, Note: "kafe bonus"})
	f.add(t, user, entry.Entry{CategoryID: groceries, Amount: 5000, Note: "bread"})

	got, err := f.repo.DayTotals(t.Context(), user, entry.Filter{Text: "kafe"})
	if err != nil {
		t.Fatalf("DayTotals: %v", err)
	}

	want := []entry.DayTotal{
		{Kind: category.Expense, Currency: "EUR", EntryDate: day(t, "2026-03-02"), Count: 1, Amount: 1250},
		{Kind: category.Expense, Currency: "RSD", EntryDate: day(t, "2026-03-01"), Count: 1, Amount: 2500},
		{Kind: category.Expense, Currency: "RSD", EntryDate: day(t, "2026-03-02"), Count: 2, Amount: 158180},
		{Kind: category.Income, Currency: "RSD", EntryDate: day(t, "2026-03-02"), Count: 1, Amount: 14500000},
	}
	if !slices.EqualFunc(got, want, sameDayTotal) {
		t.Errorf("DayTotals = %+v, want %+v", got, want)
	}

	if got, err := f.repo.DayTotals(t.Context(), user, entry.Filter{Kind: category.Income, RefundsOnly: true}); err != nil || len(got) != 0 {
		t.Errorf("DayTotals of nothing = %+v, %v; want none", got, err)
	}
}

func TestDayTotalsKeepTwoCategoriesOfOneDateApart(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	groceries, rent := f.category(t, user, category.Expense, "Groceries"), f.category(t, user, category.Expense, "Rent")
	f.add(t, user, entry.Entry{CategoryID: groceries, Amount: 100})
	f.add(t, user, entry.Entry{CategoryID: rent, Amount: 30})
	f.add(t, user, entry.Entry{CategoryID: rent, Amount: 4})

	got, err := f.repo.DayTotals(t.Context(), user, entry.Filter{})
	if err != nil {
		t.Fatalf("DayTotals: %v", err)
	}

	amounts := map[uuid.UUID]int64{}
	for _, d := range got {
		amounts[d.CategoryID] = d.Amount
	}

	if len(got) != 2 || amounts[groceries] != 100 || amounts[rent] != 34 {
		t.Errorf("DayTotals = %+v, want 100 in Groceries and 34 in Rent", got)
	}
}

func sameDayTotal(a, b entry.DayTotal) bool {
	return a.Kind == b.Kind && a.Currency == b.Currency && a.EntryDate.Equal(b.EntryDate) && a.Count == b.Count && a.Amount == b.Amount
}

func TestADeletedEntryNeverMatchesASearchNorCountsInTheTotals(t *testing.T) {
	f := newFixture(t)
	user := dbtest.NewUser(t, f.d.Queries())
	cat := f.category(t, user, category.Expense, "Kafići")
	kept := f.add(t, user, entry.Entry{CategoryID: cat, Amount: 178080, Note: "kafe", EntryDate: day(t, "2026-03-01")})
	deleted := f.add(t, user, entry.Entry{CategoryID: cat, Amount: 178080, Note: "kafe", EntryDate: day(t, "2026-03-02")})

	if err := f.repo.Delete(t.Context(), user, deleted, time.Now()); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	for _, text := range []string{"kafe", "kafic", "1780.80"} {
		assertIDs(t, f.search(t, user, entry.Filter{Text: text}), []uuid.UUID{kept})

		got, err := f.repo.DayTotals(t.Context(), user, entry.Filter{Text: text})
		if want := (entry.DayTotal{Kind: category.Expense, Currency: "RSD", EntryDate: day(t, "2026-03-01"), Count: 1, Amount: 178080}); err != nil || len(got) != 1 || !sameDayTotal(got[0], want) {
			t.Errorf("DayTotals(%q) = %+v, %v; want only the kept entry %+v", text, got, err, want)
		}
	}
}

func TestOneUserNeverFindsNorTotalsAnotherUsersEntries(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	aCafe := f.category(t, a, category.Expense, "Kafići")
	aVendor := f.vendor(t, a, "Kafeterija")
	f.add(t, a, entry.Entry{CategoryID: aCafe, VendorID: aVendor, Amount: 178080, Note: "kafe"})
	bOwn := f.add(t, b, entry.Entry{CategoryID: f.category(t, b, category.Expense, "Groceries"), Note: "bread"})

	for name, filter := range map[string]entry.Filter{
		"text":            {Text: "kafe"},
		"amount":          {Text: "1780.80"},
		"A's category id": {CategoryIDs: []uuid.UUID{aCafe}},
		"A's vendor id":   {VendorID: aVendor},
	} {
		t.Run(name, func(t *testing.T) {
			assertIDs(t, f.search(t, b, filter), []uuid.UUID{})

			if got, err := f.repo.DayTotals(t.Context(), b, filter); err != nil || len(got) != 0 {
				t.Errorf("B's DayTotals = %+v, %v; want none of A's entries", got, err)
			}
		})
	}

	assertIDs(t, f.search(t, b, entry.Filter{}), []uuid.UUID{bOwn})
}

func TestRecentCurrenciesAreTheUsersOwnLatestRecordedFirstWithoutDeletedEntries(t *testing.T) {
	f := newFixture(t)
	a, b := dbtest.NewUser(t, f.d.Queries()), dbtest.NewUser(t, f.d.Queries())
	aCat := f.category(t, a, category.Expense, "Travel")
	start := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

	for i, currency := range []string{"USD", "RSD", "EUR", "USD", "HUF", "CHF", "GBP"} {
		f.add(t, a, entry.Entry{CategoryID: aCat, Currency: currency, CreatedAt: start.Add(time.Duration(i) * time.Minute)})
	}

	// A deleted entry no longer counts as a use, though its date is the latest.
	deleted := f.add(t, a, entry.Entry{CategoryID: aCat, Currency: "JPY", CreatedAt: start.Add(time.Hour), EntryDate: day(t, "2026-01-01")})
	if err := f.repo.Delete(t.Context(), a, deleted, time.Now()); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	f.add(t, b, entry.Entry{CategoryID: f.category(t, b, category.Expense, "Travel"), Currency: "AUD", CreatedAt: start.Add(2 * time.Hour)})

	got, err := f.repo.RecentCurrencies(t.Context(), a, 5)
	if want := []string{"GBP", "CHF", "HUF", "USD", "EUR"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("A's RecentCurrencies = %v, %v; want %v", got, err, want)
	}

	if got, err := f.repo.RecentCurrencies(t.Context(), b, 5); err != nil || !slices.Equal(got, []string{"AUD"}) {
		t.Errorf("B's RecentCurrencies = %v, %v; want only B's own AUD", got, err)
	}
}
