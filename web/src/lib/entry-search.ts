import type { EntryFilter, Kind } from "@/api/entries";
import { addDays } from "@/lib/dates";
import { isPeriod, periodRange, type Period } from "@/lib/periods";

// The entry list's search and filters as the URL keeps them; an absent field is not active.
export interface EntriesSearch {
  q?: string | undefined;
  kind?: Kind | undefined;
  category?: string[] | undefined;
  vendor?: string | undefined;
  period?: Period | undefined;
  // Only with the custom period.
  from?: string | undefined;
  to?: string | undefined;
  refunds?: true | undefined;
}

const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function isUuid(value: unknown): value is string {
  return typeof value === "string" && uuidPattern.test(value);
}

// A real calendar day: 2026-02-30 is not one.
function isDate(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}$/.test(value) && addDays(value, 0) === value;
}

// Every field comes back, undefined when unreadable, since the router keeps the raw value of a field left out.
export function validateEntriesSearch(search: Record<string, unknown>): EntriesSearch {
  // The router parses a bare number in the URL, so ?q=1780 arrives as 1780.
  const q = typeof search.q === "number" ? String(search.q) : search.q;
  const kind = search.kind === "expense" || search.kind === "income" ? search.kind : undefined;
  const category = Array.isArray(search.category) ? search.category.filter(isUuid) : [];
  const period = isPeriod(search.period) ? search.period : undefined;
  const custom = period === "custom";
  return {
    q: typeof q === "string" && q.trim() !== "" ? q : undefined,
    kind,
    category: category.length > 0 ? category : undefined,
    vendor: isUuid(search.vendor) ? search.vendor : undefined,
    period,
    from: custom && isDate(search.from) ? search.from : undefined,
    to: custom && isDate(search.to) ? search.to : undefined,
    refunds: search.refunds === true && kind !== "income" ? true : undefined,
  };
}

export function isFiltered(search: EntriesSearch) {
  return Object.values(search).some((value) => value !== undefined);
}

// The filters set in the panel, which leaves out the search text.
export function filterCount(search: EntriesSearch) {
  return [search.kind, search.category, search.vendor, search.period, search.refunds].filter((f) => f !== undefined).length;
}

// The API's search and filters; a period preset becomes entry dates around today in the user's time zone.
export function entryFilter(search: EntriesSearch, today: string): EntryFilter {
  const { from, to } = periodRange(search.period, today, search);
  return {
    ...(search.q !== undefined && { q: search.q.trim() }),
    ...(search.kind !== undefined && { kind: search.kind }),
    ...(search.category !== undefined && { categoryId: search.category }),
    ...(search.vendor !== undefined && { vendorId: search.vendor }),
    ...(from !== undefined && { from }),
    ...(to !== undefined && { to }),
    ...(search.refunds && { refunds: true }),
  };
}
