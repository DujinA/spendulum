package httpapi_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/DujinA/spendulum/backend/internal/category"
)

func (a *app) changeVendor(t *testing.T, o owner, id, body string) response {
	t.Helper()

	return a.do(t, request{method: http.MethodPatch, path: "/api/vendors/" + id, json: body, cookie: o.cookie})
}

// managedVendors lists what More → Vendors shows for the typed name: archived vendors too, with use counts of either kind.
func (a *app) managedVendors(t *testing.T, o owner, name string) []vendorJSON {
	t.Helper()

	query := url.Values{"includeArchived": {"true"}}
	if name != "" {
		query.Set("name", name)
	}

	res := a.do(t, request{path: "/api/vendors?" + query.Encode(), cookie: o.cookie})
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	var m vendorMatchesJSON
	if err := json.Unmarshal(res.body, &m); err != nil {
		t.Fatalf("body: %v", err)
	}

	if m.Match != nil {
		return append([]vendorJSON{*m.Match}, m.Vendors...)
	}

	return m.Vendors
}

// listed reads vendors as "name count", with " (archived)" after an archived one.
func listed(vs []vendorJSON) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = fmt.Sprintf("%s %d", v.Name, v.UseCount)
		if v.Archived {
			out[i] += " (archived)"
		}
	}

	return out
}

func (a *app) deleteVendor(t *testing.T, o owner, id string) response {
	t.Helper()

	return a.do(t, request{method: http.MethodDelete, path: "/api/vendors/" + id, cookie: o.cookie})
}

func (a *app) mergeVendor(t *testing.T, o owner, id, survivorID string) response {
	t.Helper()

	return a.do(t, request{method: http.MethodPost, path: "/api/vendors/" + id + "/merge", json: fmt.Sprintf(`{"survivorId":%q}`, survivorID), cookie: o.cookie})
}

func decodeProblemDetail(t *testing.T, res response) string {
	t.Helper()

	var p struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(res.body, &p); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	return p.Detail
}

func decodeVendor(t *testing.T, res response) vendorJSON {
	t.Helper()

	var v vendorJSON
	if err := json.Unmarshal(res.body, &v); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	return v
}

// entryVendorName answers the vendor name the entry is read back with, or "" without one.
func (a *app) entryVendorName(t *testing.T, o owner, id string) string {
	t.Helper()

	res := a.do(t, request{path: "/api/entries/" + id, cookie: o.cookie})
	assertStatus(t, res, http.StatusOK)

	if e := decodeEdited(t, res); e.VendorName != nil {
		return *e.VendorName
	}

	return ""
}

func TestARenameToAFreeNameRenamesTheVendorAndItsEntriesFollow(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	first := a.spend(t, ana, "Maxi", "2026-03-01")
	second := a.spend(t, ana, "Maxi", "2026-03-02")

	res := a.changeVendor(t, ana, *first.VendorID, `{"name":"  Maxi Market "}`)
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	if got := decodeVendor(t, res); got.ID != *first.VendorID || got.Name != "Maxi Market" || got.UseCount != 2 || got.Archived {
		t.Errorf("renamed vendor = %+v, want %s named Maxi Market with 2 uses", got, *first.VendorID)
	}

	for _, e := range []entryWithVendorJSON{first, second} {
		if got := a.entryVendorName(t, ana, e.ID); got != "Maxi Market" {
			t.Errorf("entry %s has vendor %q, want Maxi Market", e.ID, got)
		}
	}

	if m := a.searchVendors(t, ana, "expense", "maxi market"); m.Match == nil || m.Match.ID != *first.VendorID {
		t.Errorf("search by the new name = %+v, want the renamed vendor as the match", m)
	}

	res = a.changeVendor(t, ana, *first.VendorID, `{"name":"MAXI market"}`)
	assertStatus(t, res, http.StatusOK)

	if got := decodeVendor(t, res); got.Name != "MAXI market" {
		t.Errorf("a variant of its own name = %+v, want it renamed to MAXI market", got)
	}
}

func TestARenameToAnotherVendorsKeyAnswers409NamingThatVendorAndChangesNothing(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	maxy := a.spend(t, ana, "Maxy", "2026-03-01")
	maxi := a.spend(t, ana, "Maxi", "2026-03-01")
	a.spend(t, ana, "Maxi", "2026-03-02")

	res := a.changeVendor(t, ana, *maxy.VendorID, `{"name":"MAXI ","archived":true}`)
	assertStatus(t, res, http.StatusConflict)
	assertMatchesSpec(t, res)
	assertProblem(t, res, http.StatusConflict)

	var taken struct {
		Detail string     `json:"detail"`
		Vendor vendorJSON `json:"vendor"`
	}
	if err := json.Unmarshal(res.body, &taken); err != nil {
		t.Fatalf("body: %v", err)
	}

	if taken.Vendor.ID != *maxi.VendorID || taken.Vendor.Name != "Maxi" || taken.Vendor.UseCount != 2 {
		t.Errorf("409 names %+v, want Maxi %s with 2 uses", taken.Vendor, *maxi.VendorID)
	}

	if want := "A vendor named “Maxi” already exists."; taken.Detail != want {
		t.Errorf("detail = %q, want %q", taken.Detail, want)
	}

	if got := a.entryVendorName(t, ana, maxy.ID); got != "Maxy" {
		t.Errorf("entry has vendor %q, want Maxy unchanged", got)
	}

	if got := vendorNames(a.searchVendors(t, ana, "expense", "").Vendors); !slices.Equal(got, []string{"Maxi", "Maxy"}) {
		t.Errorf("vendors = %v, want Maxi and Maxy, neither archived", got)
	}
}

func TestAnArchivedVendorLeavesTheVendorSheetsListButItsExactNameStillFindsIt(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	knjizara := a.spend(t, ana, "Stara Knjižara", "2026-03-01")
	a.spend(t, ana, "Maxi", "2026-03-01")

	res := a.changeVendor(t, ana, *knjizara.VendorID, `{"archived":true}`)
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	if got := decodeVendor(t, res); !got.Archived || got.Name != "Stara Knjižara" {
		t.Errorf("archived vendor = %+v, want Stara Knjižara archived", got)
	}

	if got := vendorNames(a.searchVendors(t, ana, "expense", "").Vendors); !slices.Equal(got, []string{"Maxi"}) {
		t.Errorf("the sheet lists %v, want only Maxi", got)
	}

	if m := a.searchVendors(t, ana, "expense", "stara knjizara"); m.Match == nil || m.Match.ID != *knjizara.VendorID || !m.Match.Archived {
		t.Errorf("search by its exact name = %+v, want the archived vendor as the match", m)
	}

	if got := a.entryVendorName(t, ana, knjizara.ID); got != "Stara Knjižara" {
		t.Errorf("entry has vendor %q, want the archived vendor to stay on it", got)
	}

	assertStatus(t, a.changeVendor(t, ana, *knjizara.VendorID, `{"archived":false}`), http.StatusOK)

	if got := vendorNames(a.searchVendors(t, ana, "expense", "").Vendors); !slices.Equal(got, []string{"Maxi", "Stara Knjižara"}) {
		t.Errorf("after unarchiving the sheet lists %v, want both", got)
	}
}

func TestMoreVendorsListsEveryVendorArchivedOnesTooWithItsUseCountOfEitherKind(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	a.spend(t, ana, "Maxi", "2026-03-01")
	a.spend(t, ana, "Maxi", "2026-03-02")
	a.createEntry(t, ana, "salary", fmt.Sprintf(`{"kind":"income","amount":100,"categoryId":%q,"entryDate":"2026-03-01","vendorName":"Maxi"}`, ana.salary))
	gone := a.spend(t, ana, "Maxi", "2026-03-03")
	lidl := a.spend(t, ana, "Lidl", "2026-03-01")
	a.spend(t, ana, "Kafeterija", "2026-03-01")

	assertStatus(t, a.deleteEntry(t, ana, gone.ID), http.StatusNoContent)
	assertStatus(t, a.changeVendor(t, ana, *lidl.VendorID, `{"archived":true}`), http.StatusOK)

	if got, want := listed(a.managedVendors(t, ana, "")), []string{"Maxi 3", "Kafeterija 1", "Lidl 1 (archived)"}; !slices.Equal(got, want) {
		t.Errorf("More → Vendors = %q, want %q", got, want)
	}

	for typed, want := range map[string][]string{
		"LI":    {"Lidl 1 (archived)"},
		"Lidl!": {"Lidl 1 (archived)"},
		"a":     {"Maxi 3", "Kafeterija 1"},
		"zzz":   {},
	} {
		if got := listed(a.managedVendors(t, ana, typed)); !slices.Equal(got, want) {
			t.Errorf("More → Vendors for %q = %q, want %q", typed, got, want)
		}
	}
}

func TestDeletingAVendorWithNoEntriesRemovesIt(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	e := a.spend(t, ana, "Mesara", "2026-03-01")
	a.spend(t, ana, "Maxi", "2026-03-01")

	assertStatus(t, a.editEntry(t, ana, e.ID, changeJSON(ana.groceries, 100, "2026-03-01", "Maxi", "")), http.StatusOK)

	res := a.deleteVendor(t, ana, *e.VendorID)
	assertStatus(t, res, http.StatusNoContent)
	assertMatchesSpec(t, res)

	if got := listed(a.managedVendors(t, ana, "")); !slices.Equal(got, []string{"Maxi 2"}) {
		t.Errorf("More → Vendors = %q, want only Maxi", got)
	}

	res = a.deleteVendor(t, ana, *e.VendorID)
	assertStatus(t, res, http.StatusNotFound)
	assertMatchesSpec(t, res)
}

func TestDeletingAVendorWithEntriesDeletedOnesIncludedAnswers409AndKeepsIt(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	maxi := a.spend(t, ana, "Maxi", "2026-03-01")
	lidl := a.spend(t, ana, "Lidl", "2026-03-01")

	assertStatus(t, a.deleteEntry(t, ana, lidl.ID), http.StatusNoContent)

	for _, e := range []entryWithVendorJSON{maxi, lidl} {
		res := a.deleteVendor(t, ana, *e.VendorID)
		assertStatus(t, res, http.StatusConflict)
		assertMatchesSpec(t, res)
		assertProblem(t, res, http.StatusConflict)

		want := "This vendor still has entries, deleted ones included, so it cannot be deleted. Archive it or merge it into another vendor instead."
		if got := decodeProblemDetail(t, res); got != want {
			t.Errorf("detail = %q, want %q", got, want)
		}
	}

	if got := listed(a.managedVendors(t, ana, "")); !slices.Equal(got, []string{"Maxi 1", "Lidl 0"}) {
		t.Errorf("More → Vendors = %q, want both vendors kept", got)
	}

	if got := decodeEdited(t, a.restoreEntry(t, ana, lidl.ID)); got.VendorName == nil || *got.VendorName != "Lidl" {
		t.Errorf("restored entry = %+v, want it back with Lidl", got)
	}
}

func TestAMergeMovesEveryEntryDeletedOnesTooToTheSurvivorAndDeletesTheVendorWithoutAnAlias(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	eatingOut := a.addCategory(t, ana.id, category.Category{Kind: category.Expense, Name: "Eating out", Position: 2})
	maxi := a.spend(t, ana, "Maxi", "2026-03-01")
	maxy := a.recorded(t, ana, fmt.Sprintf(`{"kind":"expense","amount":100,"categoryId":%q,"entryDate":"2026-03-05","vendorName":"Maxy"}`, eatingOut.ID))
	gone := a.spend(t, ana, "Maxy", "2026-03-02")
	maxyID := *gone.VendorID

	assertStatus(t, a.deleteEntry(t, ana, gone.ID), http.StatusNoContent)

	res := a.mergeVendor(t, ana, maxyID, *maxi.VendorID)
	assertStatus(t, res, http.StatusNoContent)
	assertMatchesSpec(t, res)

	if got := a.entryVendorName(t, ana, maxy.ID); got != "Maxi" {
		t.Errorf("Maxy's entry has vendor %q, want Maxi", got)
	}

	if got := decodeEdited(t, a.restoreEntry(t, ana, gone.ID)); got.VendorName == nil || *got.VendorName != "Maxi" {
		t.Errorf("Maxy's deleted entry, restored = %+v, want it moved to Maxi", got)
	}

	if got := listed(a.managedVendors(t, ana, "")); !slices.Equal(got, []string{"Maxi 3"}) {
		t.Errorf("More → Vendors = %q, want only Maxi with all 3 entries", got)
	}

	if m := a.searchVendors(t, ana, "expense", "Maxi"); m.Match == nil || m.Match.Latest == nil || m.Match.Latest.CategoryName != "Eating out" {
		t.Errorf("the sheet's Maxi = %+v, want its latest entry now Maxy's in Eating out", m.Match)
	}

	if m := a.searchVendors(t, ana, "expense", "maxy"); m.Match != nil {
		t.Errorf("search for the merged name = %+v, want no match", m)
	}

	if again := a.spend(t, ana, "Maxy", "2026-03-06"); *again.VendorID == *maxi.VendorID || *again.VendorID == maxyID {
		t.Errorf("an entry for Maxy after the merge has vendor %s, want a new vendor", *again.VendorID)
	}
}

func TestMergingAVendorIntoItselfAnswers422AndChangesNothing(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	maxi := a.spend(t, ana, "Maxi", "2026-03-01")

	res := a.mergeVendor(t, ana, *maxi.VendorID, *maxi.VendorID)
	assertStatus(t, res, http.StatusUnprocessableEntity)
	assertMatchesSpec(t, res)
	assertProblem(t, res, http.StatusUnprocessableEntity)

	if got := listed(a.managedVendors(t, ana, "")); !slices.Equal(got, []string{"Maxi 1"}) {
		t.Errorf("More → Vendors = %q, want Maxi kept", got)
	}
}

func TestAnotherUserRenamingMergingOrDeletingAVendorGets404AndChangesNothing(t *testing.T) {
	a := newApp(t)
	ana, bob := a.owner(t, email), a.owner(t, "bob@example.test")
	anas := a.spend(t, ana, "Maxi", "2026-03-01")
	bobs := a.spend(t, bob, "Lidl", "2026-03-01")

	for name, res := range map[string]response{
		"rename":                  a.changeVendor(t, bob, *anas.VendorID, `{"name":"Mine now"}`),
		"archive":                 a.changeVendor(t, bob, *anas.VendorID, `{"archived":true}`),
		"delete":                  a.deleteVendor(t, bob, *anas.VendorID),
		"merge Ana's into his":    a.mergeVendor(t, bob, *anas.VendorID, *bobs.VendorID),
		"merge his into Ana's":    a.mergeVendor(t, bob, *bobs.VendorID, *anas.VendorID),
		"merge Ana's into itself": a.mergeVendor(t, bob, *anas.VendorID, *anas.VendorID),
	} {
		assertStatus(t, res, http.StatusNotFound)
		assertMatchesSpec(t, res)
		assertProblem(t, res, http.StatusNotFound)

		if t.Failed() {
			t.Fatalf("Bob's %s of Ana's vendor did not answer 404", name)
		}
	}

	if got := listed(a.managedVendors(t, ana, "")); !slices.Equal(got, []string{"Maxi 1"}) {
		t.Errorf("Ana's vendors = %q, want her Maxi unchanged", got)
	}

	if got := listed(a.managedVendors(t, bob, "")); !slices.Equal(got, []string{"Lidl 1"}) {
		t.Errorf("Bob's vendors = %q, want his Lidl unchanged", got)
	}

	res := a.changeVendor(t, bob, *bobs.VendorID, `{"name":"Maxi"}`)
	assertStatus(t, res, http.StatusOK)

	if got := a.entryVendorName(t, ana, anas.ID); got != "Maxi" {
		t.Errorf("Ana's entry has vendor %q, want her Maxi", got)
	}
}

func TestARenameToABlankNameOrOneWithoutALetterOrDigitAnswers422AndChangesNothing(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	maxi := a.spend(t, ana, "Maxi", "2026-03-01")

	for _, body := range []string{`{"name":"   "}`, `{"name":"!?"}`} {
		res := a.changeVendor(t, ana, *maxi.VendorID, body)
		assertStatus(t, res, http.StatusUnprocessableEntity)
		assertMatchesSpec(t, res)
		assertProblem(t, res, http.StatusUnprocessableEntity)
	}

	if got := a.entryVendorName(t, ana, maxi.ID); got != "Maxi" {
		t.Errorf("entry has vendor %q, want Maxi", got)
	}
}

func TestEachVendorCountsTheEntriesAMergeWouldMoveDeletedOnesIncluded(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	a.spend(t, ana, "Maxi", "2026-03-01")
	gone := a.spend(t, ana, "Maxi", "2026-03-02")
	lidl := a.spend(t, ana, "Lidl", "2026-03-01")

	assertStatus(t, a.deleteEntry(t, ana, gone.ID), http.StatusNoContent)
	assertStatus(t, a.deleteEntry(t, ana, lidl.ID), http.StatusNoContent)

	counts := map[string][2]int{}
	for _, v := range a.managedVendors(t, ana, "") {
		counts[v.Name] = [2]int{v.UseCount, v.EntryCount}
	}

	if want := map[string][2]int{"Maxi": {1, 2}, "Lidl": {0, 1}}; !maps.Equal(counts, want) {
		t.Errorf("use and entry counts = %v, want %v", counts, want)
	}

	res := a.changeVendor(t, ana, *lidl.VendorID, `{"archived":true}`)
	assertStatus(t, res, http.StatusOK)

	if got := decodeVendor(t, res); got.UseCount != 0 || got.EntryCount != 1 {
		t.Errorf("archived Lidl = %+v, want no use and 1 entry", got)
	}
}
