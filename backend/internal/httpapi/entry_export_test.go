package httpapi_test

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
)

const exportHeader = "kind,entry_date,amount,currency,vendor,category,note,converted_amount,converted_currency,provisional"

func (a *app) export(t *testing.T, o owner, query url.Values) response {
	t.Helper()

	res := a.do(t, request{path: "/api/entries/export?" + query.Encode(), cookie: o.cookie})
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	return res
}

func exportedRows(t *testing.T, res response) [][]string {
	t.Helper()

	records, err := csv.NewReader(bytes.NewReader(res.body)).ReadAll()
	if err != nil {
		t.Fatalf("parse the CSV: %v (%s)", err, res.body)
	}

	if got := strings.Join(records[0], ","); got != exportHeader {
		t.Fatalf("header = %s, want %s", got, exportHeader)
	}

	return records[1:]
}

func exportedNotes(t *testing.T, res response) []string {
	t.Helper()

	rows := exportedRows(t, res)

	notes := make([]string, len(rows))
	for i, row := range rows {
		notes[i] = row[6]
	}

	return notes
}

func TestAnExportHoldsExactlyTheEntriesListedForTheSameSearchAndFilters(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	kafici := a.addCategory(t, ana.id, category.Category{Kind: category.Expense, Name: "Kafići", Position: 2}).ID

	_, kafeterija := a.record(t, ana, entryBody("expense", ana.groceries, 178080, "2026-02-27", "Kafeterija", "beans"))
	a.record(t, ana, entryBody("expense", kafici, 25000, "2026-02-28", "", "Šoljica kafe"))
	a.record(t, ana, entryBody("expense", ana.groceries, -19900, "2026-02-20", "Kafeterija", "cracked mug"))
	a.record(t, ana, entryBody("income", ana.salary, 14500000, "2026-02-25", "", "kafe money"))
	a.record(t, ana, entryBody("expense", ana.groceries, 5000, "2026-03-01", "", "bread"))
	deleted, _ := a.record(t, ana, entryBody("expense", ana.groceries, 6000, "2026-02-26", "Kafeterija", "kafe by mistake"))
	a.deleteEntry(t, ana, deleted)

	for name, tc := range map[string]struct {
		query url.Values
		want  []string
	}{
		"nothing active":          {url.Values{}, []string{"bread", "Šoljica kafe", "beans", "kafe money", "cracked mug"}},
		"text":                    {url.Values{"q": {"kafe"}}, []string{"Šoljica kafe", "beans", "kafe money", "cracked mug"}},
		"text and kind":           {url.Values{"q": {"KAFIC"}, "kind": {"expense"}}, []string{"Šoljica kafe"}},
		"amount":                  {url.Values{"q": {"1,780.80"}}, []string{"beans"}},
		"categories and period":   {url.Values{"categoryId": {ana.groceries.String(), kafici.String()}, "from": {"2026-02-21"}, "to": {"2026-02-28"}}, []string{"Šoljica kafe", "beans"}},
		"vendor and refunds only": {url.Values{"vendorId": {kafeterija}, "refunds": {"true"}}, []string{"cracked mug"}},
		"nothing matches":         {url.Values{"q": {"tea"}}, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := exportedNotes(t, a.export(t, ana, tc.query)); !slices.Equal(got, tc.want) {
				t.Errorf("exported %q, want %q", got, tc.want)
			}

			entries := a.listEntries(t, ana, "?"+tc.query.Encode()).Entries

			listed := make([]string, len(entries))
			for i, e := range entries {
				listed[i] = e.Note
			}

			if !slices.Equal(listed, tc.want) {
				t.Errorf("listed %q, want %q", listed, tc.want)
			}
		})
	}
}

func TestAnExportHoldsMoreEntriesThanAPageOfTheList(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	repo := entry.NewPostgres(a.db.Queries())

	for i := range 101 {
		if err := repo.Create(t.Context(), ana.id, entry.Entry{
			ID: uuid.Must(uuid.NewV7()), Kind: category.Expense, Amount: 100, Currency: "RSD", CategoryID: ana.groceries,
			EntryDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i), CreatedAt: a.clock(),
		}); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	if got := len(exportedRows(t, a.export(t, ana, nil))); got != 101 {
		t.Errorf("exported %d entries, want all 101", got)
	}
}

func TestAnExportGivesEachAmountAsTypedAndInTheDisplayCurrency(t *testing.T) {
	a := newApp(t)
	a.storeRates(t, "RSD 2026-02-27 117.5", "JPY 2026-02-27 160")
	ana := a.owner(t, email)

	a.record(t, ana, currencyEntry("expense", ana.groceries, -1250, "EUR", "2026-02-27"))
	a.record(t, ana, currencyEntry("income", ana.salary, 1600, "JPY", "2026-02-28"))
	a.record(t, ana, currencyEntry("expense", ana.groceries, 178080, "RSD", "2026-03-01"))
	a.record(t, ana, currencyEntry("expense", ana.groceries, 1000, "EUR", "2026-01-15"))

	for display, want := range map[string]string{
		"RSD": `expense,2026-03-01,1780.80,RSD,,Groceries,,1780.80,RSD,false
income,2026-02-28,1600,JPY,,Salary,,1175.00,RSD,true
expense,2026-02-27,-12.50,EUR,,Groceries,,-1468.75,RSD,false
expense,2026-01-15,10.00,EUR,,Groceries,,,,`,
		"JPY": `expense,2026-03-01,1780.80,RSD,,Groceries,,2425,JPY,true
income,2026-02-28,1600,JPY,,Salary,,1600,JPY,false
expense,2026-02-27,-12.50,EUR,,Groceries,,-2000,JPY,false
expense,2026-01-15,10.00,EUR,,Groceries,,,,`,
	} {
		t.Run(display, func(t *testing.T) {
			res := a.export(t, ana, url.Values{"displayCurrency": {display}})
			assertBody(t, res, strings.ReplaceAll(exportHeader+"\n"+want+"\n", "\n", "\r\n"))
		})
	}

	inPrimary := a.export(t, ana, nil)
	assertBody(t, inPrimary, string(a.export(t, ana, url.Values{"displayCurrency": {"RSD"}}).body))

	unsupported := a.do(t, request{path: "/api/entries/export?displayCurrency=XYZ", cookie: ana.cookie})
	assertStatus(t, unsupported, http.StatusBadRequest)
	assertProblem(t, unsupported, http.StatusBadRequest)
}

func TestTheFirstSevenColumnsOfAnExportRoundTripExactly(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	quoted := a.addCategory(t, ana.id, category.Category{Kind: category.Expense, Name: `Kafa, čaj i "ostalo"`, Position: 2}).ID

	notes := []string{
		"Šoljica za kafu, čaj i žvake; đumbir, ćevapi",
		`he said "hi", twice ""`,
		`"`,
		"first line\nsecond, line\n\nfourth \"line\"",
		"=SUM(A1:A9)",
		"-5",
		"tab\tand emoji ☕",
		"old Mac\rline",
		"",
	}

	want := make([][]string, len(notes))

	for i, note := range notes {
		date := fmt.Sprintf("2026-02-%02d", 28-i)
		a.record(t, ana, entryBody("expense", quoted, int64(-1250-i), date, `Pekara "Kod Đoke", Niš`, note))
		want[i] = []string{"expense", date, fmt.Sprintf("-12.%d", 50+i), "RSD", `Pekara "Kod Đoke", Niš`, `Kafa, čaj i "ostalo"`, note}
	}

	res := a.export(t, ana, nil)

	rows := exportedRows(t, res)
	if len(rows) != len(want) {
		t.Fatalf("exported %d rows, want %d", len(rows), len(want))
	}

	for i, row := range rows {
		if !slices.Equal(row[:7], want[i]) {
			t.Errorf("row %d = %q, want %q", i, row[:7], want[i])
		}
	}

	if bytes.HasPrefix(res.body, []byte("\xef\xbb\xbf")) {
		t.Error("the file starts with a byte order mark")
	}
}

// Go's CSV reader turns a CRLF inside a field into LF, so this test looks at the bytes.
func TestAnExportKeepsTheLineBreaksOfANoteAsTheyAre(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	a.record(t, ana, entryBody("expense", ana.groceries, 100, "2026-02-28", "", "one\r\ntwo\nthree"))

	assertBody(t, a.export(t, ana, nil),
		exportHeader+"\r\nexpense,2026-02-28,1.00,RSD,,Groceries,\"one\r\ntwo\nthree\",1.00,RSD,false\r\n")
}

func TestAnExportNeverContainsAnotherUsersEntries(t *testing.T) {
	a := newApp(t)
	ana, boris := a.owner(t, email), a.owner(t, "boris@example.test")
	a.record(t, ana, entryBody("expense", ana.groceries, 178080, "2026-02-27", "Kafeterija", "ana's beans"))
	a.record(t, boris, entryBody("expense", boris.groceries, 5000, "2026-02-27", "", "boris's bread"))

	if got := exportedNotes(t, a.export(t, boris, nil)); !slices.Equal(got, []string{"boris's bread"}) {
		t.Errorf("Boris exported %q, want only his own entry", got)
	}

	if got := exportedNotes(t, a.export(t, boris, url.Values{"categoryId": {ana.groceries.String()}})); len(got) != 0 {
		t.Errorf("Boris exported %q through Ana's category, want nothing", got)
	}
}

func TestAnExportIsADownloadNamedByTodayInTheUsersTimeZone(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	// 23:30 UTC on 1 March is 00:30 on 2 March in Belgrade.
	a.advance(13*time.Hour + 30*time.Minute)

	res := a.export(t, ana, nil)

	if got, want := res.Header.Get("Content-Disposition"), `attachment; filename="spendulum-entries-2026-03-02.csv"`; got != want {
		t.Errorf("Content-Disposition = %s, want %s", got, want)
	}

	if got := res.Header.Get("Content-Type"); got != "text/csv" {
		t.Errorf("Content-Type = %s, want text/csv", got)
	}
}
