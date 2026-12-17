import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";

import {
  fakeCategoriesApi,
  fakeEntriesApi,
  fakeSessionApi,
  groceries,
  oldHobby,
  salary,
  server,
  type FakeCategoriesOptions,
  type FakeEntriesOptions,
} from "@/test/api";
import { renderApp } from "@/test/render";

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-03-02T08:30:00Z") });
});

afterEach(() => {
  vi.useRealTimers();
});

const rsd = (amount: number) => ({ amount, currency: "RSD" });

const groceriesTargets = {
  [groceries.id]: [
    { startMonth: "2026-06", target: { amount: 45000, currency: "EUR" } },
    { startMonth: "2026-02", target: rsd(4500000) },
    { startMonth: "2025-11", target: rsd(4000000) },
  ],
};

async function openCategory(name: string, options: FakeCategoriesOptions = {}, entries: FakeEntriesOptions = {}) {
  fakeSessionApi({ loggedIn: true });
  fakeEntriesApi(entries);
  const fake = fakeCategoriesApi(options);
  renderApp("/more/categories");
  await userEvent.click(await screen.findByRole("button", { name }));
  const sheet = await screen.findByRole("dialog", { name: "Edit category" });
  return { fake, sheet, section: within(sheet).getByRole("region", { name: "Budget target" }) };
}

async function history() {
  const list = await screen.findByRole("list", { name: "Budget target history" });
  return within(list)
    .getAllByRole("listitem")
    .map((item) => item.textContent);
}

async function press(name: string | RegExp) {
  await userEvent.click(await screen.findByRole("button", { name }));
}

describe("Budget target on the category edit screen", () => {
  it("shows the current version, and every version with its start month, amount and currency", async () => {
    const { section } = await openCategory("Groceries", { targets: groceriesTargets });

    expect(await within(section).findByText("45,000.00 din a month")).toBeVisible();
    expect(await history()).toEqual([
      "From June 2026450.00 EUR",
      "From February 2026 (current)45,000.00 din",
      "From November 202540,000.00 din",
    ]);
  });

  it("says so when the category has no target, and offers nothing to end", async () => {
    const { section } = await openCategory("Salary");

    expect(await within(section).findByText("No target this month")).toBeVisible();
    expect(within(section).queryByRole("list")).not.toBeInTheDocument();
    expect(within(section).queryByRole("button", { name: "No target from month…" })).not.toBeInTheDocument();
  });

  it("changes the target from the current month in the primary currency by default, keeping earlier months", async () => {
    // Already April in Europe/Belgrade.
    vi.setSystemTime(new Date("2026-03-31T22:30:00Z"));
    const { fake } = await openCategory("Salary", { targets: { [salary.id]: [{ startMonth: "2026-01", target: rsd(20000000) }] } });

    await press("Change from month…");
    const form = await screen.findByRole("dialog", { name: "Change budget target" });
    expect(within(form).getByLabelText("Start month")).toHaveValue("2026-04");
    expect(within(form).getByRole("button", { name: "Save" })).toBeDisabled();
    await userEvent.type(within(form).getByLabelText("Amount a month"), "210000.50");
    await userEvent.click(within(form).getByRole("button", { name: "Save" }));

    await screen.findByRole("dialog", { name: "Edit category" });
    expect(await history()).toEqual(["From April 2026 (current)210,000.50 din", "From January 2026200,000.00 din"]);
    expect(fake.targetChanges).toEqual([{ categoryId: salary.id, startMonth: "2026-04", target: rsd(21000050) }]);
  });

  it("takes another currency and an earlier start month, and a target of 0", async () => {
    const { fake } = await openCategory("Groceries", { targets: groceriesTargets });

    await press("Change from month…");
    await userEvent.type(await screen.findByLabelText("Amount a month"), "0");
    await press(/^Currency/);
    await press("JPY");
    fireEvent.change(await screen.findByLabelText("Start month"), { target: { value: "2025-12" } });
    expect(screen.getByLabelText("Amount a month")).toHaveValue("0");
    await press("Save");

    await waitFor(() => {
      expect(fake.targetChanges).toEqual([{ categoryId: groceries.id, startMonth: "2025-12", target: { amount: 0, currency: "JPY" } }]);
    });
  });

  it("refuses an amount that does not fit the currency and says what does", async () => {
    await openCategory("Groceries");

    await press("Change from month…");
    const amount = await screen.findByLabelText("Amount a month");
    await userEvent.type(amount, "45,000");

    expect(amount).toBeInvalid();
    expect(amount).toHaveAccessibleDescription("Type an amount like 1780.80.");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("names the versions that No target from month… removes before saving, then shows no target", async () => {
    const { fake } = await openCategory("Groceries", { targets: groceriesTargets });

    await press("No target from month…");
    const form = await screen.findByRole("dialog", { name: "End budget target" });
    expect(form).toHaveTextContent("Saving removes the target that starts in June 2026.");
    fireEvent.change(within(form).getByLabelText("Start month"), { target: { value: "2026-02" } });
    expect(form).toHaveTextContent("Saving removes the targets that start in June 2026 and February 2026.");
    await userEvent.click(within(form).getByRole("button", { name: "Save" }));

    await screen.findByRole("dialog", { name: "Edit category" });
    expect(await screen.findByText("No target this month")).toBeVisible();
    expect(await history()).toEqual(["From February 2026 (current)No target", "From November 202540,000.00 din"]);
    expect(fake.targetChanges).toEqual([{ categoryId: groceries.id, startMonth: "2026-02" }]);
  });

  it("says what archiving and deleting do to targets, also when the versions do not load", async () => {
    const note = "Archiving also ends any budget target from this month on and removes later versions.";
    const deleteNote = "Deleting also removes the whole budget target history. This cannot be undone.";
    const { fake } = await openCategory("Groceries", { targets: { [oldHobby.id]: [{ startMonth: "2026-01" }] } });
    expect(await screen.findByText(note)).toBeVisible();
    expect(screen.getByText(deleteNote)).toBeVisible();
    await press("Cancel");

    fake.failTargets = 1;
    await press("Eating out");
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not load the budget target.");
    expect(screen.getByText(note)).toBeVisible();
    expect(screen.getByText(deleteNote)).toBeVisible();
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    await press("Cancel");

    await press("Old hobby");
    expect(await history()).toEqual(["From January 2026 (current)No target"]);
    expect(screen.queryByText(note)).not.toBeInTheDocument();
    expect(screen.getByText(deleteNote)).toBeVisible();
  });

  it("keeps a typed name when a target change is cancelled", async () => {
    const { sheet } = await openCategory("Groceries");
    await userEvent.type(within(sheet).getByLabelText("Name"), " and drugstore");

    await press("Change from month…");
    await press("Cancel");

    expect(await screen.findByLabelText("Name")).toHaveValue("Groceries and drugstore");
  });

  it("leaves the next form open when an earlier change, cancelled while it was being saved, is done", async () => {
    await openCategory("Groceries", { targets: groceriesTargets });
    let answer: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      answer = resolve;
    });
    server.use(
      http.put("*/api/categories/:id/budget-target/:startMonth", async () => {
        await held;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    await press("Change from month…");
    await userEvent.type(await screen.findByLabelText("Amount a month"), "450");
    await press("Save");
    await press("Cancel");
    await press("Change from month…");
    await userEvent.type(await screen.findByLabelText("Amount a month"), "500");

    const reloads = vi.fn();
    server.use(
      http.get("*/api/categories/:id/budget-target", () => {
        reloads();
        return HttpResponse.json([]);
      }),
    );
    answer();
    await waitFor(() => {
      expect(reloads).toHaveBeenCalled();
    });
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(screen.getByLabelText("Amount a month")).toHaveValue("500");
  });

  it("offers no target change while the category is being archived", async () => {
    const { section } = await openCategory("Groceries", { targets: groceriesTargets });
    server.use(http.patch("*/api/categories/:id", () => new Promise<never>(() => undefined)));

    await press("Archive");

    expect(within(section).getByRole("button", { name: "Change from month…" })).toBeDisabled();
    expect(within(section).getByRole("button", { name: "No target from month…" })).toBeDisabled();
  });

  it("keeps the form open with the server's reason when a change is refused", async () => {
    const { fake } = await openCategory("Groceries", { targets: groceriesTargets });

    await press("Change from month…");
    await userEvent.type(await screen.findByLabelText("Amount a month"), "450");
    fake.failTargets = 1;
    await press("Save");

    expect(await screen.findByRole("alert")).toHaveTextContent("The currency is not one the exchange-rate provider supports.");
    expect(screen.getByLabelText("Amount a month")).toHaveValue("450");
  });
});
