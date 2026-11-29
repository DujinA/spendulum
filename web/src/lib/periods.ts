import { addDays } from "@/lib/dates";

// All, the absence of a period, has no bounds.
export type Period = "this-month" | "last-month" | "year-to-date" | "last-12-months" | "custom";

export const periodLabels: Record<Period, string> = {
  "this-month": "This month",
  "last-month": "Last month",
  "year-to-date": "Year to date",
  "last-12-months": "Last 12 months",
  custom: "Custom",
};

export function isPeriod(value: unknown): value is Period {
  return typeof value === "string" && Object.hasOwn(periodLabels, value);
}

export interface DateRange {
  from?: string | undefined;
  to?: string | undefined;
}

// The first day of the month n months after the one date is in.
function monthStart(date: string, n = 0) {
  const [year = 0, month = 1] = date.split("-").map(Number);
  const index = year * 12 + month - 1 + n;
  return `${String(Math.floor(index / 12)).padStart(4, "0")}-${String((index % 12) + 1).padStart(2, "0")}-01`;
}

function monthEnd(date: string) {
  return addDays(monthStart(date, 1), -1);
}

// Presets cover whole calendar months of the user's time zone (#10); a custom range is to the day.
export function periodRange(period: Period | undefined, today: string, custom: DateRange = {}): DateRange {
  switch (period) {
    case undefined:
      return {};
    case "this-month":
      return { from: monthStart(today), to: monthEnd(today) };
    case "last-month":
      return { from: monthStart(today, -1), to: monthEnd(monthStart(today, -1)) };
    case "year-to-date":
      return { from: `${today.slice(0, 4)}-01-01`, to: monthEnd(today) };
    case "last-12-months":
      return { from: monthStart(today, -12), to: addDays(monthStart(today), -1) };
    case "custom":
      return {
        ...(custom.from !== undefined && { from: custom.from }),
        ...(custom.to !== undefined && { to: custom.to }),
      };
  }
}
