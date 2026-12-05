import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { eatingOut, fakeEntriesApi, fakeEntry, fakeSessionApi, fakeVendor, groceries, type FakeEntriesOptions } from "@/test/api";
import { renderApp } from "@/test/render";

// 09:30 in Belgrade on 2 March 2026.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-03-02T08:30:00Z") });
});

afterEach(() => {
  vi.useRealTimers();
});

const maxi = fakeVendor({
  name: "Maxi",
  useCount: 12,
  latest: { categoryId: groceries.id, categoryName: groceries.name, currency: "RSD" },
});
const kafeterija = fakeVendor({
  name: "Kafeterija",
  useCount: 4,
  latest: { categoryId: eatingOut.id, categoryName: eatingOut.name, currency: "EUR" },
});

async function openKeypad(options: FakeEntriesOptions = {}) {
  fakeSessionApi({ loggedIn: true });
  const fake = fakeEntriesApi({ vendors: { expense: [maxi, kafeterija] }, ...options });
  renderApp("/new");
  await screen.findByRole("group", { name: "Keypad" });
  return fake;
}

async function tapKeypad(keys: string) {
  const keypad = screen.getByRole("group", { name: "Keypad" });
  for (const key of keys) {
    await userEvent.click(within(keypad).getByRole("button", { name: key === "." ? "Decimal point" : key }));
  }
}

function amount() {
  return screen.getByRole("status", { name: "Amount" });
}

function currencyButton(scope: HTMLElement = document.body) {
  return within(scope).getByRole("button", { name: /^Currency/ });
}

async function closed(sheet: HTMLElement) {
  await waitFor(() => {
    expect(sheet).not.toBeInTheDocument();
  });
}

async function openCurrencySheet(scope?: HTMLElement) {
  await userEvent.click(currencyButton(scope));
  return screen.findByRole("dialog", { name: "Currency" });
}

function listedCurrencies(sheet: HTMLElement) {
  return within(within(sheet).getByRole("list", { name: "Currencies" }))
    .getAllByRole("button")
    .map((b) => b.textContent);
}

async function pickCurrency(code: string, scope?: HTMLElement) {
  const sheet = await openCurrencySheet(scope);
  await userEvent.click(within(sheet).getByRole("button", { name: new RegExp(`^${code}`) }));
  await closed(sheet);
}

async function pickFrom(tile: string, name: string) {
  await userEvent.click(screen.getByRole("button", { name: new RegExp(`^${tile}`) }));
  const sheet = await screen.findByRole("dialog", { name: tile });
  await userEvent.click(await within(sheet).findByRole("button", { name: new RegExp(`^${name}`) }));
  await closed(sheet);
}

async function save(name = "Save") {
  await userEvent.click(screen.getByRole("button", { name }));
}

describe("currency button", () => {
  it("opens a list with the primary currency first, then the recently used ones, then every other supported currency", async () => {
    await openKeypad({ recentCurrencies: ["USD", "RSD", "EUR"] });

    const sheet = await openCurrencySheet();

    await waitFor(() => {
      expect(listedCurrencies(sheet)).toEqual(["RSDPrimary", "USDRecently used", "EURRecently used", "JPY", "KWD"]);
    });
    expect(within(sheet).getByRole("button", { name: /^RSD/ })).toHaveAttribute("aria-pressed", "true");
  });

  it("records the entry in the picked currency, with that currency's minor units on the keypad", async () => {
    const fake = await openKeypad();
    await tapKeypad("12.5");

    await pickCurrency("JPY");

    expect(amount()).toHaveTextContent(/^12\s*JPY$/);
    await tapKeypad(".3");
    expect(amount()).toHaveTextContent(/^123\s*JPY$/);
    await pickFrom("Category", "Groceries");
    await save();

    await screen.findByRole("heading", { level: 1, name: "Entries" });
    expect(fake.creates.map((c) => c.body)).toEqual([
      { kind: "expense", amount: 123, currency: "JPY", categoryId: groceries.id, entryDate: "2026-03-02", note: "" },
    ]);
  });

  it("is highlighted on the keypad while the currency is not the primary one", async () => {
    await openKeypad();
    expect(currencyButton()).toHaveTextContent("din");
    expect(currencyButton()).toHaveAttribute("data-other-currency", "false");

    await pickCurrency("EUR");

    expect(currencyButton()).toHaveTextContent("EUR");
    expect(currencyButton()).toHaveAttribute("data-other-currency", "true");
  });

  it("is highlighted on the edit form of an entry in another currency, and the edit can change the currency", async () => {
    fakeSessionApi({ loggedIn: true });
    const entry = fakeEntry({ entryDate: "2026-03-01", amount: 1250, currency: "EUR", vendorId: maxi.id, vendorName: maxi.name });
    const fake = fakeEntriesApi({ entries: [entry], vendors: { expense: [maxi] } });
    renderApp(`/entries/${entry.id}`);
    const form = await screen.findByRole("form", { name: /^Edit/ });

    expect(currencyButton(form)).toHaveTextContent("EUR");
    expect(currencyButton(form)).toHaveAttribute("data-other-currency", "true");

    await pickCurrency("USD", form);
    await userEvent.click(within(form).getByRole("button", { name: "Save" }));

    await screen.findByRole("heading", { level: 1, name: "Entries" });
    expect(fake.updates.map((u) => u.body)).toEqual([
      { amount: 1250, currency: "USD", categoryId: groceries.id, entryDate: "2026-03-01", note: "", vendorName: "Maxi" },
    ]);
  });

  it("checks the edit form's amount against the minor units of the currency it now has", async () => {
    fakeSessionApi({ loggedIn: true });
    const entry = fakeEntry({ entryDate: "2026-03-01", amount: 1250, currency: "EUR" });
    const fake = fakeEntriesApi({ entries: [entry] });
    renderApp(`/entries/${entry.id}`);
    const form = await screen.findByRole("form", { name: /^Edit/ });

    await pickCurrency("JPY", form);
    await userEvent.click(within(form).getByRole("button", { name: "Save" }));

    expect(await within(form).findByText("Type an amount like 1780.")).toBeInTheDocument();
    expect(fake.updates).toEqual([]);
  });
});

describe("currency prefill from the picked vendor", () => {
  it("prefills the currency of the vendor's latest entry of the kind, highlighted, and saves in it", async () => {
    const fake = await openKeypad();
    await tapKeypad("5");

    await pickFrom("Vendor", "Kafeterija");

    expect(currencyButton()).toHaveTextContent("EUR");
    expect(currencyButton()).toHaveAttribute("data-other-currency", "true");
    await save();

    await screen.findByRole("heading", { level: 1, name: "Entries" });
    expect(fake.creates.map((c) => c.body)).toEqual([
      { kind: "expense", amount: 500, currency: "EUR", categoryId: eatingOut.id, vendorName: "Kafeterija", entryDate: "2026-03-02", note: "" },
    ]);
  });

  it("never replaces a currency the user picked in this entry", async () => {
    await openKeypad();

    await pickCurrency("USD");
    await pickFrom("Vendor", "Kafeterija");

    expect(currencyButton()).toHaveTextContent("USD");
  });

  it("lets the next vendor replace the currency Save + another kept", async () => {
    await openKeypad();
    await tapKeypad("5");
    await pickFrom("Vendor", "Kafeterija");
    await save("Save + another");
    await waitFor(() => {
      expect(amount()).toHaveTextContent(/^0\.?\s*EUR$/);
    });

    await pickFrom("Vendor", "Maxi");

    expect(currencyButton()).toHaveTextContent("din");
  });
});

describe("Repeat in another currency", () => {
  it("opens the keypad with the row's amount and currency", async () => {
    fakeSessionApi({ loggedIn: true });
    const fake = fakeEntriesApi({
      entries: [fakeEntry({ entryDate: "2026-02-01", amount: 1250, currency: "EUR", categoryId: eatingOut.id, categoryName: eatingOut.name })],
      vendors: { expense: [maxi] },
    });
    renderApp("/entries");

    await userEvent.click(await screen.findByRole("button", { name: "Actions for Eating out" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Repeat" }));

    await screen.findByRole("group", { name: "Keypad" });
    expect(amount()).toHaveTextContent(/^12\.50\s*EUR$/);
    expect(currencyButton()).toHaveAttribute("data-other-currency", "true");

    // A repeated entry's currency counts as the user's pick.
    await pickFrom("Vendor", "Maxi");
    await save();

    await screen.findByRole("heading", { level: 1, name: "Entries" });
    expect(fake.creates.at(-1)?.body).toMatchObject({ amount: 1250, currency: "EUR" });
  });
});

const inEUR = fakeEntry({ entryDate: "2026-02-27", amount: 1000, currency: "EUR", note: "museum" });
const provisional = fakeEntry({ entryDate: "2026-03-02", amount: 2000, currency: "EUR", note: "dinner" });
const inRSD = fakeEntry({ entryDate: "2026-03-01", amount: 50000, currency: "RSD", note: "bread" });

async function openList(options: FakeEntriesOptions = {}) {
  fakeSessionApi({ loggedIn: true });
  const fake = fakeEntriesApi({ entries: [inEUR, provisional, inRSD], ...options });
  const app = renderApp("/entries");
  await screen.findByRole("heading", { level: 1, name: "Entries" });
  return { fake, app };
}

function row(note: string) {
  return screen.getByRole("link", { name: new RegExp(note) });
}

function summary() {
  return within(screen.getByRole("main")).getByRole("status");
}

async function showIn(code: string) {
  await userEvent.click(await screen.findByRole("button", { name: /^Show in/ }));
  const sheet = await screen.findByRole("dialog", { name: "Show in" });
  await userEvent.click(within(sheet).getByRole("button", { name: new RegExp(`^${code}`) }));
  await closed(sheet);
}

describe("Show in", () => {
  it("defaults to the primary currency, and the picked currency is used for the list, remembered on this device across a reload", async () => {
    const { fake } = await openList();

    expect(screen.getByRole("button", { name: "Show in RSD" })).toBeInTheDocument();
    expect(fake.listSearches.at(-1)?.get("displayCurrency")).toBe("RSD");

    await showIn("EUR");

    expect(await screen.findByRole("button", { name: "Show in EUR" })).toBeInTheDocument();
    expect(fake.listSearches.at(-1)?.get("displayCurrency")).toBe("EUR");
    await waitFor(() => {
      expect(row("bread")).toHaveTextContent("4.26 EUR");
    });

    cleanup();
    renderApp("/entries");

    expect(await screen.findByRole("button", { name: "Show in EUR" })).toBeInTheDocument();
    expect(fake.listSearches.at(-1)?.get("displayCurrency")).toBe("EUR");
  });

  it("falls back to the primary currency when the remembered one is no longer supported", async () => {
    localStorage.setItem("spendulum.displayCurrency", "HRK");
    const { fake } = await openList();

    expect(screen.getByRole("button", { name: "Show in RSD" })).toBeInTheDocument();
    expect(fake.listSearches.at(-1)?.get("displayCurrency")).toBe("RSD");
  });

  it("goes back to following the primary currency when the primary currency is picked", async () => {
    await openList();
    await showIn("EUR");
    await showIn("RSD");

    cleanup();
    fakeEntriesApi({ settings: { primaryCurrency: "USD", timeZone: "Europe/Belgrade" } });
    renderApp("/entries");

    expect(await screen.findByRole("button", { name: "Show in USD" })).toBeInTheDocument();
  });
});

describe("converted figures in the entry list", () => {
  it("shows a row in another currency as typed plus a muted converted figure, and a row in the display currency once", async () => {
    await openList();

    expect(row("museum")).toHaveTextContent(/10\.00 EUR\s*1,175\.00 din/);
    expect(row("bread").textContent.match(/din/g)).toHaveLength(1);
  });

  it("marks a provisional conversion with the date of the rate it uses", async () => {
    await openList();

    expect(within(row("dinner")).getByTitle("uses rate from 1 Mar 2026")).toBeInTheDocument();
    expect(within(row("museum")).queryByTitle(/uses rate from/)).not.toBeInTheDocument();
  });

  it("shows the rate date when the marker is tapped, without opening the entry", async () => {
    const { app } = await openList();

    await userEvent.click(within(row("dinner")).getByRole("button", { name: "uses rate from 1 Mar 2026" }));

    const popover = await screen.findByRole("dialog");
    expect(popover).toHaveTextContent("uses rate from 1 Mar 2026");
    await userEvent.click(popover);
    expect(app.router.state.location.pathname).toBe("/entries");
  });
});

describe("summary line in the display currency", () => {
  it("totals each kind in the display currency, marked when any part is provisional", async () => {
    const { fake } = await openList();
    await userEvent.type(screen.getByRole("searchbox", { name: "Search entries" }), "e");

    await waitFor(() => {
      expect(summary()).toHaveTextContent(/^3 entries · Expenses 4,025\.00 din\* · Income 0\.00 din/);
    });
    expect(within(summary()).getByTitle("uses rate from 1 Mar 2026")).toBeInTheDocument();
    expect(fake.summarySearches.at(-1)?.get("displayCurrency")).toBe("RSD");

    await showIn("EUR");

    await waitFor(() => {
      expect(summary()).toHaveTextContent("3 entries · Expenses 34.26 EUR · Income 0.00 EUR");
    });
  });

  it("shows a kind's totals as typed while one of its amounts has no rate", async () => {
    await openList({ perEUR: { EUR: 1, RSD: 117.5 }, entries: [inRSD, fakeEntry({ entryDate: "2026-02-27", amount: 1000, currency: "USD", note: "book" })] });
    await userEvent.type(screen.getByRole("searchbox", { name: "Search entries" }), "b");

    await waitFor(() => {
      expect(summary()).toHaveTextContent("2 entries · Expenses 500.00 din + 10.00 USD · Income 0.00 din");
    });
  });
});
