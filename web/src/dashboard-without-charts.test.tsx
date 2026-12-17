import { screen, within } from "@testing-library/react";

import { fakeDashboardApi, fakeEntriesApi, fakeFigure, fakeCategoryTotals, fakeSessionApi, fakeTotals, groceries } from "@/test/api";
import { renderApp } from "@/test/render";

vi.mock("@/components/dashboard-charts", () => {
  throw new Error("Failed to fetch dynamically imported module");
});

it("keeps the figures of the dashboard when the charts cannot be loaded", async () => {
  vi.spyOn(console, "error").mockImplementation(() => undefined);
  fakeSessionApi({ loggedIn: true });
  fakeEntriesApi();
  fakeDashboardApi({
    from: "2026-02-01",
    to: "2026-03-31",
    entryCount: 1,
    totals: fakeTotals(0, 2840000),
    categories: [fakeCategoryTotals(groceries, fakeFigure(2840000))],
    months: [
      { month: "2026-02-01", totals: fakeTotals(0, 2840000) },
      { month: "2026-03-01", totals: fakeTotals(0, 0) },
    ],
  });
  renderApp("/");

  expect(await screen.findByText("Could not load the chart. The table has the same figures.")).toBeVisible();
  expect(screen.getByRole("group", { name: "Expenses" })).toHaveTextContent("28,400.00 din");
  expect(within(screen.getByRole("region", { name: "Expenses by category" })).getByText("Groceries")).toBeVisible();
  expect(screen.getByText("Show as a table")).toBeVisible();
});
