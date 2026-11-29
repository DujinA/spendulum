import { useSuspenseQuery } from "@tanstack/react-query";
import { Suspense, useId, type ReactNode } from "react";

import { allCategoriesQuery } from "@/api/categories";
import { useApi } from "@/api/context";
import type { Category, Kind } from "@/api/entries";
import { vendorLabelFor, vendorsQuery } from "@/api/vendors";
import { EntrySheet } from "@/components/entry-sheet";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { EntriesSearch } from "@/lib/entry-search";
import { isPeriod, periodLabels } from "@/lib/periods";
import { cn } from "@/lib/utils";

function nonEmpty(ids: string[] | undefined) {
  return ids?.length ? ids : undefined;
}

const selectClass = "border-input dark:bg-input/30 h-11 w-full rounded-md border bg-transparent px-3 text-base";

export function EntryFilters({
  open,
  search,
  vendorName,
  onChange,
  onClose,
}: {
  open: boolean;
  search: EntriesSearch;
  // The filtered vendor's name from the listed entries, for a vendor the picker does not offer.
  vendorName: string | undefined;
  onChange: (change: (latest: EntriesSearch) => EntriesSearch) => void;
  onClose: () => void;
}) {
  return (
    <EntrySheet title="Filters" open={open} onClose={onClose}>
      <Suspense fallback={<p className="text-muted-foreground px-4 py-3">Loading…</p>}>
        <FilterFields search={search} vendorName={vendorName} onChange={onChange} />
      </Suspense>
    </EntrySheet>
  );
}

const kindChoices: { kind: Kind | undefined; label: string }[] = [
  { kind: undefined, label: "All" },
  { kind: "expense", label: "Expense" },
  { kind: "income", label: "Income" },
];

function FilterFields({
  search,
  vendorName,
  onChange,
}: {
  search: EntriesSearch;
  vendorName: string | undefined;
  onChange: (change: (latest: EntriesSearch) => EntriesSearch) => void;
}) {
  const api = useApi();
  const { data: categories } = useSuspenseQuery(allCategoriesQuery(api));
  // One vendor list serves both kinds; the kind only ranks it, and the filter sorts it by name.
  const { data: vendors } = useSuspenseQuery(vendorsQuery(api, "expense", ""));
  const kindName = useId();
  const periodId = useId();
  const vendorId = useId();
  const vendorLabel = vendorLabelFor(search.kind ?? "expense");
  const picked = new Set(search.category);
  const offered = categories.filter((c) => search.kind === undefined || c.kind === search.kind);
  const vendorChoices: { id: string; name: string }[] = vendors.vendors.toSorted((a, b) => a.name.localeCompare(b.name));
  // An archived vendor is not offered, but one in the URL stays shown.
  if (search.vendor !== undefined && !vendorChoices.some((v) => v.id === search.vendor)) {
    vendorChoices.unshift({ id: search.vendor, name: vendorName ?? `Selected ${vendorLabel.toLowerCase()}` });
  }
  const set = (change: Partial<EntriesSearch>) => {
    onChange((latest) => ({ ...latest, ...change }));
  };

  function pickKind(kind: Kind | undefined) {
    const ofKind = (id: string) => kind === undefined || categories.some((c) => c.id === id && c.kind === kind);
    onChange((latest) => ({
      ...latest,
      kind,
      category: nonEmpty(latest.category?.filter(ofKind)),
      refunds: kind === "income" ? undefined : latest.refunds,
    }));
  }

  function toggleCategory(id: string) {
    onChange((latest) => ({
      ...latest,
      category: latest.category?.includes(id) ? nonEmpty(latest.category.filter((c) => c !== id)) : [...(latest.category ?? []), id],
    }));
  }

  return (
    <div className="flex flex-col gap-5 px-4 pb-4">
      <fieldset className="flex flex-col gap-2">
        <legend className="pb-2 text-sm font-medium">Kind</legend>
        <div className="flex gap-2">
          {kindChoices.map(({ kind, label }) => (
            <label
              key={label}
              className={cn(
                "flex h-11 flex-1 cursor-pointer items-center justify-center rounded-full border text-sm",
                "has-checked:border-primary has-checked:text-primary has-checked:font-semibold has-focus-visible:ring-ring/50 has-focus-visible:ring-[3px]",
              )}
            >
              <input
                type="radio"
                name={kindName}
                className="sr-only"
                checked={search.kind === kind}
                onChange={() => {
                  pickKind(kind);
                }}
              />
              {label}
            </label>
          ))}
        </div>
      </fieldset>

      <div className="flex flex-col gap-2">
        <Label htmlFor={periodId}>Period</Label>
        <select
          id={periodId}
          className={selectClass}
          value={search.period ?? ""}
          onChange={(event) => {
            const value = event.target.value;
            const period = isPeriod(value) ? value : undefined;
            set(period === "custom" ? { period } : { period, from: undefined, to: undefined });
          }}
        >
          <option value="">All</option>
          {Object.entries(periodLabels).map(([period, label]) => (
            <option key={period} value={period}>
              {label}
            </option>
          ))}
        </select>
      </div>

      {search.period === "custom" && <CustomRange search={search} onChange={set} />}

      <fieldset className="flex flex-col">
        <legend className="pb-1 text-sm font-medium">Categories</legend>
        {(search.kind === undefined ? (["expense", "income"] as const) : [search.kind]).map((kind) => (
          <CategoryGroup
            key={kind}
            heading={search.kind === undefined ? (kind === "expense" ? "Expense" : "Income") : undefined}
            categories={offered.filter((c) => c.kind === kind)}
            picked={picked}
            onToggle={toggleCategory}
          />
        ))}
      </fieldset>

      <div className="flex flex-col gap-2">
        <Label htmlFor={vendorId}>{vendorLabel}</Label>
        <select
          id={vendorId}
          className={selectClass}
          value={search.vendor ?? ""}
          onChange={(event) => {
            set({ vendor: event.target.value || undefined });
          }}
        >
          <option value="">Any {vendorLabel.toLowerCase()}</option>
          {vendorChoices.map((vendor) => (
            <option key={vendor.id} value={vendor.id}>
              {vendor.name}
            </option>
          ))}
        </select>
      </div>

      {search.kind !== "income" && (
        <CheckRow
          label="Refunds only"
          checked={search.refunds === true}
          onChange={() => {
            onChange((latest) => ({ ...latest, refunds: latest.refunds ? undefined : true }));
          }}
        />
      )}

      <Button
        variant="outline"
        className="h-11"
        onClick={() => {
          onChange((latest) => ({ q: latest.q }));
        }}
      >
        Clear filters
      </Button>
    </div>
  );
}

function CustomRange({ search, onChange }: { search: EntriesSearch; onChange: (change: Partial<EntriesSearch>) => void }) {
  const fromId = useId();
  const toId = useId();
  return (
    <div className="grid grid-cols-2 gap-3">
      <div className="flex min-w-0 flex-col gap-2">
        <Label htmlFor={fromId}>From</Label>
        <Input
          id={fromId}
          type="date"
          className="h-11 text-base"
          value={search.from ?? ""}
          max={search.to}
          onChange={(event) => {
            onChange({ from: event.target.value || undefined });
          }}
        />
      </div>
      <div className="flex min-w-0 flex-col gap-2">
        <Label htmlFor={toId}>To</Label>
        <Input
          id={toId}
          type="date"
          className="h-11 text-base"
          value={search.to ?? ""}
          min={search.from}
          onChange={(event) => {
            onChange({ to: event.target.value || undefined });
          }}
        />
      </div>
    </div>
  );
}

function CategoryGroup({
  heading,
  categories,
  picked,
  onToggle,
}: {
  heading: string | undefined;
  categories: Category[];
  picked: Set<string>;
  onToggle: (id: string) => void;
}) {
  return (
    <>
      {heading && <p className="text-muted-foreground pt-2 text-xs font-semibold tracking-wide uppercase">{heading}</p>}
      {categories.map((category) => (
        <CheckRow
          key={category.id}
          label={category.name}
          note={category.archived ? "Archived" : undefined}
          checked={picked.has(category.id)}
          onChange={() => {
            onToggle(category.id);
          }}
        />
      ))}
    </>
  );
}

function CheckRow({
  label,
  note,
  checked,
  onChange,
}: {
  label: ReactNode;
  note?: string | undefined;
  checked: boolean;
  onChange: () => void;
}) {
  const noteId = useId();
  return (
    <div className="flex min-h-11 items-center gap-3">
      <label className="flex min-h-11 min-w-0 flex-1 cursor-pointer items-center gap-3">
        <input
          type="checkbox"
          className="accent-primary size-5 shrink-0"
          checked={checked}
          aria-describedby={note ? noteId : undefined}
          onChange={onChange}
        />
        <span className="min-w-0 truncate">{label}</span>
      </label>
      {note && (
        <span id={noteId} className="text-muted-foreground shrink-0 text-sm">
          {note}
        </span>
      )}
    </div>
  );
}
