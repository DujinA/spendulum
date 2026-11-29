package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/DujinA/spendulum/backend/internal/category"
)

type totalJSON struct {
	Kind     string `json:"kind"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

type summaryJSON struct {
	Count  int         `json:"count"`
	Totals []totalJSON `json:"totals"`
}

func (a *app) entrySummary(t *testing.T, o owner, query url.Values) summaryJSON {
	t.Helper()

	res := a.do(t, request{path: "/api/entries/summary?" + query.Encode(), cookie: o.cookie})
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	var s summaryJSON
	if err := json.Unmarshal(res.body, &s); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	return s
}

// record creates an entry and answers its id and vendor id.
func (a *app) record(t *testing.T, o owner, body string) (id, vendorID string) {
	t.Helper()

	res := a.createEntry(t, o, body, body)
	assertStatus(t, res, http.StatusCreated)

	var e struct {
		ID       string `json:"id"`
		VendorID string `json:"vendorId"`
	}
	if err := json.Unmarshal(res.body, &e); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	return e.ID, e.VendorID
}

func entryBody(kind string, categoryID fmt.Stringer, amount int64, date, vendor, note string) string {
	return fmt.Sprintf(`{"kind":%q,"amount":%d,"categoryId":%q,"entryDate":%q,"vendorName":%q,"note":%q}`, kind, amount, categoryID, date, vendor, note)
}

func ids(entries []entryJSON) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}

	return out
}

func TestSearchAndFiltersNarrowTheListAndTheSummaryToTheSameEntries(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	kafici := a.addCategory(t, ana.id, category.Category{Kind: category.Expense, Name: "Kafići", Position: 2}).ID

	coffeeBeans, kafeterija := a.record(t, ana, entryBody("expense", ana.groceries, 178080, "2026-02-27", "Kafeterija", ""))
	cup, _ := a.record(t, ana, entryBody("expense", kafici, 25000, "2026-02-28", "", "Šoljica kafe"))
	refund, _ := a.record(t, ana, entryBody("expense", ana.groceries, -19900, "2026-02-20", "Kafeterija", "cracked mug"))
	pay, _ := a.record(t, ana, entryBody("income", ana.salary, 14500000, "2026-02-25", "", "kafe money"))
	a.record(t, ana, entryBody("expense", ana.groceries, 5000, "2026-03-01", "", "bread"))

	for name, tc := range map[string]struct {
		query   url.Values
		want    []string
		summary summaryJSON
	}{
		"text": {
			url.Values{"q": {"kafe"}},
			[]string{cup, coffeeBeans, pay, refund},
			summaryJSON{Count: 4, Totals: []totalJSON{{"expense", "RSD", 183180}, {"income", "RSD", 14500000}}},
		},
		"text and kind": {
			url.Values{"q": {"KAFIC"}, "kind": {"expense"}},
			[]string{cup},
			summaryJSON{Count: 1, Totals: []totalJSON{{"expense", "RSD", 25000}}},
		},
		"amount": {
			url.Values{"q": {"1,780.80"}},
			[]string{coffeeBeans},
			summaryJSON{Count: 1, Totals: []totalJSON{{"expense", "RSD", 178080}}},
		},
		"categories and period": {
			url.Values{"categoryId": {ana.groceries.String(), kafici.String()}, "from": {"2026-02-21"}, "to": {"2026-02-28"}},
			[]string{cup, coffeeBeans},
			summaryJSON{Count: 2, Totals: []totalJSON{{"expense", "RSD", 203080}}},
		},
		"vendor and refunds only": {
			url.Values{"vendorId": {kafeterija}, "refunds": {"true"}},
			[]string{refund},
			summaryJSON{Count: 1, Totals: []totalJSON{{"expense", "RSD", -19900}}},
		},
		"nothing matches": {
			url.Values{"q": {"tea"}},
			[]string{},
			summaryJSON{Count: 0, Totals: []totalJSON{}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ids(a.listEntries(t, ana, "?"+tc.query.Encode()).Entries); !slices.Equal(got, tc.want) {
				t.Errorf("listed %v, want %v", got, tc.want)
			}

			if got := a.entrySummary(t, ana, tc.query); got.Count != tc.summary.Count || !slices.Equal(got.Totals, tc.summary.Totals) {
				t.Errorf("summary = %+v, want %+v", got, tc.summary)
			}
		})
	}
}

func TestPagesOfASearchHoldOnlyItsMatches(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	var want []string
	for _, date := range []string{"2026-02-26", "2026-02-27", "2026-02-28"} {
		id, _ := a.record(t, ana, entryBody("expense", ana.groceries, 1000, date, "", "kafe "+date))
		a.record(t, ana, entryBody("expense", ana.groceries, 1000, date, "", "bread "+date))
		want = append([]string{id}, want...)
	}

	var got []string
	query := url.Values{"q": {"kafe"}, "limit": {"2"}}

	for range 3 {
		page := a.listEntries(t, ana, "?"+query.Encode())
		got = append(got, ids(page.Entries)...)

		if page.NextCursor == nil {
			break
		}

		query.Set("cursor", *page.NextCursor)
	}

	if !slices.Equal(got, want) {
		t.Errorf("paged through %v, want %v", got, want)
	}
}

func TestADeletedEntryNeverMatchesASearchNorTheSummary(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	kept, _ := a.record(t, ana, entryBody("expense", ana.groceries, 1000, "2026-02-27", "", "kafe"))
	deleted, _ := a.record(t, ana, entryBody("expense", ana.groceries, 2000, "2026-02-28", "", "kafe"))
	assertStatus(t, a.do(t, request{method: http.MethodDelete, path: "/api/entries/" + deleted, cookie: ana.cookie}), http.StatusNoContent)

	query := url.Values{"q": {"kafe"}}

	if got := ids(a.listEntries(t, ana, "?"+query.Encode()).Entries); !slices.Equal(got, []string{kept}) {
		t.Errorf("listed %v, want only %s", got, kept)
	}

	if got := a.entrySummary(t, ana, query); got.Count != 1 || !slices.Equal(got.Totals, []totalJSON{{"expense", "RSD", 1000}}) {
		t.Errorf("summary = %+v, want the kept entry only", got)
	}
}

func TestBSearchingAndFilteringNeverFindsAsEntries(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	bob := a.owner(t, "bob@example.test")
	_, anasVendor := a.record(t, ana, entryBody("expense", ana.groceries, 178080, "2026-02-27", "Kafeterija", "kafe"))
	bobs, _ := a.record(t, bob, entryBody("expense", bob.groceries, 1000, "2026-02-27", "", "bread"))

	for name, query := range map[string]url.Values{
		"text":              {"q": {"kafe"}},
		"amount":            {"q": {"1780.80"}},
		"A's category":      {"categoryId": {ana.groceries.String()}},
		"A's vendor":        {"vendorId": {anasVendor}},
		"A's vendor's name": {"q": {"Kafeterija"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := a.listEntries(t, bob, "?"+query.Encode()).Entries; len(got) != 0 {
				t.Errorf("B listed %+v, want none of A's entries", got)
			}

			if got := a.entrySummary(t, bob, query); got.Count != 0 || len(got.Totals) != 0 {
				t.Errorf("B's summary = %+v, want nothing", got)
			}
		})
	}

	if got := ids(a.listEntries(t, bob, "").Entries); !slices.Equal(got, []string{bobs}) {
		t.Errorf("B listed %v, want only B's own entry", got)
	}
}

func TestAMalformedFilterAnswers400ProblemJSON(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	for name, query := range map[string]string{
		"unknown kind":        "kind=transfer",
		"category id":         "categoryId=groceries",
		"vendor id":           "vendorId=42",
		"from date":           "from=2026-02-30",
		"to date":             "to=yesterday",
		"refunds not boolean": "refunds=maybe",
	} {
		t.Run(name, func(t *testing.T) {
			for _, path := range []string{"/api/entries?", "/api/entries/summary?"} {
				res := a.do(t, request{path: path + query, cookie: ana.cookie})

				assertStatus(t, res, http.StatusBadRequest)
				assertProblem(t, res, http.StatusBadRequest)
			}
		})
	}
}
