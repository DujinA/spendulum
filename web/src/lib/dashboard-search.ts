import { isDate } from "@/lib/dates";
import { isPeriod, periodLabels, periodRange, type Period } from "@/lib/periods";

export type DashboardPeriod = Period | "all";

const { custom, ...presets } = periodLabels;

export const dashboardPeriodLabels: Record<DashboardPeriod, string> = { ...presets, all: "All", custom };

export interface DashboardSearch {
  // Absent means This month.
  period?: DashboardPeriod | undefined;
  // Only with the custom period.
  from?: string | undefined;
  to?: string | undefined;
}

// Every field comes back, undefined when unreadable, since the router keeps the raw value of a field left out.
export function validateDashboardSearch(search: Record<string, unknown>): DashboardSearch {
  const period = search.period === "all" || isPeriod(search.period) ? search.period : undefined;
  const isCustom = period === "custom";
  return {
    period,
    from: isCustom && isDate(search.from) ? search.from : undefined,
    to: isCustom && isDate(search.to) ? search.to : undefined,
  };
}

// Without bounds the server takes All: the month of the first entry through the current month.
export function dashboardRange({ period = "this-month", from, to }: DashboardSearch, today: string) {
  return periodRange(period === "all" ? undefined : period, today, { from, to });
}
