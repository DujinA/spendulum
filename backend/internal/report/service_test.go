package report_test

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/fx"
	"github.com/DujinA/spendulum/backend/internal/report"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

const (
	belgrade = "Europe/Belgrade"
	// 10:00 in Belgrade on Monday 2 March 2026.
	march2 = "2026-03-02T09:00:00Z"
	// Midnight has passed in Belgrade, but not in UTC.
	marchInBelgradeOnly = "2026-02-28T23:30:00Z"
)

//nolint:gochecknoglobals // fixed fixtures no test changes
var (
	groceries = category.Category{ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Name: "Groceries"}
	rent      = category.Category{ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Name: "Rent"}
	oldHobby  = category.Category{ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Name: "Old hobby", Archived: true}
	salary    = category.Category{ID: uuid.Must(uuid.NewV7()), Kind: category.Income, Name: "Salary"}
)

func TestAllRunsFromTheMonthOfTheFirstEntryThroughTheCurrentMonthInTheUsersTimeZone(t *testing.T) {
	for name, tc := range map[string]struct {
		now, zone, entries string
		from, to           string
	}{
		"a first entry mid-month":              {march2, belgrade, "2025-11-17 100", "2025-11-01", "2026-03-31"},
		"a first entry this month":             {march2, belgrade, "2026-03-01 100", "2026-03-01", "2026-03-31"},
		"a first entry in a later month":       {march2, belgrade, "2026-04-05 100", "2026-03-01", "2026-03-31"},
		"no entry":                             {march2, belgrade, "", "2026-03-01", "2026-03-31"},
		"a leap February":                      {"2028-02-10T09:00:00Z", belgrade, "2028-01-31 100", "2028-01-01", "2028-02-29"},
		"past midnight in Belgrade, not UTC":   {marchInBelgradeOnly, belgrade, "2026-01-10 100", "2026-01-01", "2026-03-31"},
		"the same moment in UTC":               {marchInBelgradeOnly, "UTC", "2026-01-10 100", "2026-01-01", "2026-02-28"},
		"New Year in Belgrade, not yet in UTC": {"2025-12-31T23:30:00Z", belgrade, "2025-12-10 100", "2025-12-01", "2026-01-31"},
	} {
		t.Run(name, func(t *testing.T) {
			f := fixture{now: tc.now, zone: tc.zone, entries: inGroceries(t, tc.entries)}

			got := f.dashboard(t, "", "")

			if from, to := got.Period.From.Format(time.DateOnly), got.Period.To.Format(time.DateOnly); from != tc.from || to != tc.to {
				t.Errorf("All is %s to %s, want %s to %s", from, to, tc.from, tc.to)
			}
		})
	}
}

func TestMonthlyAveragesAndSoFar(t *testing.T) {
	none := ""

	for name, tc := range map[string]struct {
		now, zone             string
		from, to              string
		entries               string
		other                 string
		total, average, soFar string
	}{
		"completed months average and the current month is so far": {
			from: "2026-01-01", to: "2026-03-31", entries: "2026-01-10 300, 2026-02-28 100, 2026-03-01 900", total: "1300", average: "200", soFar: "900",
		},
		"an entry dated later this month counts in the total and so far": {
			from: "2026-03-01", to: "2026-03-31", entries: "2026-02-10 50, 2026-03-31 900", total: "900", average: none, soFar: "900",
		},
		"last month alone is its own average": {
			from: "2026-02-01", to: "2026-02-28", entries: "2026-02-01 100, 2026-02-28 50, 2026-03-01 900", total: "150", average: "150", soFar: none,
		},
		"months before the first entry are not counted": {
			from: "2025-03-01", to: "2026-02-28", entries: "2026-01-20 300, 2026-02-10 100", total: "400", average: "200", soFar: none,
		},
		"the first entry can be in another category": {
			from: "2025-03-01", to: "2026-02-28", entries: "2026-02-10 300", other: "2025-12-31 5000", total: "300", average: "100", soFar: none,
		},
		"a month with no entry in the category counts as zero": {
			from: "", to: "", entries: "2025-12-10 200, 2026-02-10 100", total: "300", average: "100", soFar: "0",
		},
		"a category with no entry averages zero": {
			from: "", to: "", entries: "", other: "2026-01-10 5000", total: "0", average: "0", soFar: "0",
		},
		"a custom range averages only its whole months": {
			from: "2025-12-15", to: "2026-02-10", entries: "2025-12-20 70, 2026-01-10 100, 2026-02-01 30", total: "200", average: "100", soFar: none,
		},
		"a custom range with no whole month has no average": {
			from: "2026-01-02", to: "2026-02-27", entries: "2026-01-10 100, 2026-02-01 30", total: "130", average: none, soFar: none,
		},
		"a custom range through today includes the current month": {
			from: "2026-02-01", to: "2026-03-02", entries: "2026-02-10 100, 2026-03-02 30, 2026-03-03 7", total: "130", average: "100", soFar: "30",
		},
		"a custom range that stops before today does not": {
			from: "2026-02-01", to: "2026-03-01", entries: "2026-02-10 100, 2026-03-01 30", total: "130", average: "100", soFar: none,
		},
		"nor does one that starts after the 1st": {
			from: "2026-03-02", to: "2026-03-31", entries: "2026-02-10 100, 2026-03-02 30", total: "30", average: none, soFar: none,
		},
		"a range that ends before it starts is empty": {
			from: "2026-02-01", to: "2026-01-31", entries: "2026-01-10 100, 2026-02-10 100", total: "0", average: none, soFar: none,
		},
		"a refund lowers the month of its own date": {
			from: "2026-01-01", to: "2026-03-31", entries: "2026-01-10 500, 2026-02-10 -200, 2026-03-01 -50", total: "250", average: "150", soFar: "-50",
		},
		"refunds larger than expenses stay negative": {
			from: "2026-02-01", to: "2026-02-28", entries: "2026-02-10 100, 2026-02-11 -300", total: "-200", average: "-200", soFar: none,
		},
		"an average rounds half away from zero": {
			from: "2026-01-01", to: "2026-02-28", entries: "2026-01-10 5", total: "5", average: "3", soFar: none,
		},
		"a negative average too": {
			from: "2026-01-01", to: "2026-02-28", entries: "2026-01-10 -5", total: "-5", average: "-3", soFar: none,
		},
		"past midnight in Belgrade, February is completed": {
			now: marchInBelgradeOnly, zone: belgrade, from: "", to: "", entries: "2026-01-10 300, 2026-02-28 100", total: "400", average: "200", soFar: "0",
		},
		"at the same moment in UTC, February is the current month": {
			now: marchInBelgradeOnly, zone: "UTC", from: "", to: "", entries: "2026-01-10 300, 2026-02-28 100", total: "400", average: "300", soFar: "100",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := fixture{now: tc.now, zone: tc.zone, entries: append(inGroceries(t, tc.entries), entriesIn(t, salary, tc.other)...)}

			got := row(t, f.dashboard(t, tc.from, tc.to), groceries)

			if total, average, soFar := amount(&got.Total), amount(got.Average), amount(got.SoFar); total != tc.total || average != tc.average || soFar != tc.soFar {
				t.Errorf("total %q, average %q, so far %q; want %q, %q, %q", total, average, soFar, tc.total, tc.average, tc.soFar)
			}
		})
	}
}

func TestSavingsAreIncomeMinusExpensesWithARateOnlyWhenThereIsIncome(t *testing.T) {
	for name, tc := range map[string]struct {
		income, expenses string
		savings, rate    string
	}{
		"saved":                         {"2026-02-01 1000", "2026-02-10 754", "246", "0.246"},
		"overspent":                     {"2026-02-01 1000", "2026-02-10 2500", "-1500", "-1.5"},
		"nothing spent":                 {"2026-02-01 1000", "", "1000", "1"},
		"more refunds than expenses":    {"2026-02-01 1000", "2026-02-10 -500", "1500", "1.5"},
		"rounded to a tenth of percent": {"2026-02-01 3000", "2026-02-10 1000", "2000", "0.667"},
		"no income":                     {"", "2026-02-10 100", "-100", ""},
		"no entry":                      {"", "", "0", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := fixture{entries: append(entriesIn(t, salary, tc.income), inGroceries(t, tc.expenses)...)}

			got := f.dashboard(t, "2026-02-01", "2026-02-28").Totals

			rate := ""
			if got.SavingsRate != nil {
				rate = fmt.Sprint(*got.SavingsRate)
			}

			if amount(&got.Savings) != tc.savings || rate != tc.rate {
				t.Errorf("savings %s at rate %q, want %s at %q", amount(&got.Savings), rate, tc.savings, tc.rate)
			}
		})
	}
}

func TestEachAmountConvertsAtItsOwnDatesRateAndOnlyFiguresAreRounded(t *testing.T) {
	// One USD cent is 117/1.1 = 106.36… RSD minor units in January and 118/1.1 = 107.27… in February.
	f := fixture{entries: []entry.Entry{
		{Kind: category.Expense, CategoryID: groceries.ID, Amount: 1, Currency: "USD", EntryDate: date(t, "2026-01-05")},
		{Kind: category.Expense, CategoryID: groceries.ID, Amount: 1, Currency: "USD", EntryDate: date(t, "2026-02-05")},
		{Kind: category.Expense, CategoryID: rent.ID, Amount: 1, Currency: "USD", EntryDate: date(t, "2026-01-05")},
		{Kind: category.Expense, CategoryID: rent.ID, Amount: 1000, Currency: "RSD", EntryDate: date(t, "2026-01-05")},
	}}

	got := f.dashboard(t, "2026-01-01", "2026-02-28")

	for name, c := range map[string]struct{ got, want string }{
		// Rounding each amount first would give 213 for Groceries and 1212 for January.
		"Groceries":         {amount(&row(t, got, groceries).Total), "214"},
		"Groceries average": {amount(row(t, got, groceries).Average), "107"},
		"Rent":              {amount(&row(t, got, rent).Total), "1106"},
		"all expenses":      {amount(&got.Totals.Expenses), "1320"},
		"January":           {amount(&got.Months[0].Expenses), "1213"},
		"February":          {amount(&got.Months[1].Expenses), "107"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %s, want %s", name, c.got, c.want)
		}
	}
}

func TestOnlyFiguresThatIncludeAProvisionalAmountAreMarkedWithItsRateDate(t *testing.T) {
	f := fixture{entries: []entry.Entry{
		{Kind: category.Expense, CategoryID: groceries.ID, Amount: 100, Currency: "EUR", EntryDate: date(t, "2026-02-05")},
		{Kind: category.Expense, CategoryID: groceries.ID, Amount: 100, Currency: "EUR", EntryDate: date(t, "2026-03-02")},
		{Kind: category.Expense, CategoryID: rent.ID, Amount: 100, Currency: "EUR", EntryDate: date(t, "2026-02-05")},
		{Kind: category.Income, CategoryID: salary.ID, Amount: 100, Currency: "RSD", EntryDate: date(t, "2026-03-02")},
	}}

	got := f.dashboard(t, "2026-02-01", "2026-03-31")
	food := row(t, got, groceries)

	for name, c := range map[string]struct {
		figure      report.Figure
		provisional bool
	}{
		"Groceries":         {food.Total, true},
		"Groceries average": {*food.Average, false},
		"Groceries so far":  {*food.SoFar, true},
		"Rent":              {row(t, got, rent).Total, false},
		"income":            {got.Totals.Income, false},
		"expenses":          {got.Totals.Expenses, true},
		"savings":           {got.Totals.Savings, true},
		"February expenses": {got.Months[0].Expenses, false},
		"March expenses":    {got.Months[1].Expenses, true},
		"March income":      {got.Months[1].Income, false},
	} {
		want := time.Time{}
		if c.provisional {
			want = date(t, "2026-02-27")
		}

		if c.figure.Provisional != c.provisional || !c.figure.RateDate.Equal(want) {
			t.Errorf("%s = %+v, want provisional %v with rate date %v", name, c.figure, c.provisional, want)
		}
	}
}

func TestAFigureWithAnAmountThatHasNoRateYetHasNoAmount(t *testing.T) {
	f := fixture{entries: []entry.Entry{
		{Kind: category.Expense, CategoryID: groceries.ID, Amount: 100, Currency: "EUR", EntryDate: date(t, "2025-12-31")},
		{Kind: category.Expense, CategoryID: rent.ID, Amount: 100, Currency: "RSD", EntryDate: date(t, "2026-01-05")},
		{Kind: category.Income, CategoryID: salary.ID, Amount: 100, Currency: "RSD", EntryDate: date(t, "2026-01-05")},
	}}

	got := f.dashboard(t, "", "")

	for name, c := range map[string]struct{ got, want string }{
		"Groceries":         {amount(&row(t, got, groceries).Total), "no rate"},
		"Groceries average": {amount(row(t, got, groceries).Average), "no rate"},
		"Rent":              {amount(&row(t, got, rent).Total), "100"},
		"income":            {amount(&got.Totals.Income), "100"},
		"expenses":          {amount(&got.Totals.Expenses), "no rate"},
		"savings":           {amount(&got.Totals.Savings), "no rate"},
		"January expenses":  {amount(&got.Months[1].Expenses), "100"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %s, want %s", name, c.got, c.want)
		}
	}

	if got.Totals.SavingsRate != nil {
		t.Errorf("savings rate = %v, want none", *got.Totals.SavingsRate)
	}
}

func TestCategoriesKeepTheirOrderAndAnArchivedOneIsListedOnlyWithAnEntryInThePeriod(t *testing.T) {
	archived := entry.Entry{Kind: category.Expense, CategoryID: oldHobby.ID, Amount: 10, Currency: "RSD", EntryDate: date(t, "2026-01-05")}
	undone := archived
	undone.Amount = -10
	f := fixture{entries: []entry.Entry{archived, undone}}

	for name, tc := range map[string]struct {
		from, to string
		want     []string
	}{
		"with its entries, though they add up to zero": {"2026-01-01", "2026-01-31", []string{"Rent", "Old hobby", "Groceries", "Salary"}},
		"without": {"2026-02-01", "2026-02-28", []string{"Rent", "Groceries", "Salary"}},
	} {
		t.Run(name, func(t *testing.T) {
			d := f.dashboard(t, tc.from, tc.to)

			got := make([]string, len(d.Categories))
			for i, c := range d.Categories {
				got[i] = c.Category.Name
			}

			if !slices.Equal(got, tc.want) {
				t.Errorf("categories = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMonthsCoverThePeriodWithTheEmptyOnesAndEndWithTheCurrentMonthOrTheLastEntry(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to, entries string
		want              []string
	}{
		"an empty month between":           {"", "", "2025-12-10 100, 2026-02-10 50", []string{"2025-12 100", "2026-01 0", "2026-02 50", "2026-03 0"}},
		"before the first entry":           {"2025-11-15", "2026-02-28", "2026-01-10 100", []string{"2025-11 0", "2025-12 0", "2026-01 100", "2026-02 0"}},
		"partial months of a custom range": {"2026-01-15", "2026-02-10", "2026-01-10 1, 2026-01-20 2, 2026-02-10 3, 2026-02-11 4", []string{"2026-01 2", "2026-02 3"}},
		"after the current month":          {"2026-02-01", "9999-12-31", "2026-02-10 100", []string{"2026-02 100", "2026-03 0"}},
		"through a future entry":           {"2026-03-01", "9999-12-31", "2026-03-01 1, 2026-05-10 5", []string{"2026-03 1", "2026-04 0", "2026-05 5"}},
		"no entry":                         {"", "", "", []string{"2026-03 0"}},
		"an end before the start":          {"2026-03-20", "2026-03-10", "2026-03-01 1", nil},
		"later in the current month":       {"2026-03-20", "2026-03-31", "2026-03-01 1", []string{"2026-03 0"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := fixture{entries: inGroceries(t, tc.entries)}

			d := f.dashboard(t, tc.from, tc.to)

			got := make([]string, len(d.Months))
			for i, m := range d.Months {
				got[i] = m.Month.Format("2006-01") + " " + amount(&m.Expenses)
			}

			if !slices.Equal(got, tc.want) {
				t.Errorf("months = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTheDashboardIsInThePrimaryCurrencyUnlessADisplayCurrencyIsAsked(t *testing.T) {
	f := fixture{entries: []entry.Entry{{Kind: category.Expense, CategoryID: groceries.ID, Amount: 100, Currency: "EUR", EntryDate: date(t, "2026-02-05")}}}

	for display, want := range map[string]string{"": "RSD 11800", "EUR": "EUR 100"} {
		got, err := f.service(t).Dashboard(t.Context(), uuid.Must(uuid.NewV7()), report.Period{}, display)
		if err != nil {
			t.Fatalf("Dashboard: %v", err)
		}

		if s := got.Currency + " " + amount(&got.Totals.Expenses); s != want {
			t.Errorf("asked for %q: %s, want %s", display, s, want)
		}
	}
}

type fixture struct {
	now, zone string
	entries   []entry.Entry
}

func (f fixture) service(t *testing.T) *report.Service {
	t.Helper()

	if f.now == "" {
		f.now = march2
	}

	if f.zone == "" {
		f.zone = belgrade
	}

	now, err := time.Parse(time.RFC3339, f.now)
	if err != nil {
		t.Fatal(err)
	}

	return report.NewService(report.Deps{
		Entries:    fakeEntries{f.entries, testBook(t)},
		Categories: fakeCategories{rent, oldHobby, groceries, salary},
		Settings:   fakeSettings{PrimaryCurrency: "RSD", TimeZone: f.zone},
		Now:        func() time.Time { return now },
	})
}

func (f fixture) dashboard(t *testing.T, from, to string) report.Dashboard {
	t.Helper()

	var p report.Period
	if from != "" {
		p.From = date(t, from)
	}

	if to != "" {
		p.To = date(t, to)
	}

	got, err := f.service(t).Dashboard(t.Context(), uuid.Must(uuid.NewV7()), p, "RSD")
	if err != nil {
		t.Fatalf("Dashboard: %v", err)
	}

	return got
}

func testBook(t *testing.T) *fx.RateBook {
	t.Helper()

	currencies := []fx.Currency{{Code: "EUR", MinorUnits: 2}, {Code: "RSD", MinorUnits: 2}, {Code: "USD", MinorUnits: 2}}

	return fx.NewRateBook(currencies, []fx.Rate{
		{Currency: "RSD", Date: date(t, "2026-01-02"), PerEUR: big.NewRat(117, 1)},
		{Currency: "USD", Date: date(t, "2026-01-02"), PerEUR: big.NewRat(11, 10)},
		{Currency: "RSD", Date: date(t, "2026-02-02"), PerEUR: big.NewRat(118, 1)},
		{Currency: "RSD", Date: date(t, "2026-02-27"), PerEUR: big.NewRat(119, 1)},
	}, date(t, "2026-02-27"))
}

func inGroceries(t *testing.T, list string) []entry.Entry {
	t.Helper()

	return entriesIn(t, groceries, list)
}

// entriesIn reads "DATE AMOUNT, DATE AMOUNT" in RSD minor units.
func entriesIn(t *testing.T, c category.Category, list string) []entry.Entry {
	t.Helper()

	var out []entry.Entry

	for s := range strings.SplitSeq(list, ", ") {
		if s == "" {
			continue
		}

		var on string

		e := entry.Entry{Kind: c.Kind, CategoryID: c.ID, Currency: "RSD"}
		if _, err := fmt.Sscan(s, &on, &e.Amount); err != nil {
			t.Fatalf("entry %q: %v", s, err)
		}

		e.EntryDate = date(t, on)
		out = append(out, e)
	}

	return out
}

func row(t *testing.T, d report.Dashboard, c category.Category) *report.CategoryTotals {
	t.Helper()

	i := slices.IndexFunc(d.Categories, func(r report.CategoryTotals) bool { return r.Category.ID == c.ID })
	if i < 0 {
		t.Fatalf("%s is not listed", c.Name)
	}

	return &d.Categories[i]
}

func amount(f *report.Figure) string {
	switch {
	case f == nil:
		return ""
	case f.Amount == nil:
		return "no rate"
	default:
		return strconv.FormatInt(*f.Amount, 10)
	}
}

func date(t *testing.T, s string) time.Time {
	t.Helper()

	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

type fakeEntries struct {
	entries []entry.Entry
	book    *fx.RateBook
}

func (f fakeEntries) FirstEntryDate(context.Context, uuid.UUID) (time.Time, bool, error) {
	if len(f.entries) == 0 {
		return time.Time{}, false, nil
	}

	return slices.MinFunc(f.entries, func(a, b entry.Entry) int { return a.EntryDate.Compare(b.EntryDate) }).EntryDate, true, nil
}

func (f fakeEntries) ConvertedDays(_ context.Context, _ uuid.UUID, from, to time.Time, display string) ([]entry.ConvertedDay, error) {
	var out []entry.ConvertedDay

	for _, e := range f.entries {
		if e.EntryDate.Before(from) || e.EntryDate.After(to) {
			continue
		}

		c, _ := f.book.Convert(e.Amount, e.Currency, display, e.EntryDate)
		out = append(out, entry.ConvertedDay{
			Kind: e.Kind, CategoryID: e.CategoryID, Currency: e.Currency, EntryDate: e.EntryDate, Count: 1, Amount: e.Amount, Conversion: c,
		})
	}

	return out, nil
}

type fakeCategories []category.Category

func (f fakeCategories) All(context.Context, uuid.UUID) ([]category.Category, error) { return f, nil }

type fakeSettings settings.Settings

func (f fakeSettings) Get(context.Context, uuid.UUID) (settings.Settings, error) {
	return settings.Settings(f), nil
}
