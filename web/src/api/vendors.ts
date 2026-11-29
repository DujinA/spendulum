import { queryOptions } from "@tanstack/react-query";

import { ApiError, apiError, type ApiClient } from "@/api/client";
import type { Kind } from "@/api/entries";
import type { components } from "@/api/schema.gen";

export type Vendor = components["schemas"]["Vendor"];
export type VendorChange = components["schemas"]["VendorChange"];

export const vendorsQueryKey = ["vendors"] as const;

// The server matches the name by its key and finds the near-matches, so every typed name is its own query.
export function vendorsQuery(api: ApiClient, kind: Kind, name: string) {
  return queryOptions({
    queryKey: [...vendorsQueryKey, kind, name],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/vendors", {
        params: { query: name ? { kind, name } : { kind } },
      });
      if (!data) throw apiError(response, error);
      return data;
    },
  });
}

// Vendors with use counts of either kind, the match first; an archived one is listed only as the match unless includeArchived.
function eitherKindVendorsQuery(api: ApiClient, name: string, includeArchived: boolean) {
  return queryOptions({
    queryKey: [...vendorsQueryKey, includeArchived ? "all" : "unarchived", name],
    queryFn: async () => {
      const { data, error, response } = await api.GET("/api/vendors", {
        params: { query: name ? { includeArchived, name } : { includeArchived } },
      });
      if (!data) throw apiError(response, error);
      return data.match ? [data.match, ...data.vendors] : data.vendors;
    },
  });
}

// More → Vendors lists archived vendors too.
export function allVendorsQuery(api: ApiClient, name: string) {
  return eitherKindVendorsQuery(api, name, true);
}

// A picker leaves archived vendors out, but the exact name finds one, as the Vendor sheet does.
export function pickableVendorsQuery(api: ApiClient, name: string) {
  return eitherKindVendorsQuery(api, name, false);
}

// A rename to another vendor's name, which the renamed one can be merged into instead.
export class VendorNameTakenError extends ApiError {
  readonly vendor: Vendor;

  constructor(detail: string | undefined, vendor: Vendor) {
    super(409, detail);
    this.vendor = vendor;
  }
}

export async function updateVendor(api: ApiClient, id: string, body: VendorChange) {
  const { data, error, response } = await api.PATCH("/api/vendors/{id}", { params: { path: { id } }, body });
  if (data) return data;
  if (response.status === 409 && "vendor" in error) throw new VendorNameTakenError(error.detail, error.vendor);
  throw apiError(response, error);
}

export async function deleteVendor(api: ApiClient, id: string) {
  const { error, response } = await api.DELETE("/api/vendors/{id}", { params: { path: { id } } });
  if (!response.ok) throw apiError(response, error);
}

export async function mergeVendor(api: ApiClient, id: string, survivorId: string) {
  const { error, response } = await api.POST("/api/vendors/{id}/merge", { params: { path: { id } }, body: { survivorId } });
  if (!response.ok) throw apiError(response, error);
}

// On income the vendor is where the money came from.
export function vendorLabelFor(kind: Kind) {
  return kind === "income" ? "Source" : "Vendor";
}
