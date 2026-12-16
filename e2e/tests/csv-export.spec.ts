import { readFile } from "node:fs/promises";

import { expect, test } from "@playwright/test";

import { logIn, recordExpense, unique } from "../api";

test("exports the searched entries as CSV and finds the header and the entry in the file", async ({ page }) => {
  await logIn(page);
  const vendor = unique("Knjižara");
  await recordExpense(page, { amount: -125050, vendorName: vendor, entryDate: "2026-03-01" });

  await page.goto(`/entries?q=${encodeURIComponent(vendor)}`);
  await expect(page.getByRole("link", { name: new RegExp(vendor) })).toBeVisible();
  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "Export" }).click();
  const download = await downloading;

  expect(download.suggestedFilename()).toMatch(/^spendulum-entries-\d{4}-\d{2}-\d{2}\.csv$/);
  expect(await readFile(await download.path(), "utf8")).toBe(
    "kind,entry_date,amount,currency,vendor,category,note,converted_amount,converted_currency,provisional\r\n" +
      `expense,2026-03-01,-1250.50,RSD,${vendor},Other,,-1250.50,RSD,false\r\n`,
  );
});
