import { infiniteQueryOptions, queryOptions, type QueryClient } from "@tanstack/react-query";

import { apiError, type ApiClient } from "@/api/client";
import type { components, operations } from "@/api/schema.gen";
import { vendorsQueryKey } from "@/api/vendors";

export type Entry = components["schemas"]["Entry"];
export type NewEntry = components["schemas"]["NewEntry"];
export type EntryChange = components["schemas"]["EntryChange"];
export type Kind = components["schemas"]["Kind"];
export type Category = components["schemas"]["Category"];
export type SettingsChange = components["schemas"]["SettingsChange"];
export type EntrySummary = components["schemas"]["EntrySummary"];
export type EntryFilter = NonNullable<operations["getEntrySummary"]["parameters"]["query"]>;

export function settingsQuery(api: ApiClient) {
  return queryOptions({
    queryKey: ["settings"],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/settings");
      if (!data) throw apiError(response, error);
      return data;
    },
    staleTime: 5 * 60_000,
  });
}

export async function updateSettings(api: ApiClient, body: SettingsChange) {
  const { data, error, response } = await api.PATCH("/api/settings", { body });
  if (!data) throw apiError(response, error);
  return data;
}

export function currenciesQuery(api: ApiClient) {
  return queryOptions({
    queryKey: ["currencies"],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/currencies");
      if (!data) throw apiError(response, error);
      return data;
    },
    staleTime: 60 * 60_000,
  });
}

export const recentCurrenciesQueryKey = ["recentCurrencies"] as const;

export function recentCurrenciesQuery(api: ApiClient) {
  return queryOptions({
    queryKey: recentCurrenciesQueryKey,
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/entries/currencies");
      if (!data) throw apiError(response, error);
      return data;
    },
  });
}

// The currency picker reads recent currencies without suspending, so a failed prefetch only leaves them out.
export function prefetchRecentCurrencies(queryClient: QueryClient, api: ApiClient) {
  queryClient.query(recentCurrenciesQuery(api)).catch(() => undefined);
}

export function categoriesQuery(api: ApiClient) {
  return queryOptions({
    queryKey: ["categories"],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/categories");
      if (!data) throw apiError(response, error);
      return data;
    },
  });
}

export const entriesQueryKey = ["entries"] as const;

// A change to an entry also changes what the vendor and currency pickers list first.
export function invalidatePickerLists(queryClient: QueryClient) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: vendorsQueryKey }),
    queryClient.invalidateQueries({ queryKey: recentCurrenciesQueryKey }),
  ]);
}

export function invalidateEntries(queryClient: QueryClient) {
  return Promise.all([queryClient.invalidateQueries({ queryKey: entriesQueryKey }), invalidatePickerLists(queryClient)]);
}

export function entriesQuery(api: ApiClient, filter: EntryFilter) {
  return infiniteQueryOptions({
    queryKey: [...entriesQueryKey, "list", filter],
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET("/api/entries", {
        params: { query: pageParam === undefined ? filter : { ...filter, cursor: pageParam } },
      });
      if (!data) throw apiError(response, error);
      return data;
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.nextCursor,
  });
}

export function entrySummaryQuery(api: ApiClient, filter: EntryFilter) {
  return queryOptions({
    queryKey: [...entriesQueryKey, "summary", filter],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/entries/summary", { params: { query: filter } });
      if (!data) throw apiError(response, error);
      return data;
    },
  });
}

export const entryExportQueryKey = ["entryExport"] as const;

// A query, so that clearing the cache when the session ends stops the export.
export function exportQuery(api: ApiClient, filter: EntryFilter) {
  return queryOptions({
    queryKey: [...entryExportQueryKey, filter],
    queryFn: async ({ signal }) => {
      const { data, error, response } = await api.GET("/api/entries/export", { params: { query: filter }, parseAs: "blob", signal });
      if (!data) throw apiError(response, error);
      // The server names the file, because it decides "today" in the user's time zone.
      const name = /filename="(.+)"/.exec(response.headers.get("Content-Disposition") ?? "")?.[1];
      return new File([data], name ?? "spendulum-entries.csv", { type: "text/csv" });
    },
    gcTime: 0,
  });
}

export async function createEntry(api: ApiClient, idempotencyKey: string, body: NewEntry) {
  const { data, error, response } = await api.POST("/api/entries", {
    params: { header: { "Idempotency-Key": idempotencyKey } },
    body,
  });
  if (!data) throw apiError(response, error);
  return data;
}

// Its own key root, so resetting the list never refetches an entry that is open while it is deleted.
export function entryQuery(api: ApiClient, id: string) {
  return queryOptions({
    queryKey: ["entry", id],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/entries/{id}", { params: { path: { id } } });
      if (!data) throw apiError(response, error);
      return data;
    },
  });
}

export async function updateEntry(api: ApiClient, id: string, body: EntryChange) {
  const { data, error, response } = await api.PUT("/api/entries/{id}", { params: { path: { id } }, body });
  if (!data) throw apiError(response, error);
  return data;
}

export async function deleteEntry(api: ApiClient, id: string) {
  const { error, response } = await api.DELETE("/api/entries/{id}", { params: { path: { id } } });
  if (!response.ok) throw apiError(response, error);
}

export async function restoreEntry(api: ApiClient, id: string) {
  const { data, error, response } = await api.POST("/api/entries/{id}/restore", { params: { path: { id } } });
  if (!data) throw apiError(response, error);
  return data;
}
