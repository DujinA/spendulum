import { queryOptions } from "@tanstack/react-query";

import { apiError, type ApiClient } from "@/api/client";
import type { components } from "@/api/schema.gen";

export type BudgetTarget = components["schemas"]["BudgetTarget"];

export function budgetTargetVersionsQuery(api: ApiClient, categoryId: string) {
  return queryOptions({
    queryKey: ["budgetTargetVersions", categoryId],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/categories/{id}/budget-target", { params: { path: { id: categoryId } } });
      if (!data) throw apiError(response, error);
      return data;
    },
  });
}

export async function setBudgetTarget(api: ApiClient, categoryId: string, startMonth: string, body: BudgetTarget) {
  const { error, response } = await api.PUT("/api/categories/{id}/budget-target/{startMonth}", {
    params: { path: { id: categoryId, startMonth } },
    body,
  });
  if (!response.ok) throw apiError(response, error);
}

export async function endBudgetTarget(api: ApiClient, categoryId: string, startMonth: string) {
  const { error, response } = await api.DELETE("/api/categories/{id}/budget-target/{startMonth}", {
    params: { path: { id: categoryId, startMonth } },
  });
  if (!response.ok) throw apiError(response, error);
}
