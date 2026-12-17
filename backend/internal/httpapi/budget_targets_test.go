package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (a *app) setTarget(t *testing.T, o owner, categoryID uuid.UUID, month, body string) response {
	t.Helper()

	return a.do(t, request{method: http.MethodPut, path: targetPath(categoryID) + "/" + month, json: body, cookie: o.cookie})
}

func (a *app) endTarget(t *testing.T, o owner, categoryID uuid.UUID, month string) response {
	t.Helper()

	return a.do(t, request{method: http.MethodDelete, path: targetPath(categoryID) + "/" + month, cookie: o.cookie})
}

func targetPath(categoryID uuid.UUID) string {
	return "/api/categories/" + categoryID.String() + "/budget-target"
}

func (a *app) mustSetTarget(t *testing.T, o owner, categoryID uuid.UUID, month, body string) {
	t.Helper()

	res := a.setTarget(t, o, categoryID, month, body)
	assertStatus(t, res, http.StatusNoContent)
	assertMatchesSpec(t, res)
}

func (a *app) assertVersions(t *testing.T, o owner, categoryID uuid.UUID, want ...string) {
	t.Helper()

	res := a.do(t, request{path: targetPath(categoryID), cookie: o.cookie})
	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	var versions []struct {
		StartMonth string `json:"startMonth"`
		Target     *struct {
			Amount   int64  `json:"amount"`
			Currency string `json:"currency"`
		} `json:"target"`
	}
	if err := json.Unmarshal(res.body, &versions); err != nil {
		t.Fatalf("body: %v (%s)", err, res.body)
	}

	got := make([]string, len(versions))
	for i, v := range versions {
		got[i] = v.StartMonth + " no target"
		if v.Target != nil {
			got[i] = fmt.Sprintf("%s %d %s", v.StartMonth, v.Target.Amount, v.Target.Currency)
		}
	}

	if !slices.Equal(got, want) {
		t.Errorf("versions = %q, want %q", got, want)
	}
}

func TestChangingATargetFromAMonthStartsAVersionThereAndKeepsTheOthers(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	a.assertVersions(t, ana, ana.groceries)

	a.mustSetTarget(t, ana, ana.groceries, "2026-03", `{"amount":4500000,"currency":"RSD"}`)
	a.mustSetTarget(t, ana, ana.groceries, "2026-06", `{"amount":5000000,"currency":"RSD"}`)
	a.mustSetTarget(t, ana, ana.groceries, "2025-11", `{"amount":4000000,"currency":"RSD"}`)

	a.assertVersions(t, ana, ana.groceries, "2026-06 5000000 RSD", "2026-03 4500000 RSD", "2025-11 4000000 RSD")
}

func TestChangingATargetFromTheMonthOfAVersionReplacesThatVersion(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	ana := a.owner(t, email)

	a.mustSetTarget(t, ana, ana.groceries, "2026-01", `{"amount":4000000,"currency":"RSD"}`)
	a.mustSetTarget(t, ana, ana.groceries, "2026-03", `{"amount":4500000,"currency":"RSD"}`)
	a.mustSetTarget(t, ana, ana.groceries, "2026-03", `{"amount":40000,"currency":"EUR"}`)

	a.assertVersions(t, ana, ana.groceries, "2026-03 40000 EUR", "2026-01 4000000 RSD")
}

func TestNoTargetFromAMonthKeepsEarlierVersionsAndRemovesLaterOnes(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	a.mustSetTarget(t, ana, ana.groceries, "2026-01", `{"amount":4000000,"currency":"RSD"}`)
	a.mustSetTarget(t, ana, ana.groceries, "2026-05", `{"amount":4500000,"currency":"RSD"}`)
	a.mustSetTarget(t, ana, ana.groceries, "2026-09", `{"amount":5000000,"currency":"RSD"}`)

	for range 2 {
		res := a.endTarget(t, ana, ana.groceries, "2026-05")
		assertStatus(t, res, http.StatusNoContent)
		assertMatchesSpec(t, res)

		a.assertVersions(t, ana, ana.groceries, "2026-05 no target", "2026-01 4000000 RSD")
	}
}

func TestNoTargetFromAMonthThatHasNoneStillRemovesATargetThatStartsLater(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	a.mustSetTarget(t, ana, ana.groceries, "2026-06", `{"amount":5000000,"currency":"RSD"}`)
	assertStatus(t, a.endTarget(t, ana, ana.groceries, "2026-04"), http.StatusNoContent)

	a.assertVersions(t, ana, ana.groceries, "2026-04 no target")
}

func TestNoTargetFromAMonthWithoutATargetAddsNoVersionAndRemovesLaterOnes(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	assertStatus(t, a.endTarget(t, ana, ana.groceries, "2026-03"), http.StatusNoContent)
	a.assertVersions(t, ana, ana.groceries)

	a.mustSetTarget(t, ana, ana.groceries, "2026-01", `{"amount":4000000,"currency":"RSD"}`)
	assertStatus(t, a.endTarget(t, ana, ana.groceries, "2026-03"), http.StatusNoContent)
	a.mustSetTarget(t, ana, ana.groceries, "2026-08", `{"amount":5000000,"currency":"RSD"}`)
	assertStatus(t, a.endTarget(t, ana, ana.groceries, "2026-07"), http.StatusNoContent)
	a.assertVersions(t, ana, ana.groceries, "2026-07 no target", "2026-03 no target", "2026-01 4000000 RSD")

	assertStatus(t, a.endTarget(t, ana, ana.groceries, "2026-05"), http.StatusNoContent)
	a.assertVersions(t, ana, ana.groceries, "2026-03 no target", "2026-01 4000000 RSD")
}

func (a *app) archive(t *testing.T, o owner, categoryID uuid.UUID, archived bool) {
	t.Helper()

	res := a.updateCategory(t, o.cookie, categoryID.String(), fmt.Sprintf(`{"archived":%t}`, archived))
	assertStatus(t, res, http.StatusOK)
}

func TestArchivingACategoryEndsItsTargetFromTheCurrentMonthAndUnarchivingDoesNotBringItBack(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	bob := a.owner(t, "bob@example.test")

	for _, o := range []owner{ana, bob} {
		a.mustSetTarget(t, o, o.salary, "2026-01", `{"amount":20000000,"currency":"RSD"}`)
		a.mustSetTarget(t, o, o.salary, "2026-06", `{"amount":25000000,"currency":"RSD"}`)
	}

	a.archive(t, ana, ana.salary, true)
	a.assertVersions(t, ana, ana.salary, "2026-03 no target", "2026-01 20000000 RSD")

	a.advance(40 * 24 * time.Hour)
	ana.cookie, bob.cookie = a.login(t), a.loginAs(t, "bob@example.test")
	a.archive(t, ana, ana.salary, false)
	a.archive(t, ana, ana.salary, true)
	a.assertVersions(t, ana, ana.salary, "2026-03 no target", "2026-01 20000000 RSD")
	a.assertVersions(t, bob, bob.salary, "2026-06 25000000 RSD", "2026-01 20000000 RSD")

	a.mustSetTarget(t, ana, ana.salary, "2026-03", `{"amount":21000000,"currency":"RSD"}`)
	assertStatus(t, a.updateCategory(t, ana.cookie, ana.salary.String(), `{"name":"Old job","archived":true}`), http.StatusOK)
	a.assertVersions(t, ana, ana.salary, "2026-03 21000000 RSD", "2026-01 20000000 RSD")
}

func TestArchivingACategoryThatNeverHadATargetAddsNoVersion(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	a.archive(t, ana, ana.groceries, true)

	a.assertVersions(t, ana, ana.groceries)
}

func TestAChangeThatIsNotArchivingKeepsTheTarget(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	a.mustSetTarget(t, ana, ana.groceries, "2026-01", `{"amount":4000000,"currency":"RSD"}`)

	assertStatus(t, a.updateCategory(t, ana.cookie, ana.groceries.String(), `{"name":"Food shop"}`), http.StatusOK)
	a.archive(t, ana, ana.groceries, false)

	a.assertVersions(t, ana, ana.groceries, "2026-01 4000000 RSD")
}

func TestAnotherUsersCategoryAnswers404ForItsTarget(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	bob := a.owner(t, "bob@example.test")
	a.mustSetTarget(t, ana, ana.groceries, "2026-03", `{"amount":4000000,"currency":"RSD"}`)

	for name, res := range map[string]response{
		"list":    a.do(t, request{path: targetPath(ana.groceries), cookie: bob.cookie}),
		"set":     a.setTarget(t, bob, ana.groceries, "2026-03", `{"amount":1,"currency":"RSD"}`),
		"end":     a.endTarget(t, bob, ana.groceries, "2026-03"),
		"unknown": a.setTarget(t, bob, uuid.Must(uuid.NewV7()), "2026-03", `{"amount":1,"currency":"RSD"}`),
	} {
		t.Run(name, func(t *testing.T) {
			assertStatus(t, res, http.StatusNotFound)
			assertMatchesSpec(t, res)
			assertProblem(t, res, http.StatusNotFound)
		})
	}

	a.assertVersions(t, ana, ana.groceries, "2026-03 4000000 RSD")
}

func TestATargetNeedsAnAmountFromZeroAndASupportedOrPrimaryCurrency(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	ana := a.owner(t, email)

	for name, tc := range map[string]struct {
		body   string
		status int
	}{
		"zero":                 {`{"amount":0,"currency":"RSD"}`, http.StatusNoContent},
		"supported currency":   {`{"amount":100,"currency":"USD"}`, http.StatusNoContent},
		"negative":             {`{"amount":-1,"currency":"RSD"}`, http.StatusUnprocessableEntity},
		"too large":            {`{"amount":9007199254740992,"currency":"RSD"}`, http.StatusUnprocessableEntity},
		"unsupported currency": {`{"amount":100,"currency":"XYZ"}`, http.StatusUnprocessableEntity},
		"no currency":          {`{"amount":100}`, http.StatusUnprocessableEntity},
		"no amount":            {`{"currency":"RSD"}`, http.StatusUnprocessableEntity},
		"null amount":          {`{"amount":null,"currency":"RSD"}`, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			res := a.setTarget(t, ana, ana.groceries, "2026-03", tc.body)

			assertStatus(t, res, tc.status)
			assertMatchesSpec(t, res)
		})
	}
}

func TestAMalformedStartMonthAnswers400(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)

	for _, month := range []string{"2026-13", "2026-3", "2026-03-01", "march"} {
		t.Run(month, func(t *testing.T) {
			set := a.setTarget(t, ana, ana.groceries, month, `{"amount":100,"currency":"RSD"}`)
			assertStatus(t, set, http.StatusBadRequest)
			assertProblem(t, set, http.StatusBadRequest)

			end := a.endTarget(t, ana, ana.groceries, month)
			assertStatus(t, end, http.StatusBadRequest)
			assertProblem(t, end, http.StatusBadRequest)
		})
	}

	a.assertVersions(t, ana, ana.groceries)
}

func TestACategoryWithATargetButNoEntriesCanBeDeleted(t *testing.T) {
	a := newApp(t)
	ana := a.owner(t, email)
	a.mustSetTarget(t, ana, ana.groceries, "2026-03", `{"amount":100,"currency":"RSD"}`)

	res := a.do(t, request{method: http.MethodDelete, path: "/api/categories/" + ana.groceries.String(), cookie: ana.cookie})

	assertStatus(t, res, http.StatusNoContent)
	assertStatus(t, a.do(t, request{path: targetPath(ana.groceries), cookie: ana.cookie}), http.StatusNotFound)
}
