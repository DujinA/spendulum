package entry_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/fx"
)

func supported() []fx.Currency {
	return []fx.Currency{{Code: "EUR", MinorUnits: 2}, {Code: "JPY", MinorUnits: 0}, {Code: "RSD", MinorUnits: 2}, {Code: "USD", MinorUnits: 2}}
}

func TestCreateRecordsTheEntryInTheCurrencyItNames(t *testing.T) {
	got, err := newService(newFakeRepo()).Create(t.Context(), uuid.Must(uuid.NewV7()), "k", entry.NewEntry{
		Kind: category.Expense, Amount: 4550, Currency: "EUR", CategoryID: uuid.Must(uuid.NewV7()), EntryDate: march2(),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if got.Currency != "EUR" || got.Amount != 4550 {
		t.Errorf("entry = %d %s, want 4550 EUR", got.Amount, got.Currency)
	}
}

func TestCreateRefusesACurrencyTheRateProviderDoesNotSupportButAlwaysTakesThePrimaryCurrency(t *testing.T) {
	for name, tc := range map[string]struct {
		supported []fx.Currency
		currency  string
		want      error
	}{
		"supported":                     {supported(), "JPY", nil},
		"not supported":                 {supported(), "XYZ", entry.ErrUnknownCurrency},
		"lowercase":                     {supported(), "eur", entry.ErrUnknownCurrency},
		"primary before the first sync": {nil, "RSD", nil},
		"other before the first sync":   {nil, "EUR", entry.ErrUnknownCurrency},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepo()
			svc := newServiceWithRates(repo, &fakeVendors{}, &fakeRates{currencies: tc.supported})

			_, err := svc.Create(t.Context(), uuid.Must(uuid.NewV7()), "k", entry.NewEntry{
				Kind: category.Expense, Amount: 100, Currency: tc.currency, CategoryID: uuid.Must(uuid.NewV7()), EntryDate: march2(),
			})

			if !errors.Is(err, tc.want) || (len(repo.entries) == 1) != (tc.want == nil) {
				t.Errorf("Create in %s = %v with %d stored, want %v", tc.currency, err, len(repo.entries), tc.want)
			}
		})
	}
}

func TestTheSameKeyWithAnotherCurrencyIsADifferentRequest(t *testing.T) {
	svc := newService(newFakeRepo())
	user := uuid.Must(uuid.NewV7())
	n := entry.NewEntry{Kind: category.Expense, Amount: 100, CategoryID: uuid.Must(uuid.NewV7()), EntryDate: march2()}

	first, err := svc.Create(t.Context(), user, "k", n)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if again, err := svc.Create(t.Context(), user, "k", n); err != nil || again.ID != first.ID {
		t.Errorf("retry = %+v, %v; want the first entry %v", again, err, first.ID)
	}

	n.Currency = "EUR"
	if _, err := svc.Create(t.Context(), user, "k", n); !errors.Is(err, entry.ErrKeyReused) {
		t.Errorf("Create in EUR with the same key = %v, want ErrKeyReused", err)
	}
}

func TestARetryInTheSameCurrencyReplaysItsEntryAfterThePrimaryCurrencyChanged(t *testing.T) {
	repo, user := newFakeRepo(), uuid.Must(uuid.NewV7())
	n := entry.NewEntry{Kind: category.Expense, Amount: 100, Currency: "EUR", CategoryID: uuid.Must(uuid.NewV7()), EntryDate: march2()}
	rates := &fakeRates{currencies: supported()}

	first, err := newServiceWithPrimary(repo, &fakeVendors{}, rates, "RSD").Create(t.Context(), user, "k", n)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	again, err := newServiceWithPrimary(repo, &fakeVendors{}, rates, "EUR").Create(t.Context(), user, "k", n)
	if err != nil || again.ID != first.ID {
		t.Errorf("retry in EUR once EUR is the primary currency = %+v, %v; want the first entry %v", again, err, first.ID)
	}
}

func TestUpdateChangesTheCurrencyOnlyToOneTheEntryMayBeIn(t *testing.T) {
	for name, tc := range map[string]struct {
		currency, want string
		err            error
	}{
		"absent keeps it": {"", "USD", nil},
		"supported":       {"EUR", "EUR", nil},
		"primary":         {"RSD", "RSD", nil},
		"not supported":   {"XYZ", "USD", entry.ErrUnknownCurrency},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepo()
			e := repo.add(entry.Entry{Kind: category.Expense, Amount: 100, Currency: "USD", CategoryID: uuid.Must(uuid.NewV7()), EntryDate: march2()})

			_, err := newService(repo).Update(t.Context(), uuid.Must(uuid.NewV7()), e.ID, entry.Change{
				Amount: 250, Currency: tc.currency, CategoryID: e.CategoryID, EntryDate: march2(),
			})

			if got := repo.entries[e.ID].Currency; !errors.Is(err, tc.err) || got != tc.want {
				t.Errorf("Update to %q = %v, currency now %s; want %v and %s", tc.currency, err, got, tc.err, tc.want)
			}
		})
	}
}

func TestUpdateKeepsAnEntrysOwnCurrencyEvenWhenTheProviderNoLongerListsIt(t *testing.T) {
	repo := newFakeRepo()
	e := repo.add(entry.Entry{Kind: category.Expense, Amount: 100, Currency: "HRK", CategoryID: uuid.Must(uuid.NewV7()), EntryDate: march2()})

	_, err := newService(repo).Update(t.Context(), uuid.Must(uuid.NewV7()), e.ID, entry.Change{
		Amount: 250, Currency: "HRK", CategoryID: e.CategoryID, EntryDate: march2(),
	})

	if err != nil || repo.entries[e.ID].Currency != "HRK" {
		t.Errorf("Update naming its own currency = %v, currency %s; want no error and HRK", err, repo.entries[e.ID].Currency)
	}
}

// rsdRates prices one euro at 117.00 RSD on 2026-03-02 and 117.50 RSD on 2026-03-03, the last synced date, and one euro at 1.10 USD on both.
func rsdRates(t *testing.T) *fakeRates {
	t.Helper()

	return &fakeRates{
		currencies: supported(),
		rates: []fx.Rate{
			fxRate(t, "RSD", "2026-03-02", "117"), fxRate(t, "USD", "2026-03-02", "1.1"),
			fxRate(t, "RSD", "2026-03-03", "117.5"), fxRate(t, "USD", "2026-03-03", "1.1"),
		},
		lastSynced: date(t, "2026-03-03"),
	}
}

func TestListConvertsEachEntryIntoTheDisplayCurrencyAtItsOwnDatesRate(t *testing.T) {
	repo := newFakeRepo()
	onMonday := repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-02")})
	onTuesday := repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-03")})
	inRSD := repo.add(entry.Entry{Kind: category.Expense, Amount: 50000, Currency: "RSD", EntryDate: date(t, "2026-03-03")})
	crossRate := repo.add(entry.Entry{Kind: category.Income, Amount: 1, Currency: "USD", EntryDate: date(t, "2026-03-02")})

	page, err := newServiceWithRates(repo, &fakeVendors{}, rsdRates(t)).List(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "RSD", nil, 50)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	want := map[uuid.UUID]entry.Converted{
		onMonday.ID:  {Amount: 117000, Currency: "RSD", RateDate: date(t, "2026-03-02")},
		onTuesday.ID: {Amount: 117500, Currency: "RSD", RateDate: date(t, "2026-03-03")},
		inRSD.ID:     {Amount: 50000, Currency: "RSD"},
		// 0.01 USD is 117/1.1 = 106.36… RSD minor units.
		crossRate.ID: {Amount: 106, Currency: "RSD", RateDate: date(t, "2026-03-02")},
	}

	assertConverted(t, page.Entries, want)
}

func TestListMarksAConversionAfterTheLastSyncedDateProvisionalWithTheRateDateItUses(t *testing.T) {
	repo := newFakeRepo()
	e := repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-05")})

	page, err := newServiceWithRates(repo, &fakeVendors{}, rsdRates(t)).List(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "RSD", nil, 50)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	assertConverted(t, page.Entries, map[uuid.UUID]entry.Converted{
		e.ID: {Amount: 117500, Currency: "RSD", RateDate: date(t, "2026-03-03"), Provisional: true},
	})
}

func TestListLeavesAnEntryUnconvertedWhileItsDateHasNoRate(t *testing.T) {
	repo := newFakeRepo()
	early := repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-02-27")})
	later := repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-02")})

	page, err := newServiceWithRates(repo, &fakeVendors{}, rsdRates(t)).List(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "RSD", nil, 50)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	assertConverted(t, page.Entries, map[uuid.UUID]entry.Converted{
		later.ID: {Amount: 117000, Currency: "RSD", RateDate: date(t, "2026-03-02")},
	})

	for _, e := range page.Entries {
		if e.ID == early.ID && e.Converted != nil {
			t.Errorf("entry of 2026-02-27, before any rate, converted to %+v; want it unconverted", *e.Converted)
		}
	}
}

func TestListWithoutADisplayCurrencyConvertsNothing(t *testing.T) {
	repo := newFakeRepo()
	repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-02")})
	rates := rsdRates(t)

	page, err := newServiceWithRates(repo, &fakeVendors{}, rates).List(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "", nil, 50)

	if err != nil || len(page.Entries) != 1 || page.Entries[0].Converted != nil || rates.books != 0 {
		t.Errorf("List = %+v, %v after loading %d rate books; want the entry unconverted and no rates loaded", page, err, rates.books)
	}
}

func TestADisplayCurrencyMustBeSupportedOrThePrimaryCurrency(t *testing.T) {
	for name, tc := range map[string]struct {
		supported []fx.Currency
		display   string
		want      error
	}{
		"supported":                     {supported(), "USD", nil},
		"not supported":                 {supported(), "XYZ", entry.ErrUnknownDisplayCurrency},
		"primary before the first sync": {nil, "RSD", nil},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepo()
			repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "RSD", EntryDate: date(t, "2026-03-02")})
			svc := newServiceWithRates(repo, &fakeVendors{}, &fakeRates{currencies: tc.supported})

			_, listErr := svc.List(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, tc.display, nil, 50)
			_, sumErr := svc.Summarize(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, tc.display)

			if !errors.Is(listErr, tc.want) || !errors.Is(sumErr, tc.want) {
				t.Errorf("List in %s = %v, Summarize = %v; want %v", tc.display, listErr, sumErr, tc.want)
			}
		})
	}
}

func TestSummaryTotalsEachKindInTheDisplayCurrencyAtEachAmountsOwnRateRoundedOnlyOnce(t *testing.T) {
	repo := newFakeRepo()
	repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-02")})
	repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-03")})
	repo.add(entry.Entry{Kind: category.Expense, Amount: -50000, Currency: "RSD", EntryDate: date(t, "2026-03-03")})
	// 0.01 USD is 106.36… RSD minor units, so rounding each would give 212.
	repo.add(entry.Entry{Kind: category.Income, Amount: 1, Currency: "USD", EntryDate: date(t, "2026-03-02")})
	repo.add(entry.Entry{Kind: category.Income, Amount: 1, Currency: "USD", EntryDate: date(t, "2026-03-02")})

	got, err := newServiceWithRates(repo, &fakeVendors{}, rsdRates(t)).Summarize(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "RSD")
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}

	want := []entry.DisplayTotal{
		{Kind: category.Expense, Amount: 117000 + 117500 - 50000, Currency: "RSD"},
		// 2 × 117/1.1 = 212.72… minor units.
		{Kind: category.Income, Amount: 213, Currency: "RSD"},
	}

	if got.Count != 5 || !slices.Equal(got.DisplayTotals, want) {
		t.Errorf("summary = %d entries, %+v; want 5 entries, %+v", got.Count, got.DisplayTotals, want)
	}

	wantTyped := []entry.Total{
		{Kind: category.Expense, Currency: "EUR", Count: 2, Amount: 2000},
		{Kind: category.Expense, Currency: "RSD", Count: 1, Amount: -50000},
		{Kind: category.Income, Currency: "USD", Count: 2, Amount: 2},
	}
	if !slices.Equal(got.Totals, wantTyped) {
		t.Errorf("totals as typed = %+v, want %+v", got.Totals, wantTyped)
	}
}

func TestASummaryDisplayTotalIsTheExactSumOfItsAmountsAtEachDatesRateRoundedOnce(t *testing.T) {
	perEUR := map[string][]string{"EUR": {"1", "1"}, "JPY": {"160", "161.5"}, "RSD": {"117", "117.5"}, "USD": {"1.1", "1.25"}}
	days := []string{"2026-03-02", "2026-03-03"}
	minor := map[string]int{"EUR": 2, "JPY": 0, "RSD": 2, "USD": 2}
	codes := slices.Sorted(maps.Keys(perEUR))

	rates := &fakeRates{currencies: supported(), lastSynced: date(t, days[1])}
	for _, code := range codes[1:] {
		for i, day := range days {
			rates.rates = append(rates.rates, fxRate(t, code, day, perEUR[code][i]))
		}
	}

	rapid.Check(t, func(rt *rapid.T) {
		display := rapid.SampledFrom(codes).Draw(rt, "display")
		amounts := rapid.SliceOfN(rapid.Int64Range(-1e9, 1e9).Filter(func(n int64) bool { return n != 0 }), 1, 8).Draw(rt, "amounts")
		repo, exact := newFakeRepo(), new(big.Rat)

		for i, amount := range amounts {
			code := rapid.SampledFrom(codes).Draw(rt, fmt.Sprintf("currency %d", i))
			day := rapid.IntRange(0, len(days)-1).Draw(rt, fmt.Sprintf("day %d", i))
			repo.add(entry.Entry{Kind: category.Expense, Amount: amount, Currency: code, EntryDate: date(t, days[day])})

			to, _ := new(big.Rat).SetString(perEUR[display][day])
			from, _ := new(big.Rat).SetString(perEUR[code][day])
			x := new(big.Rat).Mul(new(big.Rat).SetInt64(amount), to.Quo(to, from))
			exact.Add(exact, x.Mul(x, tenTo(minor[display]-minor[code])))
		}

		want, err := fx.Round(exact)
		if err != nil {
			rt.Fatalf("Round: %v", err)
		}

		got, err := newServiceWithRates(repo, &fakeVendors{}, rates).Summarize(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, display)
		if err != nil {
			rt.Fatalf("Summarize: %v", err)
		}

		if len(got.DisplayTotals) != 1 || got.DisplayTotals[0].Amount != want {
			rt.Fatalf("display totals = %+v, want an expense total of %d %s", got.DisplayTotals, want, display)
		}
	})
}

func tenTo(n int) *big.Rat {
	p := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(max(n, -n))), nil))
	if n < 0 {
		return p.Inv(p)
	}

	return p
}

func TestASummaryTotalWithAProvisionalAmountIsProvisionalWithItsOldestRateDate(t *testing.T) {
	rates := rsdRates(t)
	rates.rates = append(rates.rates, fxRate(t, "RSD", "2026-03-04", "117.25"))
	rates.lastSynced = date(t, "2026-03-04")

	repo := newFakeRepo()
	repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-02")})
	// USD has no rate after 2026-03-03, so a cross rate on 2026-03-06 uses that one.
	repo.add(entry.Entry{Kind: category.Expense, Amount: 110, Currency: "USD", EntryDate: date(t, "2026-03-06")})
	repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-07")})

	got, err := newServiceWithRates(repo, &fakeVendors{}, rates).Summarize(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "RSD")
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}

	want := []entry.DisplayTotal{{
		Kind:   category.Expense,
		Amount: 117000 + 11725 + 117250, Currency: "RSD", Provisional: true, RateDate: date(t, "2026-03-03"),
	}}

	if !slices.Equal(got.DisplayTotals, want) {
		t.Errorf("display totals = %+v, want %+v", got.DisplayTotals, want)
	}
}

func TestAKindWithAnAmountThatHasNoRateHasNoDisplayTotal(t *testing.T) {
	repo := newFakeRepo()
	repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-02-27")})
	repo.add(entry.Entry{Kind: category.Expense, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-02")})
	repo.add(entry.Entry{Kind: category.Income, Amount: 1000, Currency: "EUR", EntryDate: date(t, "2026-03-02")})

	got, err := newServiceWithRates(repo, &fakeVendors{}, rsdRates(t)).Summarize(t.Context(), uuid.Must(uuid.NewV7()), entry.Filter{}, "RSD")
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}

	want := []entry.DisplayTotal{{Kind: category.Income, Amount: 117000, Currency: "RSD"}}
	if !slices.Equal(got.DisplayTotals, want) {
		t.Errorf("display totals = %+v, want only income %+v", got.DisplayTotals, want)
	}
}

func assertConverted(t *testing.T, got []entry.Entry, want map[uuid.UUID]entry.Converted) {
	t.Helper()

	for _, e := range got {
		w, ok := want[e.ID]
		if !ok {
			continue
		}

		if e.Converted == nil || *e.Converted != w {
			t.Errorf("%d %s on %s converted to %+v, want %+v", e.Amount, e.Currency, e.EntryDate.Format(time.DateOnly), e.Converted, w)
		}
	}
}

func date(t *testing.T, s string) time.Time {
	t.Helper()

	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatalf("date %q: %v", s, err)
	}

	return d
}

func fxRate(t *testing.T, currency, on, perEUR string) fx.Rate {
	t.Helper()

	v, ok := new(big.Rat).SetString(perEUR)
	if !ok {
		t.Fatalf("rate %q", perEUR)
	}

	return fx.Rate{Currency: currency, Date: date(t, on), PerEUR: v}
}

// fakeRates gives a book only the rates the real one loads: those in the range and the latest one before it.
type fakeRates struct {
	currencies []fx.Currency
	rates      []fx.Rate
	lastSynced time.Time
	books      int
}

func (f *fakeRates) Supports(_ context.Context, code string) (bool, error) {
	return slices.ContainsFunc(f.currencies, func(c fx.Currency) bool { return c.Code == code }), nil
}

func (f *fakeRates) Book(_ context.Context, currencies []string, from, to time.Time) (*fx.RateBook, error) {
	f.books++

	var loaded []fx.Rate

	for _, code := range currencies {
		var before *fx.Rate

		for _, r := range f.rates {
			switch {
			case r.Currency != code || r.Date.After(to):
			case !r.Date.Before(from):
				loaded = append(loaded, r)
			case before == nil || r.Date.After(before.Date):
				before = &r
			}
		}

		if before != nil {
			loaded = append(loaded, *before)
		}
	}

	return fx.NewRateBook(f.currencies, loaded, f.lastSynced), nil
}
