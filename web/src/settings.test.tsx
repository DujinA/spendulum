import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";

import { fakeEntriesApi, fakeEntry, fakeSessionApi, groceries, server, type FakeEntriesOptions } from "@/test/api";
import { renderApp } from "@/test/render";

// 00:30 on 1 March in Belgrade, 18:30 on 28 February in New York, 08:30 on 1 March on the device.
beforeEach(() => {
  vi.stubEnv("TZ", "Asia/Tokyo");
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-02-28T23:30:00Z") });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
});

async function openSettings(options: FakeEntriesOptions = {}) {
  fakeSessionApi({ loggedIn: true });
  const fake = fakeEntriesApi(options);
  const { router, queryClient } = renderApp("/more/settings");
  await screen.findByRole("heading", { level: 1, name: "Settings" });
  return { fake, router, queryClient };
}

function setting(name: string) {
  return screen.getByRole("button", { name: new RegExp(`^${name}`) });
}

async function openSheet(name: string) {
  await userEvent.click(setting(name));
  return screen.findByRole("dialog", { name });
}

async function pick(name: string, value: string) {
  const sheet = await openSheet(name);
  await userEvent.click(within(sheet).getByRole("button", { name: new RegExp(`^${value}`) }));
  await waitFor(() => {
    expect(sheet).not.toBeInTheDocument();
  });
}

async function goTo(tab: string) {
  await userEvent.click(within(screen.getByRole("navigation", { name: "Tabs" })).getByRole("link", { name: tab }));
}

async function recordOneExpense() {
  await goTo("Add entry");
  const keypad = await screen.findByRole("group", { name: "Keypad" });
  await userEvent.click(within(keypad).getByRole("button", { name: "5" }));
  await userEvent.click(screen.getByRole("button", { name: /^Category/ }));
  const sheet = await screen.findByRole("dialog", { name: "Category" });
  await userEvent.click(within(sheet).getByRole("button", { name: "Groceries" }));
  await waitFor(() => {
    expect(sheet).not.toBeInTheDocument();
  });
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByRole("heading", { level: 1, name: "Entries" });
}

describe("settings screen", () => {
  it("opens from More with the primary currency RSD and the time zone Europe/Belgrade", async () => {
    fakeSessionApi({ loggedIn: true });
    fakeEntriesApi();
    const { router } = renderApp("/more");

    await userEvent.click(await screen.findByRole("link", { name: "Settings" }));

    expect(await screen.findByRole("heading", { level: 1, name: "Settings" })).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/more/settings");
    expect(setting("Primary currency")).toHaveTextContent("RSD");
    expect(setting("Time zone")).toHaveTextContent("Europe/Belgrade");
  });

  it("offers every supported currency for the primary currency", async () => {
    await openSettings();

    const sheet = await openSheet("Primary currency");

    const codes = within(sheet).getByRole("list", { name: "Currencies" });
    expect(within(codes).getAllByRole("button").map((b) => b.textContent.slice(0, 3))).toEqual(["RSD", "EUR", "JPY", "KWD", "USD"]);
  });

  it("offers the IANA time zones, the current one first, narrowed by typing part of a name", async () => {
    await openSettings();

    const sheet = await openSheet("Time zone");
    const names = () =>
      within(within(sheet).getByRole("list", { name: "Time zones" }))
        .getAllByRole("button")
        .map((b) => b.textContent);

    expect(names()[0]).toBe("Europe/Belgrade");
    expect(names().toSorted()).toEqual(
      [...Intl.supportedValuesOf("timeZone"), "UTC"].map((zone) => zone.replaceAll("_", " ")).toSorted(),
    );
    expect(within(sheet).getByRole("button", { name: "Europe/Belgrade" })).toHaveAttribute("aria-pressed", "true");

    await userEvent.type(within(sheet).getByRole("searchbox", { name: "Search time zones" }), "new york");
    expect(names()).toEqual(["America/New York"]);

    await userEvent.type(within(sheet).getByRole("searchbox", { name: "Search time zones" }), "x");
    expect(within(sheet).getByText("No time zone matches “new yorkx”.")).toBeInTheDocument();
  });

  it("keeps the current time zone in the list when the browser knows it by another name", async () => {
    await openSettings({ settings: { primaryCurrency: "RSD", timeZone: "Asia/Kolkata" } });

    const sheet = await openSheet("Time zone");

    expect(within(sheet).getByRole("button", { name: "Asia/Kolkata" })).toHaveAttribute("aria-pressed", "true");
  });

  it("keeps the sheet open until a change is saved, so the next entry starts with the new settings", async () => {
    const { fake } = await openSettings();
    const release = fake.holdSettings();

    const sheet = await openSheet("Primary currency");
    await userEvent.click(within(sheet).getByRole("button", { name: /^EUR/ }));
    await waitFor(() => {
      expect(fake.settingsChanges).toEqual([{ primaryCurrency: "EUR" }]);
    });
    await userEvent.click(within(sheet).getByRole("button", { name: /^USD/ }));
    expect(sheet).toBeInTheDocument();
    release();

    await waitFor(() => {
      expect(sheet).not.toBeInTheDocument();
    });
    expect(setting("Primary currency")).toHaveTextContent("EUR");
    expect(fake.settingsChanges).toEqual([{ primaryCurrency: "EUR" }]);
  });

  it("keeps a saved change when an older answer with the old settings comes in late", async () => {
    const { queryClient } = await openSettings();
    let answer: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      answer = resolve;
    });
    let late = 0;
    server.use(
      http.get("*/api/settings", async () => {
        await held;
        late++;
        return HttpResponse.json({ primaryCurrency: "RSD", timeZone: "Europe/Belgrade" });
      }),
    );
    const refetch = queryClient.refetchQueries({ queryKey: ["settings"] });

    await pick("Primary currency", "EUR");
    answer();
    await refetch;
    await waitFor(() => {
      expect(late).toBe(1);
    });

    expect(setting("Primary currency")).toHaveTextContent("EUR");
  });

  it("keeps the old value and says so when a change cannot be saved", async () => {
    const { fake } = await openSettings();
    fake.failSettings = 1;

    await pick("Primary currency", "EUR");

    expect(await screen.findByRole("alert")).toHaveTextContent("Could not save. Check your connection and try again.");
    expect(setting("Primary currency")).toHaveTextContent("RSD");

    await pick("Primary currency", "EUR");

    await waitFor(() => {
      expect(setting("Primary currency")).toHaveTextContent("EUR");
    });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});

describe("a change of the primary currency", () => {
  const entry = () => fakeEntry({ entryDate: "2026-02-28", amount: 11750, note: "bread" });

  it("saves only the currency, and new entries start in it", async () => {
    const { fake } = await openSettings();

    await pick("Primary currency", "EUR");
    await waitFor(() => {
      expect(setting("Primary currency")).toHaveTextContent("EUR");
    });
    expect(fake.settingsChanges).toEqual([{ primaryCurrency: "EUR" }]);

    await recordOneExpense();
    expect(fake.creates.map((c) => c.body)).toEqual([
      { kind: "expense", amount: 500, currency: "EUR", categoryId: groceries.id, entryDate: "2026-03-01", note: "" },
    ]);
  });

  it.each([
    ["has no Show in choice", null, "RSD", "EUR"],
    ["chose the new primary currency itself", "EUR", "EUR", "EUR"],
    ["chose another currency", "USD", "USD", "USD"],
  ])("on a device that %s, totals go from %s to the right currency", async (_, chosen, before, after) => {
    if (chosen) localStorage.setItem("spendulum.displayCurrency", chosen);
    fakeSessionApi({ loggedIn: true });
    const fake = fakeEntriesApi({ entries: [entry()] });
    renderApp("/entries?q=bread");
    expect(await screen.findByRole("button", { name: `Show in ${before}` })).toBeInTheDocument();

    await goTo("More");
    await userEvent.click(await screen.findByRole("link", { name: "Settings" }));
    await screen.findByRole("heading", { level: 1, name: "Settings" });
    await pick("Primary currency", "EUR");
    await goTo("Entries");

    expect(await screen.findByRole("button", { name: `Show in ${after}` })).toBeInTheDocument();
    expect(fake.listSearches.at(-1)?.get("displayCurrency")).toBe(after);
    expect(localStorage.getItem("spendulum.displayCurrency")).toBe(chosen);
  });
});

describe("a change of the time zone", () => {
  it("moves the keypad's today to the new zone, whatever the device's zone", async () => {
    const { fake } = await openSettings();

    await pick("Time zone", "America/New York");
    await waitFor(() => {
      expect(setting("Time zone")).toHaveTextContent("America/New York");
    });
    expect(fake.settingsChanges).toEqual([{ timeZone: "America/New_York" }]);

    await recordOneExpense();
    expect(fake.creates.map((c) => c.body.entryDate)).toEqual(["2026-02-28"]);
  });

  it("moves a period's dates to the new zone's current month", async () => {
    const { fake, router } = await openSettings();
    const thisMonth = async () => {
      await router.navigate({ to: "/entries", search: { period: "this-month" } });
      await screen.findByRole("heading", { level: 1, name: "Entries" });
      const search = fake.listSearches.at(-1);
      return [search?.get("from"), search?.get("to")];
    };
    expect(await thisMonth()).toEqual(["2026-03-01", "2026-03-31"]);

    await router.navigate({ to: "/more/settings" });
    await screen.findByRole("heading", { level: 1, name: "Settings" });
    await pick("Time zone", "America/New York");

    expect(await thisMonth()).toEqual(["2026-02-01", "2026-02-28"]);
  });
});
