package httpapi_test

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/fx"
)

type convertedJSON struct {
	Amount      int64   `json:"amount"`
	Currency    string  `json:"currency"`
	Provisional bool    `json:"provisional"`
	RateDate    *string `json:"rateDate"`
}

type displayTotalJSON struct {
	convertedJSON

	Kind string `json:"kind"`
}

// storeRates stores the supported currencies and each "CODE DATE PER-EUR" rate; the latest date is the last synced date.
func (a *app) storeRates(t *testing.T, rates ...string) {
	t.Helper()

	repo := fx.NewPostgres(a.db.Queries())
	if err := repo.SaveCurrencies(t.Context(), []fx.Currency{
		{Code: "EUR", MinorUnits: 2}, {Code: "JPY", MinorUnits: 0}, {Code: "RSD", MinorUnits: 2}, {Code: "USD", MinorUnits: 2},
	}); err != nil {
		t.Fatalf("SaveCurrencies: %v", err)
	}

	stored := make([]fx.Rate, len(rates))

	for i, r := range rates {
		var code, date, perEUR string
		if _, err := fmt.Sscan(r, &code, &date, &perEUR); err != nil {
			t.Fatalf("rate %q: %v", r, err)
		}

		on, err := time.Parse(time.DateOnly, date)
		if err != nil {
			t.Fatalf("rate %q: %v", r, err)
		}

		v, _ := new(big.Rat).SetString(perEUR)
		stored[i] = fx.Rate{Currency: code, Date: on, PerEUR: v}
	}

	if err := repo.SaveRates(t.Context(), stored); err != nil {
		t.Fatalf("SaveRates: %v", err)
	}
}

func currencyEntry(kind string, categoryID uuid.UUID, amount int64, currency, date string) string {
	return fmt.Sprintf(`{"kind":%q,"amount":%d,"currency":%q,"categoryId":%q,"entryDate":%q}`, kind, amount, currency, categoryID, date)
}

func TestAnEntryIsRecordedInTheCurrencyItNamesOrElseInThePrimaryCurrency(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	ana := a.owner(t, email)

	inEUR := a.createEntry(t, ana, "k1", currencyEntry("expense", ana.groceries, 4550, "EUR", "2026-02-27"))
	assertStatus(t, inEUR, http.StatusCreated)
	assertMatchesSpec(t, inEUR)

	if got := decodeEntry(t, inEUR); got.Currency != "EUR" || got.Amount != 4550 {
		t.Errorf("recorded %d %s, want 4550 EUR", got.Amount, got.Currency)
	}

	unnamed := a.createEntry(t, ana, "k2", expenseJSON(ana.groceries, 4550, "2026-02-27", ""))
	assertStatus(t, unnamed, http.StatusCreated)

	if got := decodeEntry(t, unnamed); got.Currency != "RSD" {
		t.Errorf("recorded without a currency in %s, want the primary currency RSD", got.Currency)
	}

	unsupported := a.createEntry(t, ana, "k3", currencyEntry("expense", ana.groceries, 4550, "XYZ", "2026-02-27"))
	assertStatus(t, unsupported, http.StatusUnprocessableEntity)
	assertProblem(t, unsupported, http.StatusUnprocessableEntity)
}

func TestAnEditCanChangeTheEntrysCurrency(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	ana := a.owner(t, email)
	id, _ := a.record(t, ana, entryBody("expense", ana.groceries, 4550, "2026-02-27", "", ""))

	res := a.editEntry(t, ana, id, fmt.Sprintf(`{"amount":5000,"currency":"EUR","categoryId":%q,"entryDate":"2026-02-27"}`, ana.groceries))
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	if got := decodeEntry(t, res); got.Currency != "EUR" || got.Amount != 5000 {
		t.Errorf("after the edit %d %s, want 5000 EUR", got.Amount, got.Currency)
	}

	kept := a.editEntry(t, ana, id, fmt.Sprintf(`{"amount":6000,"categoryId":%q,"entryDate":"2026-02-27"}`, ana.groceries))
	if got := decodeEntry(t, kept); got.Currency != "EUR" {
		t.Errorf("an edit without a currency left %s, want EUR kept", got.Currency)
	}

	refused := a.editEntry(t, ana, id, fmt.Sprintf(`{"amount":6000,"currency":"XYZ","categoryId":%q,"entryDate":"2026-02-27"}`, ana.groceries))
	assertStatus(t, refused, http.StatusUnprocessableEntity)
	assertProblem(t, refused, http.StatusUnprocessableEntity)
}

type convertedEntryJSON struct {
	ID        string         `json:"id"`
	Converted *convertedJSON `json:"converted"`
}

func (a *app) convertedEntries(t *testing.T, o owner, display string) map[string]*convertedJSON {
	t.Helper()

	res := a.do(t, request{path: "/api/entries?displayCurrency=" + display, cookie: o.cookie})
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	var page struct {
		Entries []convertedEntryJSON `json:"entries"`
	}
	if err := json.Unmarshal(res.body, &page); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	out := map[string]*convertedJSON{}
	for _, e := range page.Entries {
		out[e.ID] = e.Converted
	}

	return out
}

//go:fix inline
func TestListingInADisplayCurrencyGivesEachEntryItsConvertedAmountProvisionalFlagAndRateDate(t *testing.T) {
	a := newApp(t)
	a.storeRates(t, "RSD 2026-02-26 117", "RSD 2026-02-27 117.5", "USD 2026-02-27 1.25")
	ana := a.owner(t, email)

	thursday, _ := a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-02-26"))
	friday, _ := a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-02-27"))
	sunday, _ := a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-03-01"))
	inRSD, _ := a.record(t, ana, currencyEntry("income", ana.salary, 50000, "RSD", "2026-02-27"))
	early, _ := a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-01-15"))

	got := a.convertedEntries(t, ana, "RSD")

	want := map[string]*convertedJSON{
		thursday: {Amount: 117000, Currency: "RSD", RateDate: new("2026-02-26")},
		friday:   {Amount: 117500, Currency: "RSD", RateDate: new("2026-02-27")},
		sunday:   {Amount: 117500, Currency: "RSD", Provisional: true, RateDate: new("2026-02-27")},
		inRSD:    {Amount: 50000, Currency: "RSD"},
		early:    nil,
	}

	for id, w := range want {
		if g := got[id]; (g == nil) != (w == nil) || (g != nil && !sameConverted(*g, *w)) {
			t.Errorf("entry %s converted to %+v, want %+v", id, g, w)
		}
	}

	inUSD := a.convertedEntries(t, ana, "USD")
	if g := inUSD[inRSD]; g == nil || !sameConverted(*g, convertedJSON{Amount: 532, Currency: "USD", RateDate: new("2026-02-27")}) {
		t.Errorf("500.00 RSD in USD = %+v, want 5.32 USD at the rates of 2026-02-27", g)
	}

	for id, c := range a.convertedEntries(t, ana, "") {
		if c != nil {
			t.Errorf("entry %s converted to %+v without a display currency, want no conversion", id, c)
		}
	}
}

func sameConverted(a, b convertedJSON) bool {
	return a.Amount == b.Amount && a.Currency == b.Currency && a.Provisional == b.Provisional &&
		(a.RateDate == nil) == (b.RateDate == nil) && (a.RateDate == nil || *a.RateDate == *b.RateDate)
}

func TestTheSummaryTotalsEachKindInTheDisplayCurrencyMarkedWhenAnyPartIsProvisional(t *testing.T) {
	a := newApp(t)
	a.storeRates(t, "RSD 2026-02-26 117", "RSD 2026-02-27 117.5")
	ana := a.owner(t, email)

	a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-02-26"))
	a.record(t, ana, currencyEntry("expense", ana.groceries, -50000, "RSD", "2026-02-27"))
	a.record(t, ana, currencyEntry("income", ana.salary, 1000, "EUR", "2026-02-27"))
	a.record(t, ana, currencyEntry("income", ana.salary, 1000, "EUR", "2026-03-01"))

	res := a.do(t, request{path: "/api/entries/summary?displayCurrency=RSD&" + url.Values{"from": {"2026-02-01"}}.Encode(), cookie: ana.cookie})
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	var got struct {
		Count         int                `json:"count"`
		Totals        []totalJSON        `json:"totals"`
		DisplayTotals []displayTotalJSON `json:"displayTotals"`
	}
	if err := json.Unmarshal(res.body, &got); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	want := []displayTotalJSON{
		{convertedJSON{Amount: 117000 - 50000, Currency: "RSD"}, "expense"},
		{convertedJSON{Amount: 117500 + 117500, Currency: "RSD", Provisional: true, RateDate: new("2026-02-27")}, "income"},
	}

	if got.Count != 4 || !slices.EqualFunc(got.DisplayTotals, want, func(g, w displayTotalJSON) bool {
		return g.Kind == w.Kind && sameConverted(g.convertedJSON, w.convertedJSON)
	}) {
		t.Errorf("summary = %d entries, %+v; want 4 entries, %+v", got.Count, got.DisplayTotals, want)
	}

	if wantTyped := []totalJSON{{"expense", "EUR", 1000}, {"expense", "RSD", -50000}, {"income", "EUR", 2000}}; !slices.Equal(got.Totals, wantTyped) {
		t.Errorf("totals as typed = %+v, want %+v", got.Totals, wantTyped)
	}
}

func TestAnUnsupportedDisplayCurrencyAnswers400(t *testing.T) {
	a := newApp(t)
	a.storeRates(t, "RSD 2026-02-26 117")
	ana := a.owner(t, email)
	a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-02-26"))

	for _, path := range []string{"/api/entries?displayCurrency=XYZ", "/api/entries/summary?displayCurrency=XYZ"} {
		res := a.do(t, request{path: path, cookie: ana.cookie})

		assertStatus(t, res, http.StatusBadRequest)
		assertProblem(t, res, http.StatusBadRequest)
	}
}

func TestThePrimaryCurrencyIsADisplayCurrencyBeforeTheFirstRateSync(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	id, _ := a.record(t, ana, entryBody("expense", ana.groceries, 1000, "2026-02-26", "", ""))

	if got := a.convertedEntries(t, ana, "RSD")[id]; got == nil || !sameConverted(*got, convertedJSON{Amount: 1000, Currency: "RSD"}) {
		t.Errorf("10.00 RSD in RSD before any sync = %+v, want 1000 RSD", got)
	}
}

func TestRecentCurrenciesAreTheUsersOwnMostRecentlyRecordedFirst(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	ana := a.owner(t, email)
	bob := a.owner(t, "bob@example.test")

	for i, currency := range []string{"USD", "RSD", "EUR"} {
		a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, currency, "2026-02-26"))
		a.advance(time.Duration(i+1) * time.Minute)
	}

	a.record(t, bob, currencyEntry("expense", bob.groceries, 1000, "JPY", "2026-02-26"))

	for o, want := range map[owner][]string{ana: {"EUR", "RSD", "USD"}, bob: {"JPY"}} {
		res := a.do(t, request{path: "/api/entries/currencies", cookie: o.cookie})
		assertStatus(t, res, http.StatusOK)
		assertMatchesSpec(t, res)

		var got []string
		if err := json.Unmarshal(res.body, &got); err != nil || !slices.Equal(got, want) {
			t.Errorf("recent currencies = %v (%v), want %v", got, err, want)
		}
	}
}
