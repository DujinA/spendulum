import { queryOptions } from "@tanstack/react-query";

import { apiError, type ApiClient } from "@/api/client";
import { entriesQueryKey } from "@/api/entries";
import type { components, operations } from "@/api/schema.gen";

export type Dashboard = components["schemas"]["Dashboard"];
export type CategoryTotals = components["schemas"]["CategoryTotals"];
export type PeriodTotals = components["schemas"]["PeriodTotals"];
export type MonthTotals = components["schemas"]["MonthTotals"];
export type Figure = components["schemas"]["Figure"];
export type DashboardQuery = NonNullable<operations["getDashboard"]["parameters"]["query"]>;

// Under the entries key, so a change to an entry refreshes the Dashboard too.
export function dashboardQuery(api: ApiClient, query: DashboardQuery) {
  return queryOptions({
    queryKey: [...entriesQueryKey, "dashboard", query],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/dashboard", { params: { query } });
      if (!data) throw apiError(response, error);
      return data;
    },
  });
}
