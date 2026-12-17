package httpapi_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

type settingsJSON struct {
	PrimaryCurrency string `json:"primaryCurrency"`
	TimeZone        string `json:"timeZone"`
}

func decodeSettings(t *testing.T, res response) settingsJSON {
	t.Helper()

	assertStatus(t, res, http.StatusOK)
	assertMatchesSpec(t, res)

	var s settingsJSON
	if err := json.Unmarshal(res.body, &s); err != nil {
		t.Fatalf("body: %v", err)
	}

	return s
}

func (a *app) settings(t *testing.T, c *http.Cookie) settingsJSON {
	t.Helper()

	return decodeSettings(t, a.do(t, request{path: "/api/settings", cookie: c}))
}

func (a *app) changeSettings(t *testing.T, c *http.Cookie, body string) response {
	t.Helper()

	return a.do(t, request{method: http.MethodPatch, path: "/api/settings", json: body, cookie: c})
}

func TestSettingsAnswerThePrimaryCurrencyAndTimeZone(t *testing.T) {
	a := newApp(t)
	a.account(t)

	if got, want := a.settings(t, a.login(t)), (settingsJSON{"RSD", "Europe/Belgrade"}); got != want {
		t.Errorf("settings = %+v, want %+v", got, want)
	}
}

func TestASavedSettingIsWhatTheNextRequestReads(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	a.account(t)
	c := a.login(t)

	for _, step := range []struct {
		body string
		want settingsJSON
	}{
		{`{"timeZone":"America/New_York"}`, settingsJSON{"RSD", "America/New_York"}},
		{`{"primaryCurrency":"EUR"}`, settingsJSON{"EUR", "America/New_York"}},
		{`{"primaryCurrency":"USD","timeZone":"Asia/Calcutta"}`, settingsJSON{"USD", "Asia/Calcutta"}},
	} {
		if got := decodeSettings(t, a.changeSettings(t, c, step.body)); got != step.want {
			t.Errorf("saving %s answers %+v, want %+v", step.body, got, step.want)
		}

		if got := a.settings(t, c); got != step.want {
			t.Errorf("settings after %s = %+v, want %+v", step.body, got, step.want)
		}
	}
}

func TestChangingThePrimaryCurrencyChangesNoEntryAndNewEntriesStartInIt(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	ana := a.owner(t, email)

	assertStatus(t, a.createEntry(t, ana, "k1", expenseJSON(ana.groceries, 178080, "2026-02-27", "bread")), http.StatusCreated)
	assertStatus(t, a.createEntry(t, ana, "k2", currencyEntry("expense", ana.groceries, 500, "USD", "2026-02-28")), http.StatusCreated)

	before := a.listEntries(t, ana, "")

	assertStatus(t, a.changeSettings(t, ana.cookie, `{"primaryCurrency":"EUR"}`), http.StatusOK)

	if after := a.listEntries(t, ana, ""); !reflect.DeepEqual(after, before) {
		t.Errorf("entries after the change = %+v, want them as before: %+v", after, before)
	}

	if got := decodeEntry(t, a.createEntry(t, ana, "k3", expenseJSON(ana.groceries, 450, "2026-03-01", ""))); got.Currency != "EUR" {
		t.Errorf("a new entry is in %s, want EUR", got.Currency)
	}
}

func TestSettingsRefuseACurrencyOrTimeZoneThatDoesNotExist(t *testing.T) {
	for body, detail := range map[string]string{
		`{"primaryCurrency":"EUR","timeZone":"Local"}`:      "The time zone is not an IANA time zone.",
		`{"primaryCurrency":"XXX","timeZone":"Asia/Tokyo"}`: "The primary currency is not one the exchange-rate provider supports.",
	} {
		t.Run(body, func(t *testing.T) {
			a := newApp(t)
			a.storeRates(t)
			a.account(t)
			c := a.login(t)

			res := a.changeSettings(t, c, body)

			assertStatus(t, res, http.StatusUnprocessableEntity)
			assertMatchesSpec(t, res)

			if got := problemDetail(t, res); got != detail {
				t.Errorf("detail = %q, want %q", got, detail)
			}

			if got, want := a.settings(t, c), (settingsJSON{"RSD", "Europe/Belgrade"}); got != want {
				t.Errorf("settings after a refused change = %+v, want %+v", got, want)
			}
		})
	}
}

func TestOneUserChangingSettingsLeavesAnotherUsersUnchanged(t *testing.T) {
	a := newApp(t)
	a.storeRates(t)
	ana, boris := a.owner(t, email), a.owner(t, "boris@example.test")

	assertStatus(t, a.changeSettings(t, boris.cookie, `{"primaryCurrency":"USD","timeZone":"America/New_York"}`), http.StatusOK)

	if got, want := a.settings(t, ana.cookie), (settingsJSON{"RSD", "Europe/Belgrade"}); got != want {
		t.Errorf("Ana's settings = %+v, want %+v", got, want)
	}
}
