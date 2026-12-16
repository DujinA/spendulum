package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/auth"
	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/fx"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

type figureJSON struct {
	Amount      *int64  `json:"amount"`
	Provisional bool    `json:"provisional"`
	RateDate    *string `json:"rateDate"`
}

func (f *figureJSON) String() string {
	switch {
	case f == nil:
		return "-"
	case f.Amount == nil:
		return "no rate"
	case f.Provisional:
		return fmt.Sprintf("%d*%s", *f.Amount, *f.RateDate)
	default:
		return strconv.FormatInt(*f.Amount, 10)
	}
}

type periodTotalsJSON struct {
	Income      figureJSON `json:"income"`
	Expenses    figureJSON `json:"expenses"`
	Savings     figureJSON `json:"savings"`
	SavingsRate *float64   `json:"savingsRate"`
}

func (p periodTotalsJSON) String() string {
	s := strings.Join([]string{p.Income.String(), p.Expenses.String(), p.Savings.String()}, " ")
	if p.SavingsRate != nil {
		s += fmt.Sprint(" ", *p.SavingsRate)
	}

	return s
}

type dashboardJSON struct {
	From       string           `json:"from"`
	To         string           `json:"to"`
	Currency   string           `json:"currency"`
	EntryCount int              `json:"entryCount"`
	Totals     periodTotalsJSON `json:"totals"`
	Categories []struct {
		Kind    string      `json:"kind"`
		Name    string      `json:"name"`
		Total   *figureJSON `json:"total"`
		Average *figureJSON `json:"average"`
		SoFar   *figureJSON `json:"soFar"`
	} `json:"categories"`
	Months []struct {
		Month  string           `json:"month"`
		Totals periodTotalsJSON `json:"totals"`
	} `json:"months"`
}

func (d dashboardJSON) lines() []string {
	out := make([]string, 0, 1+len(d.Categories)+len(d.Months))
	out = append(out, fmt.Sprintf("%s to %s in %s, %d entries: %s", d.From, d.To, d.Currency, d.EntryCount, d.Totals))

	for _, c := range d.Categories {
		out = append(out, fmt.Sprintf("%s %s: %s %s %s", c.Kind, c.Name, c.Total, c.Average, c.SoFar))
	}

	for _, m := range d.Months {
		out = append(out, fmt.Sprintf("%s: %s", m.Month, m.Totals))
	}

	return out
}

func (a *app) dashboard(t *testing.T, cookie *http.Cookie, query string) dashboardJSON {
	t.Helper()

	res := a.do(t, request{path: "/api/dashboard" + query, cookie: cookie})
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	var d dashboardJSON
	if err := json.Unmarshal(res.body, &d); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	return d
}

func TestTheDashboardTotalsAPeriodPerCategoryAndMonthWithoutDeletedEntries(t *testing.T) {
	a := newApp(t)
	a.storeRates(t, "RSD 2026-01-05 117", "RSD 2026-02-27 118")
	ana := a.owner(t, email)

	a.record(t, ana, currencyEntry("expense", ana.groceries, 10000, "EUR", "2026-01-05"))
	a.record(t, ana, currencyEntry("expense", ana.groceries, -170000, "RSD", "2026-02-10"))
	a.record(t, ana, currencyEntry("income", ana.salary, 5000000, "RSD", "2026-01-31"))
	a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-03-01"))

	for i, date := range []string{"2025-06-01", "2026-01-06"} {
		deleted, _ := a.record(t, ana, currencyEntry("expense", ana.groceries, int64(100+i), "RSD", date))
		assertStatus(t, a.deleteEntry(t, ana, deleted), http.StatusNoContent)
	}

	for query, want := range map[string][]string{
		"": {
			"2026-01-01 to 2026-03-31 in RSD, 4 entries: 5000000 1118000*2026-02-27 3882000*2026-02-27 0.776",
			"expense Other: 0 0 0",
			"expense Groceries: 1118000*2026-02-27 500000 118000*2026-02-27",
			"income Other: 0 0 0",
			"income Salary: 5000000 2500000 0",
			"2026-01-01: 5000000 1170000 3830000 0.766",
			"2026-02-01: 0 -170000 170000",
			"2026-03-01: 0 118000*2026-02-27 -118000*2026-02-27",
		},
		"?from=2026-02-01&to=2026-02-28&displayCurrency=EUR": {
			// 1,700.00 RSD at the rate of 5 January, the latest one on 10 February.
			"2026-02-01 to 2026-02-28 in EUR, 1 entries: 0 -1453 1453",
			"expense Other: 0 0 -",
			"expense Groceries: -1453 -1453 -",
			"income Other: 0 0 -",
			"income Salary: 0 0 -",
			"2026-02-01: 0 -1453 1453",
		},
	} {
		if got := a.dashboard(t, ana.cookie, query).lines(); !slices.Equal(got, want) {
			t.Errorf("dashboard%s:\n%s\nwant:\n%s", query, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

func TestOneUsersDashboardHasNothingOfAnother(t *testing.T) {
	a := newApp(t)
	ana, bob := a.owner(t, email), a.owner(t, "bob@example.test")
	a.record(t, ana, currencyEntry("expense", ana.groceries, 12345, "RSD", "2025-01-05"))

	got := a.dashboard(t, bob.cookie, "")

	if got.From != "2026-03-01" || got.EntryCount != 0 || *got.Totals.Expenses.Amount != 0 || len(got.Categories) != 4 {
		t.Errorf("Bob's dashboard = %s, want his own 4 categories and no entry", strings.Join(got.lines(), "; "))
	}
}

func TestADashboardInAnUnsupportedCurrencyOrWithABadDateAnswers400(t *testing.T) {
	a := newApp(t)
	a.account(t)
	cookie := a.login(t)

	for _, query := range []string{"?displayCurrency=XYZ", "?from=2026-02-30", "?to=yesterday"} {
		res := a.do(t, request{path: "/api/dashboard" + query, cookie: cookie})

		assertStatus(t, res, http.StatusBadRequest)
		assertProblem(t, res, http.StatusBadRequest)
	}
}

type storedSettings struct {
	repo *settings.Postgres
	s    settings.Settings
}

func (s storedSettings) CreateDefaults(ctx context.Context, userID uuid.UUID) error {
	return s.repo.Create(ctx, userID, s.s)
}

func TestTheDashboardsCurrentMonthFollowsTheStoredTimeZone(t *testing.T) {
	a := newApp(t)
	// 1 March in Belgrade and still 28 February in New York.
	a.now = time.Date(2026, 3, 1, 0, 30, 0, 0, time.UTC)

	for zone, want := range map[string]string{"Europe/Belgrade": "2026-03-31", "America/New_York": "2026-02-28"} {
		stored := storedSettings{settings.NewPostgres(a.db.Queries()), settings.Settings{PrimaryCurrency: "RSD", TimeZone: zone}}
		accounts := auth.NewService(auth.Deps{
			Repo: auth.NewPostgres(a.db.Queries()), Tx: a.db, Hasher: auth.NewHasher(), Limiter: auth.NewLimiter(), Defaults: []auth.AccountDefaults{stored},
		})
		user := strings.ToLower(strings.ReplaceAll(zone, "/", "-")) + "@example.test"

		if _, err := accounts.CreateAccount(t.Context(), user, password); err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}

		if got := a.dashboard(t, a.loginAs(t, user), ""); got.To != want {
			t.Errorf("in %s the current month ends on %s, want %s", zone, got.To, want)
		}
	}
}

func TestAllOver10000EntriesIn3YearsOfMixedCurrenciesAnswersInUnder500ms(t *testing.T) {
	const (
		entryCount = 10_000
		days       = 3 * 365
		limit      = 500 * time.Millisecond
	)

	a := newApp(t)
	ana := a.owner(t, email)
	last := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	rates := make([]fx.Rate, 0, 3*days)

	for d := range days {
		// Seven-digit rates that differ every day, as the provider's do.
		for code, base := range map[string]int64{"JPY": 1600000, "RSD": 1171000, "USD": 10800} {
			rates = append(rates, fx.Rate{Currency: code, Date: last.AddDate(0, 0, -d), PerEUR: big.NewRat(base+int64(d*37%997), 10000)})
		}
	}

	a.storeRates(t)

	if err := fx.NewPostgres(a.db.Queries()).SaveRates(t.Context(), rates); err != nil {
		t.Fatalf("SaveRates: %v", err)
	}

	categories := make([]category.Category, 20)
	for i := range categories {
		categories[i] = a.addCategory(t, ana.id, category.Category{Kind: category.Expense, Name: fmt.Sprint("Category ", i), Position: i})
	}

	repo := entry.NewPostgres(a.db.Queries())

	if err := a.db.InTx(t.Context(), func(ctx context.Context) error {
		for i := range entryCount {
			if err := repo.Create(ctx, ana.id, entry.Entry{
				ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, CategoryID: categories[i%len(categories)].ID,
				Amount: int64(100 + i), Currency: []string{"RSD", "EUR", "USD", "JPY"}[i%7%4], EntryDate: last.AddDate(0, 0, -(i % days)), CreatedAt: last,
			}); err != nil {
				return err
			}
		}

		return nil
	}); err != nil {
		t.Fatalf("record entries: %v", err)
	}

	var fastest time.Duration

	// Other packages' tests share the machine, so one answer in time out of ten is enough.
	for range 10 {
		start := time.Now()
		res := a.do(t, request{path: "/api/dashboard", cookie: ana.cookie})
		took := time.Since(start)

		assertStatus(t, res, http.StatusOK)

		var d dashboardJSON
		if err := json.Unmarshal(res.body, &d); err != nil || d.EntryCount != entryCount || len(d.Months) != 37 {
			t.Fatalf("dashboard of %d entries in %d months (%v), want %d in 37", d.EntryCount, len(d.Months), err, entryCount)
		}

		if took < limit {
			return
		}

		if fastest == 0 || took < fastest {
			fastest = took
		}
	}

	t.Errorf("the fastest of ten answers took %s, want under %s", fastest, limit)
}
