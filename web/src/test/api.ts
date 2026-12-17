import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";

import type { components } from "@/api/schema.gen";

type Problem = components["schemas"]["Problem"];
type Session = components["schemas"]["Session"];
type Credentials = components["schemas"]["Credentials"];

export const server = setupServer();

export const testEmail = "ana@example.test";
export const testPassword = "correct horse battery";

function problem(status: number, title: string, detail: string, headers: Record<string, string> = {}) {
  return HttpResponse.json<Problem>(
    { type: "about:blank", status, title, detail },
    { status, headers: { "Content-Type": "application/problem+json", ...headers } },
  );
}

export function fakeSessionApi({ loggedIn }: { loggedIn: boolean }) {
  const state = { loggedIn, logins: 0, logouts: 0 };

  server.use(
    http.get<never, never, Session | Problem>("*/api/session", () =>
      state.loggedIn
        ? HttpResponse.json<Session>({ email: testEmail })
        : problem(401, "Unauthorized", "Log in to continue."),
    ),
    http.post<never, Credentials>("*/api/session", async ({ request }) => {
      const { email, password } = await request.json();
      if (email !== testEmail || password !== testPassword) {
        return problem(401, "Unauthorized", "Email or password is incorrect.");
      }
      state.loggedIn = true;
      state.logins++;
      return new HttpResponse(null, { status: 204 });
    }),
    http.delete("*/api/session", () => {
      state.loggedIn = false;
      state.logouts++;
      return new HttpResponse(null, { status: 204 });
    }),
  );

  return state;
}

type Settings = components["schemas"]["Settings"];
type SettingsChange = components["schemas"]["SettingsChange"];
type Category = components["schemas"]["Category"];
type Entry = components["schemas"]["Entry"];
type NewEntry = components["schemas"]["NewEntry"];
type EntryChange = components["schemas"]["EntryChange"];
type EntryPage = components["schemas"]["EntryPage"];
type EntrySummary = components["schemas"]["EntrySummary"];
type Kind = components["schemas"]["Kind"];
type Vendor = components["schemas"]["Vendor"];
type VendorMatches = components["schemas"]["VendorMatches"];
type Currency = components["schemas"]["Currency"];
type ConvertedAmount = components["schemas"]["ConvertedAmount"];
type DisplayTotal = components["schemas"]["DisplayTotal"];

export const testCurrencies: Currency[] = [
  { code: "EUR", minorUnits: 2 },
  { code: "JPY", minorUnits: 0 },
  { code: "KWD", minorUnits: 3 },
  { code: "RSD", minorUnits: 2 },
  { code: "USD", minorUnits: 2 },
];

export function fakeCategory(id: number, kind: Category["kind"], name: string, fields: Partial<Category> = {}): Category {
  return { id: `0195f3a0-0000-7000-8000-${String(id).padStart(12, "0")}`, kind, name, note: "", archived: false, ...fields };
}

export const groceries = fakeCategory(1, "expense", "Groceries", { note: "Food and drugstore" });
export const eatingOut = fakeCategory(2, "expense", "Eating out");
export const otherExpense = fakeCategory(3, "expense", "Other");
export const salary = fakeCategory(4, "income", "Salary");
export const otherIncome = fakeCategory(5, "income", "Other");
export const oldHobby = fakeCategory(6, "expense", "Old hobby", { archived: true });

export interface FakeEntriesOptions {
  settings?: Settings;
  categories?: Category[];
  entries?: Entry[];
  pageSize?: number;
  vendors?: Partial<Record<Kind, Vendor[]>>;
  // The server's near-matches for a typed name; the fake does not compute them.
  nearMatches?: Record<string, Vendor[]>;
  recentCurrencies?: string[];
  // Units of each currency one euro buys on every date, through lastRateDate; later dates are provisional.
  perEUR?: Record<string, number>;
  lastRateDate?: string;
}

// Floats are fine in a fake: tests pick rates whose results are exact.
function fakeConversion(
  entry: Entry,
  display: string,
  perEUR: Record<string, number>,
  lastRateDate: string,
): ConvertedAmount | undefined {
  if (entry.currency === display) return { amount: entry.amount, currency: display, provisional: false };
  const from = perEUR[entry.currency];
  const to = perEUR[display];
  if (from === undefined || to === undefined) return undefined;
  const units = (code: string) => testCurrencies.find((c) => c.code === code)?.minorUnits ?? 2;
  const provisional = entry.entryDate > lastRateDate;
  return {
    amount: Math.round(((entry.amount * to) / from) * 10 ** (units(display) - units(entry.currency))),
    currency: display,
    provisional,
    rateDate: provisional ? lastRateDate : entry.entryDate,
  };
}

let nextVendorId = 1;

export function fakeVendor(fields: Partial<Vendor> & Pick<Vendor, "name">): Vendor {
  const id = `0195f3a2-0000-7000-8000-${String(nextVendorId++).padStart(12, "0")}`;
  const useCount = fields.useCount ?? 0;
  return { id, archived: false, useCount, entryCount: useCount, ...fields };
}

export interface CreateRequest {
  idempotencyKey: string | null;
  body: NewEntry;
}

export interface UpdateRequest {
  id: string;
  idempotencyKey: string | null;
  body: EntryChange;
}

let nextId = 1;

export function fakeEntry(fields: Partial<Entry> & Pick<Entry, "entryDate">): Entry {
  const id = `0195f3a1-0000-7000-8000-${String(nextId++).padStart(12, "0")}`;
  return {
    id,
    kind: "expense",
    amount: 100,
    currency: "RSD",
    categoryId: groceries.id,
    categoryName: groceries.name,
    note: "",
    createdAt: `${fields.entryDate}T12:00:00Z`,
    ...fields,
  };
}

export function fakeEntriesApi({
  settings = { primaryCurrency: "RSD", timeZone: "Europe/Belgrade" },
  categories = [groceries, eatingOut, otherExpense, salary, otherIncome],
  entries = [],
  pageSize = 50,
  vendors = {},
  nearMatches = {},
  recentCurrencies = [],
  perEUR = { EUR: 1, RSD: 117.5, USD: 1.25, JPY: 160, KWD: 0.32 },
  lastRateDate = "2026-03-01",
}: FakeEntriesOptions = {}) {
  const state = {
    settings: { ...settings },
    settingsChanges: [] as SettingsChange[],
    failSettings: 0,
    holdSettings() {
      let release: () => void = () => undefined;
      settingsHeld = new Promise<void>((resolve) => {
        release = resolve;
      });
      return () => {
        settingsHeld = undefined;
        release();
      };
    },
    entries: [...entries],
    recentCurrencies,
    creates: [] as CreateRequest[],
    updates: [] as UpdateRequest[],
    deletes: [] as string[],
    restores: [] as string[],
    deleted: new Set<string>(),
    vendorSearches: [] as { kind: string | null; name: string | null }[],
    holdVendorSearches() {
      let release: () => void = () => undefined;
      vendorsHeld = new Promise<void>((resolve) => {
        release = resolve;
      });
      return () => {
        vendorsHeld = undefined;
        release();
      };
    },
    holdRestores() {
      let release: () => void = () => undefined;
      restoresHeld = new Promise<void>((resolve) => {
        release = resolve;
      });
      return () => {
        restoresHeld = undefined;
        release();
      };
    },
    listRequests: 0,
    listSearches: [] as URLSearchParams[],
    summarySearches: [] as URLSearchParams[],
    failLists: 0,
    failCreates: 0,
    failDeletes: 0,
    failRestores: 0,
    holdLists() {
      let release: () => void = () => undefined;
      held = new Promise<void>((resolve) => {
        release = resolve;
      });
      return () => {
        held = undefined;
        release();
      };
    },
  };
  let held: Promise<void> | undefined;
  let settingsHeld: Promise<void> | undefined;
  let vendorsHeld: Promise<void> | undefined;
  let restoresHeld: Promise<void> | undefined;
  const byKey = new Map<string, Entry>();

  const live = (id: string) => state.entries.find((e) => e.id === id && !state.deleted.has(id));
  const vendorNamed = (name: string) =>
    Object.values(vendors)
      .flat()
      .find((v) => nameKey(v.name) === nameKey(name)) ?? fakeVendor({ name });
  const setVendor = (entry: Entry, name: string | undefined) => {
    delete entry.vendorId;
    delete entry.vendorName;
    const trimmed = name?.trim();
    if (!trimmed) return;
    const vendor = vendorNamed(trimmed);
    entry.vendorId = vendor.id;
    entry.vendorName = vendor.name;
  };

  const sorted = () =>
    state.entries
      .filter((e) => !state.deleted.has(e.id))
      .sort(
      (a, b) => b.entryDate.localeCompare(a.entryDate) || b.createdAt.localeCompare(a.createdAt),
    );

  // The Dashboard is the start page, so any screen can lead to it.
  fakeDashboardApi();
  server.use(
    http.get("*/api/settings", () => HttpResponse.json<Settings>(state.settings)),
    http.patch<never, SettingsChange>("*/api/settings", async ({ request }) => {
      const body = await request.json();
      state.settingsChanges.push(body);
      await settingsHeld;
      if (state.failSettings > 0) {
        state.failSettings--;
        return problem(503, "Service Unavailable", "");
      }
      Object.assign(state.settings, body);
      return HttpResponse.json<Settings>(state.settings);
    }),
    http.get("*/api/categories", () => HttpResponse.json<Category[]>(categories)),
    http.get("*/api/vendors", async ({ request }) => {
      await vendorsHeld;
      const params = new URL(request.url).searchParams;
      const kind = params.get("kind");
      const name = params.get("name");
      state.vendorSearches.push({ kind, name });

      const key = nameKey(name ?? "");
      const all = kind === "expense" || kind === "income" ? (vendors[kind] ?? []) : [];
      const match = key ? all.find((v) => nameKey(v.name) === key) : undefined;
      const body: VendorMatches = {
        vendors: all.filter((v) => v !== match && !v.archived && nameKey(v.name).includes(key)),
        nearMatches: match ? [] : (nearMatches[name?.trim() ?? ""] ?? []),
      };
      if (match) body.match = match;
      return HttpResponse.json<VendorMatches>(body);
    }),
    http.get("*/api/currencies", () => HttpResponse.json<Currency[]>(testCurrencies)),
    http.get<never, never, EntryPage | Problem>("*/api/entries", async ({ request }) => {
      state.listRequests++;
      await held;
      if (state.failLists > 0) {
        state.failLists--;
        return problem(503, "Service Unavailable", "");
      }
      const params = new URL(request.url).searchParams;
      state.listSearches.push(params);
      const start = Number(params.get("cursor") ?? "0");
      const all = sorted().filter((e) => matches(e, params));
      const display = params.get("displayCurrency");
      const page: EntryPage = {
        entries: all.slice(start, start + pageSize).map((e) => {
          const converted = display ? fakeConversion(e, display, perEUR, lastRateDate) : undefined;
          return converted ? { ...e, converted } : e;
        }),
      };
      if (start + pageSize < all.length) page.nextCursor = String(start + pageSize);
      return HttpResponse.json<EntryPage>(page);
    }),
    http.post<never, NewEntry>("*/api/entries", async ({ request }) => {
      const body = await request.json();
      const idempotencyKey = request.headers.get("Idempotency-Key");
      state.creates.push({ idempotencyKey, body });

      if (state.failCreates > 0) {
        state.failCreates--;
        return problem(503, "Service Unavailable", "");
      }

      const replay = idempotencyKey === null ? undefined : byKey.get(idempotencyKey);
      if (replay) return HttpResponse.json<Entry>(replay, { status: 201 });

      const category = categories.find((c) => c.id === body.categoryId);
      const entry = fakeEntry({
        kind: body.kind,
        amount: body.amount,
        currency: body.currency ?? state.settings.primaryCurrency,
        categoryId: body.categoryId,
        categoryName: category?.name ?? "",
        entryDate: body.entryDate,
        note: body.note?.trim() ?? "",
        createdAt: new Date().toISOString(),
      });
      setVendor(entry, body.vendorName);
      state.entries.push(entry);
      if (idempotencyKey !== null) byKey.set(idempotencyKey, entry);
      return HttpResponse.json<Entry>(entry, { status: 201 });
    }),
    // Before /api/entries/:id, which would take "summary" for an id.
    http.get("*/api/entries/summary", ({ request }) => {
      const params = new URL(request.url).searchParams;
      state.summarySearches.push(params);
      const matched = sorted().filter((e) => matches(e, params));
      const totals: EntrySummary["totals"] = [];
      for (const e of matched.toSorted((a, b) => a.kind.localeCompare(b.kind) || a.currency.localeCompare(b.currency))) {
        const last = totals.at(-1);
        if (last?.kind === e.kind && last.currency === e.currency) last.amount += e.amount;
        else totals.push({ kind: e.kind, currency: e.currency, amount: e.amount });
      }
      const display = params.get("displayCurrency");
      if (!display) return HttpResponse.json<EntrySummary>({ count: matched.length, totals });
      const displayTotals: DisplayTotal[] = [];
      for (const kind of ["expense", "income"] as const) {
        const converted = matched.filter((e) => e.kind === kind).map((e) => fakeConversion(e, display, perEUR, lastRateDate));
        if (converted.length === 0 || converted.some((c) => c === undefined)) continue;
        const parts = converted.filter((c) => c !== undefined);
        const provisional = parts.filter((c) => c.provisional).map((c) => c.rateDate ?? "");
        displayTotals.push({
          kind,
          amount: parts.reduce((sum, c) => sum + c.amount, 0),
          currency: display,
          provisional: provisional.length > 0,
          ...(provisional.length > 0 && { rateDate: provisional.toSorted()[0] }),
        });
      }
      return HttpResponse.json<EntrySummary>({ count: matched.length, totals, displayTotals });
    }),
    http.get("*/api/entries/currencies", () => HttpResponse.json<string[]>(state.recentCurrencies)),
    http.get<{ id: string }>("*/api/entries/:id", ({ params }) => {
      const entry = live(params.id);
      return entry ? HttpResponse.json<Entry>(entry) : problem(404, "Not Found", "");
    }),
    http.put<{ id: string }, EntryChange>("*/api/entries/:id", async ({ request, params }) => {
      const body = await request.json();
      state.updates.push({ id: params.id, idempotencyKey: request.headers.get("Idempotency-Key"), body });
      const entry = live(params.id);
      if (!entry) return problem(404, "Not Found", "");
      const category = categories.find((c) => c.id === body.categoryId && c.kind === entry.kind);
      if (!category) return problem(422, "Unprocessable Content", "The category does not exist or is of the other kind.");
      Object.assign(entry, {
        amount: body.amount,
        currency: body.currency ?? entry.currency,
        categoryId: category.id,
        categoryName: category.name,
        entryDate: body.entryDate,
        note: body.note?.trim() ?? "",
      });
      setVendor(entry, body.vendorName);
      return HttpResponse.json<Entry>(entry);
    }),
    http.delete<{ id: string }>("*/api/entries/:id", ({ params }) => {
      state.deletes.push(params.id);
      if (state.failDeletes > 0) {
        state.failDeletes--;
        return problem(503, "Service Unavailable", "");
      }
      if (!state.entries.some((e) => e.id === params.id)) return problem(404, "Not Found", "");
      state.deleted.add(params.id);
      return new HttpResponse(null, { status: 204 });
    }),
    http.post<{ id: string }>("*/api/entries/:id/restore", async ({ params }) => {
      state.restores.push(params.id);
      await restoresHeld;
      if (state.failRestores > 0) {
        state.failRestores--;
        return problem(503, "Service Unavailable", "");
      }
      const entry = state.entries.find((e) => e.id === params.id);
      if (!entry) return problem(404, "Not Found", "");
      state.deleted.delete(params.id);
      return HttpResponse.json<Entry>(entry);
    }),
  );

  return state;
}

type Dashboard = components["schemas"]["Dashboard"];
type Figure = components["schemas"]["Figure"];
type PeriodTotals = components["schemas"]["PeriodTotals"];
type CategoryTotals = components["schemas"]["CategoryTotals"];

export function fakeFigure(amount: number, provisionalRateDate?: string): Figure {
  return provisionalRateDate === undefined
    ? { amount, provisional: false }
    : { amount, provisional: true, rateDate: provisionalRateDate };
}

export function fakeTotals(income: number, expenses: number, savingsRate?: number): PeriodTotals {
  return {
    income: fakeFigure(income),
    expenses: fakeFigure(expenses),
    savings: fakeFigure(income - expenses),
    ...(savingsRate !== undefined && { savingsRate }),
  };
}

export function fakeCategoryTotals(category: Category, total: Figure, rest: Pick<CategoryTotals, "average" | "soFar"> = {}): CategoryTotals {
  return { categoryId: category.id, kind: category.kind, name: category.name, archived: category.archived, total, ...rest };
}

// Answers the same figures for every period; the period's dates are those asked for, or March 2026 without any.
export function fakeDashboardApi(dashboard: Partial<Dashboard> = {}) {
  const state = { searches: [] as URLSearchParams[] };
  server.use(
    http.get("*/api/dashboard", ({ request }) => {
      const params = new URL(request.url).searchParams;
      state.searches.push(params);
      return HttpResponse.json<Dashboard>({
        from: params.get("from") ?? "2026-03-01",
        to: params.get("to") ?? "2026-03-31",
        currency: params.get("displayCurrency") ?? "RSD",
        entryCount: 0,
        totals: fakeTotals(0, 0),
        categories: [],
        months: [],
        ...dashboard,
      });
    }),
  );
  return state;
}

function searchKey(text: string) {
  return text.normalize("NFD").replace(/\p{M}/gu, "").replace(/[đĐ]/g, "d").toLowerCase();
}

// The server's search and filters, except that the fake's text matches no amounts.
function matches(entry: Entry, params: URLSearchParams) {
  const q = params.get("q")?.trim();
  const categories = params.getAll("categoryId");
  const kind = params.get("kind");
  const vendor = params.get("vendorId");
  const from = params.get("from");
  const to = params.get("to");
  return (
    (!q || [entry.vendorName ?? "", entry.categoryName, entry.note].some((text) => searchKey(text).includes(searchKey(q)))) &&
    (!kind || entry.kind === kind) &&
    (categories.length === 0 || categories.includes(entry.categoryId)) &&
    (!vendor || entry.vendorId === vendor) &&
    (!from || entry.entryDate >= from) &&
    (!to || entry.entryDate <= to) &&
    (params.get("refunds") !== "true" || entry.amount < 0)
  );
}

type NewCategory = components["schemas"]["NewCategory"];
type CategoryChange = components["schemas"]["CategoryChange"];
type CategoryOrder = components["schemas"]["CategoryOrder"];

// The same key as the server's namekey.Of, so the fake refuses the same names.
function nameKey(name: string) {
  return name.normalize("NFD").replace(/[đĐ]/g, "d").replace(/[^\p{L}\p{N}]/gu, "").toLowerCase();
}

type BudgetTarget = components["schemas"]["BudgetTarget"];
type BudgetTargetVersion = components["schemas"]["BudgetTargetVersion"];

export interface FakeCategoriesOptions {
  categories?: Category[];
  inUse?: string[];
  // Budget target versions by category id.
  targets?: Record<string, BudgetTargetVersion[]>;
}

export function fakeCategoriesApi({
  categories = [groceries, eatingOut, otherExpense, oldHobby, salary, otherIncome],
  inUse = [],
  targets = {},
}: FakeCategoriesOptions = {}) {
  const state = {
    categories: categories.map((c) => ({ ...c })),
    targets: { ...targets },
    targetChanges: [] as { categoryId: string; startMonth: string; target?: BudgetTarget }[],
    failTargets: 0,
    creates: [] as { idempotencyKey: string | null; body: NewCategory }[],
    changes: [] as { id: string; body: CategoryChange }[],
    orders: [] as CategoryOrder[],
    deletes: [] as string[],
    failOrders: 0,
    holdOrders() {
      let release: () => void = () => undefined;
      heldOrders = new Promise<void>((resolve) => {
        release = resolve;
      });
      return () => {
        heldOrders = undefined;
        release();
      };
    },
  };
  let heldOrders: Promise<void> | undefined;
  let nextCategory = 100;

  const listed = (withArchived: boolean) =>
    [...state.categories.filter((c) => c.kind === "expense"), ...state.categories.filter((c) => c.kind === "income")].filter(
      (c) => withArchived || !c.archived,
    );
  const nameTaken = (kind: Category["kind"], name: string, exceptId?: string) => {
    const existing = state.categories.find((c) => c.kind === kind && c.id !== exceptId && nameKey(c.name) === nameKey(name));
    return existing && problem(422, "Unprocessable Content", `An ${kind} category named “${existing.name}” already exists.`);
  };
  const failsTarget = () => state.failTargets > 0 && state.failTargets-- > 0;
  const replaceVersions = (id: string, kept: (v: BudgetTargetVersion) => boolean, added: BudgetTargetVersion) => {
    state.targets[id] = [...(state.targets[id] ?? []).filter(kept), added].toSorted((a, b) =>
      b.startMonth.localeCompare(a.startMonth),
    );
  };

  server.use(
    http.get<{ id: string }>("*/api/categories/:id/budget-target", ({ params }) =>
      failsTarget()
        ? problem(503, "Service Unavailable", "")
        : HttpResponse.json<BudgetTargetVersion[]>(state.targets[params.id] ?? []),
    ),
    http.put<{ id: string; startMonth: string }, BudgetTarget>(
      "*/api/categories/:id/budget-target/:startMonth",
      async ({ request, params: { id, startMonth } }) => {
        const target = await request.json();
        state.targetChanges.push({ categoryId: id, startMonth, target });
        if (failsTarget()) return problem(422, "Unprocessable Content", "The currency is not one the exchange-rate provider supports.");
        replaceVersions(id, (v) => v.startMonth !== startMonth, { startMonth, target });
        return new HttpResponse(null, { status: 204 });
      },
    ),
    http.delete<{ id: string; startMonth: string }>(
      "*/api/categories/:id/budget-target/:startMonth",
      ({ params: { id, startMonth } }) => {
        state.targetChanges.push({ categoryId: id, startMonth });
        replaceVersions(id, (v) => v.startMonth < startMonth, { startMonth });
        return new HttpResponse(null, { status: 204 });
      },
    ),
    http.get("*/api/categories", ({ request }) =>
      HttpResponse.json<Category[]>(listed(new URL(request.url).searchParams.get("includeArchived") === "true")),
    ),
    http.post<never, NewCategory>("*/api/categories", async ({ request }) => {
      const body = await request.json();
      state.creates.push({ idempotencyKey: request.headers.get("Idempotency-Key"), body });
      const taken = nameTaken(body.kind, body.name);
      if (taken) return taken;
      const created = fakeCategory(nextCategory++, body.kind, body.name.trim(), { note: body.note?.trim() ?? "" });
      state.categories.push(created);
      return HttpResponse.json<Category>(created, { status: 201 });
    }),
    http.patch<{ id: string }, CategoryChange>("*/api/categories/:id", async ({ request, params }) => {
      const body = await request.json();
      state.changes.push({ id: params.id, body });
      const category = state.categories.find((c) => c.id === params.id);
      if (!category) return problem(404, "Not Found", "");
      const taken = body.name === undefined ? undefined : nameTaken(category.kind, body.name, category.id);
      if (taken) return taken;
      if (body.name !== undefined) category.name = body.name.trim();
      if (body.note !== undefined) category.note = body.note.trim();
      if (body.archived !== undefined) category.archived = body.archived;
      return HttpResponse.json<Category>(category);
    }),
    http.delete<{ id: string }>("*/api/categories/:id", ({ params }) => {
      state.deletes.push(params.id);
      if (inUse.includes(params.id)) {
        return problem(409, "Conflict", "This category has entries, so it cannot be deleted. Archive it instead.");
      }
      state.categories = state.categories.filter((c) => c.id !== params.id);
      return new HttpResponse(null, { status: 204 });
    }),
    http.put<never, CategoryOrder>("*/api/categories/order", async ({ request }) => {
      const body = await request.json();
      state.orders.push(body);
      await heldOrders;
      if (state.failOrders > 0) {
        state.failOrders--;
        return problem(503, "Service Unavailable", "");
      }
      const ordered = body.ids.map((id) => state.categories.find((c) => c.id === id)).filter((c) => c !== undefined);
      state.categories = [...state.categories.filter((c) => c.kind !== body.kind), ...ordered];
      return new HttpResponse(null, { status: 204 });
    }),
  );

  return state;
}

type VendorChange = components["schemas"]["VendorChange"];
type VendorMerge = components["schemas"]["VendorMerge"];
type VendorNameTaken = components["schemas"]["VendorNameTaken"];

export interface FakeVendorsOptions {
  vendors?: Vendor[];
}

// Use counts ignore the kind.
export function fakeVendorsApi({ vendors = [] }: FakeVendorsOptions = {}) {
  const state = {
    vendors: vendors.map((v) => ({ ...v })),
    searches: [] as { kind: string | null; name: string | null; includeArchived: boolean }[],
    changes: [] as { id: string; body: VendorChange }[],
    deletes: [] as string[],
    merges: [] as { id: string; body: VendorMerge }[],
  };

  const ranked = () =>
    [...state.vendors].sort((a, b) => b.useCount - a.useCount || nameKey(a.name).localeCompare(nameKey(b.name)));

  server.use(
    http.get("*/api/vendors", ({ request }) => {
      const params = new URL(request.url).searchParams;
      const name = params.get("name");
      const includeArchived = params.get("includeArchived") === "true";
      state.searches.push({ kind: params.get("kind"), name, includeArchived });

      const key = nameKey(name ?? "");
      const all = ranked();
      const match = key ? all.find((v) => nameKey(v.name) === key) : undefined;
      const body: VendorMatches = {
        vendors: all.filter((v) => v !== match && (includeArchived || !v.archived) && nameKey(v.name).includes(key)),
        nearMatches: [],
      };
      if (match) body.match = match;
      return HttpResponse.json<VendorMatches>(body);
    }),
    http.patch<{ id: string }, VendorChange>("*/api/vendors/:id", async ({ request, params }) => {
      const body = await request.json();
      state.changes.push({ id: params.id, body });
      const vendor = state.vendors.find((v) => v.id === params.id);
      if (!vendor) return problem(404, "Not Found", "");
      if (body.name !== undefined) {
        const key = nameKey(body.name);
        if (!key) return problem(422, "Unprocessable Content", "A name needs at least one letter or digit.");
        const holder = state.vendors.find((v) => v.id !== vendor.id && nameKey(v.name) === key);
        if (holder) {
          return HttpResponse.json<VendorNameTaken>(
            {
              type: "about:blank",
              status: 409,
              title: "Conflict",
              detail: `A vendor named “${holder.name}” already exists.`,
              vendor: holder,
            },
            { status: 409, headers: { "Content-Type": "application/problem+json" } },
          );
        }
        vendor.name = body.name.trim();
      }
      if (body.archived !== undefined) vendor.archived = body.archived;
      return HttpResponse.json<Vendor>(vendor);
    }),
    http.delete<{ id: string }>("*/api/vendors/:id", ({ params }) => {
      state.deletes.push(params.id);
      const vendor = state.vendors.find((v) => v.id === params.id);
      if (!vendor) return problem(404, "Not Found", "");
      if (vendor.entryCount > 0) {
        return problem(
          409,
          "Conflict",
          "This vendor still has entries, deleted ones included, so it cannot be deleted. Archive it or merge it into another vendor instead.",
        );
      }
      state.vendors = state.vendors.filter((v) => v !== vendor);
      return new HttpResponse(null, { status: 204 });
    }),
    http.post<{ id: string }, VendorMerge>("*/api/vendors/:id/merge", async ({ request, params }) => {
      const body = await request.json();
      state.merges.push({ id: params.id, body });
      const merged = state.vendors.find((v) => v.id === params.id);
      const survivor = state.vendors.find((v) => v.id === body.survivorId);
      if (!merged || !survivor) return problem(404, "Not Found", "");
      survivor.useCount += merged.useCount;
      survivor.entryCount += merged.entryCount;
      state.vendors = state.vendors.filter((v) => v !== merged);
      return new HttpResponse(null, { status: 204 });
    }),
  );

  return state;
}

export function tooManyLogins(retryAfterSeconds: number) {
  server.use(
    http.post("*/api/session", () =>
      problem(429, "Too Many Requests", "Too many failed logins. Try again later.", {
        "Retry-After": String(retryAfterSeconds),
      }),
    ),
  );
}
