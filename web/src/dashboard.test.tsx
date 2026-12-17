import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import type { Dashboard } from "@/api/dashboard";
import {
  eatingOut,
  fakeCategoryTotals,
  fakeDashboardApi,
  fakeEntriesApi,
  fakeFigure,
  fakeSessionApi,
  fakeTotals,
  groceries,
  oldHobby,
  otherExpense,
  otherIncome,
  salary,
  type FakeEntriesOptions,
} from "@/test/api";
import { renderApp } from "@/test/render";

// 09:30 in Belgrade on 2 March 2026.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-03-02T08:30:00Z") });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function openDashboard(path = "/", dashboard: Partial<Dashboard> = {}, options: FakeEntriesOptions = {}) {
  fakeSessionApi({ loggedIn: true });
  fakeEntriesApi(options);
  const fake = fakeDashboardApi(dashboard);
  const { router } = renderApp(path);
  await screen.findByRole("heading", { level: 1, name: "Dashboard" });
  return { ...fake, router };
}

const periods = () => within(screen.getByRole("group", { name: "Period" }));
const asked = (search: URLSearchParams | undefined) => [search?.get("from"), search?.get("to")];
const card = (name: string) => screen.getByRole("group", { name });
const rows = (name: string) =>
  within(screen.getByRole("region", { name }))
    .getAllByRole("listitem")
    .map((row) => row.textContent);

const february: Partial<Dashboard> = {
  from: "2026-02-01",
  to: "2026-02-28",
  entryCount: 9,
  totals: fakeTotals(14500000, 8940000, 0.383),
  categories: [
    fakeCategoryTotals(groceries, fakeFigure(2840000), { average: fakeFigure(2840000) }),
    fakeCategoryTotals(eatingOut, fakeFigure(-100000), { average: fakeFigure(-100000) }),
    fakeCategoryTotals(otherExpense, fakeFigure(6200000), { average: fakeFigure(6200000) }),
    fakeCategoryTotals(otherIncome, fakeFigure(0), { average: fakeFigure(0) }),
    fakeCategoryTotals(salary, fakeFigure(14500000), { average: fakeFigure(14500000) }),
  ],
  months: [{ month: "2026-02-01", totals: fakeTotals(14500000, 8940000, 0.383) }],
};

describe("dashboard periods", () => {
  it("opens on This month and offers every preset", async () => {
    const { router, searches } = await openDashboard();

    const chips = periods().getAllByRole("radio");

    expect(chips.map((chip) => chip.closest("label")?.textContent)).toEqual([
      "This month",
      "Last month",
      "Year to date",
      "Last 12 months",
      "All",
      "Custom",
    ]);
    expect(periods().getByRole("radio", { name: "This month" })).toBeChecked();
    expect(router.state.location.href).toBe("/");
    expect(searches.map(asked)).toEqual([["2026-03-01", "2026-03-31"]]);
  });

  it.each([
    ["Last month", "last-month", ["2026-02-01", "2026-02-28"]],
    ["Year to date", "year-to-date", ["2026-01-01", "2026-03-31"]],
    ["Last 12 months", "last-12-months", ["2025-03-01", "2026-02-28"]],
    ["All", "all", [null, null]],
  ])("asks for exactly the days of %s and keeps it in the URL", async (name, period, range) => {
    const { router, searches } = await openDashboard();

    await userEvent.click(periods().getByRole("radio", { name }));

    await waitFor(() => {
      expect(searches.map(asked).at(-1)).toEqual(range);
    });
    expect(router.state.location.search).toEqual({ period });
    expect(periods().getByRole("radio", { name })).toBeChecked();
  });

  it("opens on the preset in the URL", async () => {
    const { searches } = await openDashboard("/?period=last-month", february);

    expect(periods().getByRole("radio", { name: "Last month" })).toBeChecked();
    expect(searches.map(asked)).toEqual([["2026-02-01", "2026-02-28"]]);
    expect(screen.getByText("1 Feb 2026 – 28 Feb 2026")).toBeInTheDocument();
    for (const name of ["Tabs", "Sidebar"]) {
      const nav = screen.getByRole("navigation", { name });
      expect(within(nav).getByRole("link", { name: "Dashboard" })).toHaveAttribute("aria-current", "page");
    }
  });

  it.each([
    ["Europe/Belgrade", ["2026-03-01", "2026-03-31"]],
    ["UTC", ["2026-02-01", "2026-02-28"]],
  ])("takes the month it is in the user's time zone %s, not the device's", async (timeZone, range) => {
    vi.setSystemTime(new Date("2026-02-28T23:30:00Z"));

    const { searches } = await openDashboard("/", {}, { settings: { primaryCurrency: "RSD", timeZone } });

    expect(searches.map(asked)).toEqual([range]);
  });

  it("moves a preset on when the app comes back in a later month", async () => {
    const { searches } = await openDashboard("/?period=last-month", february);

    vi.setSystemTime(new Date("2026-04-01T08:30:00Z"));
    document.dispatchEvent(new Event("visibilitychange"));

    await waitFor(() => {
      expect(searches.map(asked).at(-1)).toEqual(["2026-03-01", "2026-03-31"]);
    });
  });

  it("starts Custom on the days shown and keeps its range in the URL, to the day", async () => {
    const { router, searches } = await openDashboard("/?period=last-month", february);

    await userEvent.click(periods().getByRole("radio", { name: "Custom" }));
    expect(await screen.findByLabelText("From")).toHaveValue("2026-02-01");
    expect(screen.getByLabelText("To")).toHaveValue("2026-02-28");

    fireEvent.change(screen.getByLabelText("From"), { target: { value: "2026-02-10" } });

    await waitFor(() => {
      expect(searches.map(asked).at(-1)).toEqual(["2026-02-10", "2026-02-28"]);
    });
    expect(router.state.location.search).toEqual({ period: "custom", from: "2026-02-10", to: "2026-02-28" });
  });

  it("asks for nothing while the year of a custom date is being typed, and keeps the typed text", async () => {
    const { searches } = await openDashboard("/?period=custom&from=2026-02-01&to=2026-02-28", february);
    const from = screen.getByLabelText("From");

    for (const value of ["0002-02-01", "0020-02-01", "0202-02-01"]) {
      fireEvent.change(from, { target: { value } });
      expect(from).toHaveValue(value);
    }
    fireEvent.change(from, { target: { value: "2025-02-01" } });

    await waitFor(() => {
      expect(searches.map(asked)).toEqual([
        ["2026-02-01", "2026-02-28"],
        ["2025-02-01", "2026-02-28"],
      ]);
    });
  });
});

describe("dashboard cards", () => {
  it("show income, expenses and savings with the savings rate", async () => {
    await openDashboard("/?period=last-month", february);

    expect(card("Income")).toHaveTextContent("145,000.00 din");
    expect(card("Expenses")).toHaveTextContent("89,400.00 din");
    expect(card("Savings")).toHaveTextContent("55,600.00 din");
    expect(card("Savings")).toHaveTextContent("Savings rate 38.3%");
  });

  it("show negative savings, and no savings rate without income", async () => {
    await openDashboard("/", { entryCount: 1, totals: fakeTotals(0, 8940000) });

    expect(card("Savings")).toHaveTextContent("−89,400.00 din");
    expect(screen.queryByText(/Savings rate/)).not.toBeInTheDocument();
  });

  it("mark only the figures that include a provisional amount", async () => {
    const totals = { ...fakeTotals(100, 50, 0.5), expenses: fakeFigure(50, "2026-02-27"), savings: fakeFigure(50, "2026-02-27") };
    await openDashboard("/", { entryCount: 2, totals });

    const marker = { name: "uses rate from 27 Feb 2026" };
    expect(within(card("Income")).queryByRole("button", marker)).not.toBeInTheDocument();
    expect(within(card("Expenses")).getAllByRole("button", marker)).toHaveLength(1);
    // Savings and their rate are two figures.
    expect(within(card("Savings")).getAllByRole("button", marker)).toHaveLength(2);
  });

  it("say so when an amount has no rate yet", async () => {
    await openDashboard("/", { entryCount: 1, totals: { ...fakeTotals(0, 0), expenses: { provisional: false } } });

    expect(card("Expenses")).toHaveTextContent("No rate yet");
  });

  it("switch to the currency picked in Show in", async () => {
    const { searches } = await openDashboard("/", { entryCount: 1, totals: fakeTotals(123456, 0, 1) });
    expect(searches.at(-1)?.get("displayCurrency")).toBe("RSD");

    await userEvent.click(screen.getByRole("button", { name: "Show in RSD" }));
    await userEvent.click(await screen.findByRole("button", { name: /^EUR/ }));

    await waitFor(() => {
      expect(card("Income")).toHaveTextContent("1,234.56 EUR");
    });
    expect(searches.at(-1)?.get("displayCurrency")).toBe("EUR");
  });
});

describe("dashboard categories", () => {
  it("lists expenses largest total first, with a negative total as it is", async () => {
    await openDashboard("/?period=last-month", february);

    expect(rows("Expenses by category")).toEqual([
      "Other62,000.00 dinMonthly average 62,000.00 din",
      "Groceries28,400.00 dinMonthly average 28,400.00 din",
      "Eating out−1,000.00 dinMonthly average −1,000.00 din",
    ]);
  });

  it("lists income in manual order with the same values", async () => {
    await openDashboard("/?period=last-month", february);

    expect(rows("Income by category")).toEqual([
      "Other0.00 dinMonthly average 0.00 din",
      "Salary145,000.00 dinMonthly average 145,000.00 din",
    ]);
  });

  it("shows the current month's so far beside the average, and marks an archived category", async () => {
    await openDashboard("/?period=all", {
      entryCount: 3,
      categories: [
        fakeCategoryTotals(oldHobby, fakeFigure(300), { average: fakeFigure(150), soFar: fakeFigure(0) }),
        fakeCategoryTotals(groceries, fakeFigure(700), { average: fakeFigure(200), soFar: fakeFigure(300, "2026-02-27") }),
      ],
    });

    expect(rows("Expenses by category")).toEqual([
      "Groceries7.00 dinMonthly average 2.00 dinSo far 3.00 din*",
      "Old hobbyArchived3.00 dinMonthly average 1.50 dinSo far 0.00 din",
    ]);
  });

  it("shows no averages when the server has none, as for a custom range with no whole month", async () => {
    await openDashboard("/?period=custom&from=2026-02-10&to=2026-02-20", {
      entryCount: 1,
      categories: [fakeCategoryTotals(groceries, fakeFigure(700))],
    });

    expect(rows("Expenses by category")).toEqual(["Groceries7.00 din"]);
    expect(screen.queryByText(/Monthly average/)).not.toBeInTheDocument();
  });

  it("draws one bar per expense category in the order of the list", async () => {
    sizeCharts();
    await openDashboard("/?period=last-month", february);

    await waitFor(() => {
      expect(document.querySelectorAll(".recharts-bar-rectangle")).toHaveLength(3);
    });
  });

  it("says so when the period has no entries, and lists its categories and months at zero", async () => {
    await openDashboard("/?period=year-to-date", {
      categories: [fakeCategoryTotals(groceries, fakeFigure(0), { soFar: fakeFigure(0) })],
      months: [{ month: "2026-01-01", totals: fakeTotals(0, 0) }],
    });

    expect(card("Income")).toHaveTextContent("0.00 din");
    expect(screen.getByText("No entries in this period. Tap + to record one.")).toBeInTheDocument();
    expect(rows("Expenses by category")).toEqual(["Groceries0.00 dinSo far 0.00 din"]);
    expect(screen.getByRole("region", { name: "Income vs expenses by month" })).toBeInTheDocument();
  });
});

const months: Dashboard["months"] = [
  { month: "2026-01-01", totals: fakeTotals(14000000, 9800000, 0.3) },
  { month: "2026-02-01", totals: fakeTotals(0, 8940000) },
  {
    month: "2026-03-01",
    totals: {
      ...fakeTotals(100000, 150000, -0.5),
      expenses: fakeFigure(150000, "2026-02-27"),
      savings: fakeFigure(-50000, "2026-02-27"),
    },
  },
];

describe("income vs expenses by month", () => {
  it("shows each month's income, expenses and savings rate, marking only a provisional one", async () => {
    await openDashboard("/?period=year-to-date", { entryCount: 9, months });

    const chart = screen.getByRole("region", { name: "Income vs expenses by month" });
    const table = within(chart).getAllByRole("row", { hidden: true }).map((row) => [...row.children].map((cell) => cell.textContent));

    expect(table).toEqual([
      ["Month", "Income", "Expenses", "Savings rate"],
      ["Jan 2026", "140,000.00 din", "98,000.00 din", "30%"],
      ["Feb 2026", "0.00 din", "89,400.00 din", "–"],
      ["Mar 2026", "1,000.00 din", "1,500.00 din*", "−50%*"],
    ]);
  });

  it("draws paired bars per month and the savings rate as a line", async () => {
    sizeCharts();
    await openDashboard("/?period=year-to-date", { entryCount: 9, months });

    await waitFor(() => {
      expect(document.querySelectorAll(".recharts-bar")).toHaveLength(2);
      expect(document.querySelectorAll(".recharts-line-curve")).toHaveLength(1);
    });
  });

  it("says in the tooltip that a month has no rate yet when neither of its amounts has one", async () => {
    sizeCharts();
    const noRate = { provisional: false };
    await openDashboard("/?period=year-to-date", {
      entryCount: 9,
      months: [
        { month: "2026-01-01", totals: fakeTotals(14000000, 9800000, 0.3) },
        { month: "2026-02-01", totals: { income: noRate, expenses: noRate, savings: noRate } },
      ],
    });
    const chart = await waitFor(() => {
      const wrapper = document.querySelector(".recharts-bar")?.closest(".recharts-wrapper");
      if (!wrapper) throw new Error("no chart yet");
      return wrapper;
    });

    fireEvent.mouseMove(chart, { clientX: 300, clientY: 60 });

    const tooltip = await waitFor(() => {
      const found = chart.querySelector(".recharts-tooltip-wrapper p")?.parentElement;
      if (!found) throw new Error("no tooltip yet");
      return found;
    });
    expect(tooltip).toHaveTextContent("Feb 2026IncomeNo rate yetExpensesNo rate yetSavings rate–");
  });

  it("marks no savings rate where a month has none, also when its savings are provisional", async () => {
    sizeCharts();
    await openDashboard("/?period=year-to-date", {
      entryCount: 9,
      months: [
        { month: "2026-01-01", totals: fakeTotals(14000000, 9800000, 0.3) },
        {
          month: "2026-02-01",
          totals: { ...fakeTotals(0, 150000), expenses: fakeFigure(150000, "2026-02-27"), savings: fakeFigure(-150000, "2026-02-27") },
        },
        { month: "2026-03-01", totals: { ...fakeTotals(100000, 150000, -0.5), savings: fakeFigure(-50000, "2026-02-27") } },
      ],
    });

    const rateChart = await waitFor(() => {
      const found = document.querySelector(".recharts-line")?.closest(".recharts-wrapper");
      if (!found) throw new Error("no line yet");
      return found;
    });
    const marks = () => [...rateChart.querySelectorAll("text")].filter((text) => text.textContent === "*");
    await waitFor(() => {
      expect(marks()).toHaveLength(1);
    });
    expect(Number(marks()[0]?.getAttribute("y"))).toBeGreaterThan(0);

    const bars = document.querySelector(".recharts-bar")?.closest(".recharts-wrapper");
    if (!bars) throw new Error("no bars");
    fireEvent.mouseMove(bars, { clientX: 200, clientY: 60 });
    await waitFor(() => {
      expect(bars.querySelector(".recharts-tooltip-wrapper")).toHaveTextContent(/^Feb 2026.*Savings rate–\* uses rate from/);
    });
  });

  it("labels its axis with amounts when the totals are tiny", async () => {
    sizeCharts();
    await openDashboard("/?period=year-to-date", { entryCount: 1, months: [{ month: "2026-01-01", totals: fakeTotals(0, 3) }] });

    expect(await screen.findByText("0.03")).toBeInTheDocument();
    expect(screen.queryByText(/NaN/)).not.toBeInTheDocument();
  });

  it("is not there for a period within one month", async () => {
    await openDashboard("/?period=last-month", february);

    expect(screen.getByRole("region", { name: "Income by category" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Income vs expenses by month" })).not.toBeInTheDocument();
  });
});

// jsdom lays nothing out, so a chart would have no size and draw nothing.
function sizeCharts() {
  vi.stubGlobal("ResizeObserver", vi.fn(function () {
    return { observe: vi.fn(), unobserve: vi.fn(), disconnect: vi.fn() };
  }));
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(360);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(240);
}
