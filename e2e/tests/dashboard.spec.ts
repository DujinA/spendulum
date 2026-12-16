import { expect, test } from "@playwright/test";

import { logIn, recordEntry, unique } from "../api";

test("switches the Dashboard to Last month and sees that month's totals", async ({ page, isMobile }, testInfo) => {
  // Both browsers and a retry share one account, so each gets months that no other run writes to.
  const year = 2024 - testInfo.retry;
  const [lastMonth, thisMonth] = isMobile ? ["03", "04"] : ["08", "09"];
  await page.clock.setFixedTime(new Date(`${year}-${thisMonth}-02T09:30:00+02:00`));
  await logIn(page);
  const vendorName = unique("Pijaca");
  await recordEntry(page, "income", { amount: 14500000, vendorName, entryDate: `${year}-${lastMonth}-01` });
  await recordEntry(page, "expense", { amount: 6200050, vendorName, entryDate: `${year}-${lastMonth}-31` });
  await recordEntry(page, "expense", { amount: 2740000, vendorName, entryDate: `${year}-${lastMonth}-10` });
  await recordEntry(page, "expense", { amount: 99900, vendorName, entryDate: `${year}-${thisMonth}-01` });

  await page.goto("/");
  const card = (name: string) => page.getByRole("group", { name, exact: true });
  await expect(card("Expenses")).toContainText("999.00 din");

  await page.getByText("Last month", { exact: true }).click();

  await expect(card("Income")).toContainText("145,000.00 din");
  await expect(card("Expenses")).toContainText("89,400.50 din");
  await expect(card("Savings")).toContainText("55,599.50 din");
  await expect(card("Savings")).toContainText("Savings rate 38.3%");
  await expect(page).toHaveURL("/?period=last-month");
  const expenses = page.getByRole("region", { name: "Expenses by category" });
  await expect(expenses.getByRole("listitem").first()).toContainText("89,400.50 din");
});
