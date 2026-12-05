import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import {
  eatingOut,
  fakeCategory,
  fakeEntriesApi,
  fakeEntry,
  fakeSessionApi,
  fakeVendor,
  groceries,
  oldHobby,
  otherIncome,
  salary,
} from "@/test/api";
import { renderApp } from "@/test/render";

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-03-02T08:30:00Z") });
});

afterEach(() => {
  vi.useRealTimers();
});

const kafici = fakeCategory(10, "expense", "Kafići");
const kafeterija = fakeVendor({ name: "Kafeterija", useCount: 1 });
const maxi = fakeVendor({ name: "Maxi", useCount: 1 });

function setup(path = "/entries") {
  fakeSessionApi({ loggedIn: true });
  const api = fakeEntriesApi({
    categories: [groceries, kafici, eatingOut, oldHobby, salary, otherIncome],
    vendors: { expense: [kafeterija, maxi], income: [maxi, kafeterija] },
    entries: [
      fakeEntry({ entryDate: "2026-03-02", amount: 178080, vendorId: kafeterija.id, vendorName: kafeterija.name }),
      fakeEntry({ entryDate: "2026-03-01", amount: 25000, categoryId: kafici.id, categoryName: kafici.name, note: "Šoljica kafe" }),
      fakeEntry({ entryDate: "2026-02-27", amount: 5000, note: "bread" }),
      fakeEntry({ entryDate: "2026-02-25", kind: "income", amount: 14500000, categoryId: salary.id, categoryName: salary.name }),
      fakeEntry({ entryDate: "2026-02-20", amount: -19900, vendorId: maxi.id, vendorName: maxi.name, note: "cracked mug" }),
    ],
  });
  const app = renderApp(path);
  return { api, app };
}

// Each row's title: the vendor, or the category when it has none.
async function titles() {
  const main = await screen.findByRole("main");
  return within(main)
    .queryAllByRole("listitem")
    .map((row) => row.querySelector("p")?.textContent);
}

async function expectTitles(want: string[]) {
  await waitFor(async () => {
    expect(await titles()).toEqual(want);
  });
}

async function summary() {
  return within(await screen.findByRole("main")).queryByRole("status");
}

async function searchBox() {
  return screen.findByRole("searchbox", { name: "Search entries" });
}

async function openFilters() {
  await userEvent.click(await screen.findByRole("button", { name: /^Filters/ }));
  const panel = await screen.findByRole("dialog", { name: "Filters" });
  await within(panel).findByRole("combobox", { name: "Period" });
  return panel;
}

const allTitles = ["Kafeterija", "Kafići", "Groceries", "Salary", "Maxi"];

describe("searching the entry list", () => {
  it.each([
    ["kafe", ["Kafeterija", "Kafići"]],
    ["KAFIC", ["Kafići"]],
    ["soljica", ["Kafići"]],
  ])("finds %j in vendor names, category names and notes while typing, and keeps it in the URL", async (text, want) => {
    const { api, app } = setup();
    await expectTitles(allTitles);

    await userEvent.type(await searchBox(), text);

    await expectTitles(want);
    expect(api.listSearches.at(-1)?.get("q")).toBe(text);
    expect(app.router.state.location.search).toEqual({ q: text });
  });

  it("sends a number as typed, so the server also matches amounts, even when it comes straight from a URL", async () => {
    const typed = setup();
    await userEvent.type(await searchBox(), "1,780.80");
    await waitFor(() => {
      expect(typed.api.listSearches.at(-1)?.get("q")).toBe("1,780.80");
    });
    cleanup();

    const opened = setup("/entries?q=1780");

    expect(await searchBox()).toHaveValue("1780");
    await waitFor(() => {
      expect(opened.api.listSearches.at(-1)?.get("q")).toBe("1780");
    });
  });
});

describe("filtering the entry list", () => {
  it("combines kind, categories, vendor, period and Refunds only from the filter panel, and keeps them in the URL", async () => {
    const { api, app } = setup();
    const panel = await openFilters();

    await userEvent.click(within(panel).getByRole("radio", { name: "Expense" }));
    await userEvent.click(within(panel).getByRole("checkbox", { name: "Groceries" }));
    await userEvent.click(within(panel).getByRole("checkbox", { name: "Kafići" }));
    await userEvent.selectOptions(within(panel).getByRole("combobox", { name: "Vendor" }), "Maxi");
    await userEvent.selectOptions(within(panel).getByRole("combobox", { name: "Period" }), "Last month");
    await userEvent.click(within(panel).getByRole("checkbox", { name: "Refunds only" }));
    await userEvent.click(within(panel).getByRole("button", { name: "Done" }));

    await expectTitles(["Maxi"]);
    const sent = api.listSearches.at(-1);
    expect(sent?.get("kind")).toBe("expense");
    expect(sent?.getAll("categoryId")).toEqual([groceries.id, kafici.id]);
    expect(sent?.get("vendorId")).toBe(maxi.id);
    expect([sent?.get("from"), sent?.get("to")]).toEqual(["2026-02-01", "2026-02-28"]);
    expect(sent?.get("refunds")).toBe("true");
    expect(app.router.state.location.search).toEqual({
      kind: "expense",
      category: [groceries.id, kafici.id],
      vendor: maxi.id,
      period: "last-month",
      refunds: true,
    });
    expect(screen.getByRole("button", { name: /^Filters/ })).toHaveTextContent("5");
  });

  it("keeps showing a vendor from the URL that the picker does not offer, such as an archived one", async () => {
    setup(`/entries?vendor=${maxi.id}`);
    await expectTitles(["Maxi"]);
    // Maxi is archived now, so the vendor list leaves it out.
    fakeEntriesApi({ vendors: { expense: [kafeterija] }, entries: [] });

    const panel = await openFilters();
    const vendor = within(panel).getByRole("combobox", { name: "Vendor" });

    expect(vendor).toHaveValue(maxi.id);
    expect(within(vendor).getByRole("option", { selected: true })).toHaveTextContent("Maxi");
  });

  it("offers archived categories too, marked as archived", async () => {
    setup();
    const panel = await openFilters();

    expect(within(panel).getByRole("checkbox", { name: /Old hobby/ })).toHaveAccessibleDescription("Archived");
  });

  it("offers only the chosen kind's categories, says Source and has no Refunds only on Income, and drops picks of the other kind", async () => {
    const { app } = setup();
    const panel = await openFilters();
    await userEvent.click(within(panel).getByRole("checkbox", { name: "Groceries" }));
    await userEvent.click(within(panel).getByRole("checkbox", { name: "Refunds only" }));

    await userEvent.click(within(panel).getByRole("radio", { name: "Income" }));

    expect(within(panel).queryByRole("checkbox", { name: "Groceries" })).not.toBeInTheDocument();
    expect(within(panel).getByRole("checkbox", { name: "Salary" })).toBeInTheDocument();
    expect(within(panel).queryByRole("checkbox", { name: "Refunds only" })).not.toBeInTheDocument();
    expect(within(panel).getByRole("combobox", { name: "Source" })).toBeInTheDocument();
    await waitFor(() => {
      expect(app.router.state.location.search).toEqual({ kind: "income" });
    });
    await userEvent.click(within(panel).getByRole("button", { name: "Done" }));
    await expectTitles(["Salary"]);
  });

  it("sends each period preset as entry dates of the user's time zone, and All without dates", async () => {
    // Still February in UTC, already March 1 in Europe/Belgrade.
    vi.setSystemTime(new Date("2026-02-28T23:30:00Z"));
    const { api } = setup();
    const panel = await openFilters();
    const period = within(panel).getByRole("combobox", { name: "Period" });

    for (const [label, from, to] of [
      ["This month", "2026-03-01", "2026-03-31"],
      ["Last month", "2026-02-01", "2026-02-28"],
      ["Year to date", "2026-01-01", "2026-03-31"],
      ["Last 12 months", "2025-03-01", "2026-02-28"],
    ] as const) {
      await userEvent.selectOptions(period, label);
      await waitFor(() => {
        expect([api.listSearches.at(-1)?.get("from"), api.listSearches.at(-1)?.get("to")]).toEqual([from, to]);
      });
    }

    await userEvent.selectOptions(period, "All");
    await waitFor(() => {
      expect(api.listSearches.at(-1)?.toString()).toBe("displayCurrency=RSD");
    });
  });

  it("filters a custom period from one entry date to another, both included", async () => {
    const { app } = setup();
    const panel = await openFilters();

    await userEvent.selectOptions(within(panel).getByRole("combobox", { name: "Period" }), "Custom");
    fireEvent.change(within(panel).getByLabelText("From"), { target: { value: "2026-02-25" } });
    fireEvent.change(within(panel).getByLabelText("To"), { target: { value: "2026-03-01" } });
    await userEvent.click(within(panel).getByRole("button", { name: "Done" }));

    await expectTitles(["Kafići", "Groceries", "Salary"]);
    expect(app.router.state.location.search).toEqual({ period: "custom", from: "2026-02-25", to: "2026-03-01" });
  });

  it("opens the same search, filters, list and summary from a copied URL in another tab", async () => {
    const first = setup();
    await userEvent.type(await searchBox(), "kafe");
    const panel = await openFilters();
    await userEvent.click(within(panel).getByRole("radio", { name: "Expense" }));
    await userEvent.click(within(panel).getByRole("button", { name: "Done" }));
    await expectTitles(["Kafeterija", "Kafići"]);
    const copied = first.app.router.state.location.href;
    cleanup();

    setup(copied);

    await expectTitles(["Kafeterija", "Kafići"]);
    expect(await searchBox()).toHaveValue("kafe");
    expect(await summary()).toHaveTextContent("2 entries · Expenses 2,030.80 din");
    expect(within(await openFilters()).getByRole("radio", { name: "Expense" })).toBeChecked();
  });

  it("opens a copied URL with categories, a vendor, a custom period and Refunds only in the same state", async () => {
    const category = encodeURIComponent(JSON.stringify([groceries.id, kafici.id]));
    const { api } = setup(
      `/entries?category=${category}&vendor=${maxi.id}&period=custom&from=2026-02-01&to=2026-02-28&refunds=true`,
    );

    await expectTitles(["Maxi"]);
    expect(await summary()).toHaveTextContent("1 entry · Expenses −199.00 din");
    const sent = api.listSearches.at(-1);
    expect(sent?.getAll("categoryId")).toEqual([groceries.id, kafici.id]);
    expect([sent?.get("vendorId"), sent?.get("from"), sent?.get("to"), sent?.get("refunds")]).toEqual([
      maxi.id,
      "2026-02-01",
      "2026-02-28",
      "true",
    ]);

    const panel = await openFilters();
    expect(within(panel).getByRole("radio", { name: "All" })).toBeChecked();
    expect(within(panel).getByRole("checkbox", { name: "Groceries" })).toBeChecked();
    expect(within(panel).getByRole("checkbox", { name: "Kafići" })).toBeChecked();
    expect(within(panel).getByRole("checkbox", { name: "Eating out" })).not.toBeChecked();
    expect(within(panel).getByRole("combobox", { name: "Vendor" })).toHaveValue(maxi.id);
    expect(within(panel).getByRole("combobox", { name: "Period" })).toHaveValue("custom");
    expect(within(panel).getByLabelText("From")).toHaveValue("2026-02-01");
    expect(within(panel).getByLabelText("To")).toHaveValue("2026-02-28");
    expect(within(panel).getByRole("checkbox", { name: "Refunds only" })).toBeChecked();
  });

  it("opens a copied URL with a period preset as that preset on the day it is opened", async () => {
    const { api } = setup("/entries?period=last-month&kind=expense");

    await expectTitles(["Groceries", "Maxi"]);
    expect([api.listSearches.at(-1)?.get("from"), api.listSearches.at(-1)?.get("to")]).toEqual(["2026-02-01", "2026-02-28"]);
    const panel = await openFilters();
    expect(within(panel).getByRole("combobox", { name: "Period" })).toHaveValue("last-month");
    expect(within(panel).getByRole("radio", { name: "Expense" })).toBeChecked();
  });

  it("shows each change in the filter panel at once, while the list for it still loads", async () => {
    const { api } = setup();
    const panel = await openFilters();
    const release = api.holdLists();

    await userEvent.click(within(panel).getByRole("checkbox", { name: "Groceries" }));
    await userEvent.click(within(panel).getByRole("checkbox", { name: "Kafići" }));

    expect(within(panel).getByRole("checkbox", { name: "Groceries" })).toBeChecked();
    expect(within(panel).getByRole("checkbox", { name: "Kafići" })).toBeChecked();
    release();
    await waitFor(() => {
      expect(api.listSearches.at(-1)?.getAll("categoryId")).toEqual([groceries.id, kafici.id]);
    });
  });

  it("ignores search params it cannot read and lists every entry", async () => {
    const { api } = setup(
      `/entries?kind=transfer&category=${encodeURIComponent('["nope"]')}&vendor=42&period=someday&from=yesterday&refunds=1`,
    );

    await expectTitles(allTitles);
    expect(api.listSearches.at(-1)?.toString()).toBe("displayCurrency=RSD");
    expect(await summary()).not.toBeInTheDocument();
  });
});

describe("the summary line", () => {
  it("shows the entry count and the totals by kind while a search or filter is active, and nothing without one", async () => {
    const { api } = setup();
    await expectTitles(allTitles);
    expect(await summary()).not.toBeInTheDocument();
    expect(api.summarySearches).toHaveLength(0);

    await userEvent.type(await searchBox(), "a");
    await waitFor(async () => {
      expect(await summary()).toHaveTextContent("5 entries · Expenses 1,881.80 din · Income 145,000.00 din");
    });

    await userEvent.clear(await searchBox());
    await waitFor(async () => {
      expect(await summary()).not.toBeInTheDocument();
    });
    await expectTitles(allTitles);
  });

  it("shows only the kinds the filters allow, and a kind with no match as 0", async () => {
    setup("/entries?q=kafe");
    await waitFor(async () => {
      expect(await summary()).toHaveTextContent("2 entries · Expenses 2,030.80 din · Income 0.00 din");
    });
    cleanup();

    setup("/entries?kind=income");
    await waitFor(async () => {
      expect(await summary()).toHaveTextContent(/^1 entry · Income 145,000\.00 din/);
    });
    cleanup();

    setup("/entries?refunds=true");
    await waitFor(async () => {
      expect(await summary()).toHaveTextContent(/^1 entry · Expenses −199\.00 din/);
    });
  });

  it("says when nothing matches, and Clear brings back every entry and empties the search", async () => {
    const { app } = setup();
    await userEvent.type(await searchBox(), "tea");

    expect(await screen.findByText("No entries match.")).toBeInTheDocument();
    expect(await summary()).toHaveTextContent("0 entries · Expenses 0.00 din · Income 0.00 din");

    await userEvent.click(screen.getByRole("button", { name: "Clear" }));

    await expectTitles(allTitles);
    expect(await searchBox()).toHaveValue("");
    expect(app.router.state.location.search).toEqual({});
  });

  it("drops text still being typed when Clear is tapped", async () => {
    const { app } = setup("/entries?kind=expense");
    await userEvent.type(await searchBox(), "tea");
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));

    await new Promise((resolve) => setTimeout(resolve, 400));
    expect(app.router.state.location.search).toEqual({});
    expect(await searchBox()).toHaveValue("");
  });

  it("follows a delete in a searched list", async () => {
    setup("/entries?q=kafe");
    await expectTitles(["Kafeterija", "Kafići"]);

    await userEvent.click(screen.getByRole("button", { name: "Actions for Kafeterija" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Delete" }));

    await expectTitles(["Kafići"]);
    await waitFor(async () => {
      expect(await summary()).toHaveTextContent("1 entry · Expenses 250.00 din · Income 0.00 din");
    });
  });
});
