import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { Trash2, Undo2 } from "lucide-react";
import { useId, useState, type ReactNode } from "react";
import { Controller, useForm, useWatch } from "react-hook-form";
import { z } from "zod";

import { deleteFailed, saveError } from "@/api/client";
import { useApi } from "@/api/context";
import {
  categoriesQuery,
  currenciesQuery,
  deleteEntry,
  entriesQueryKey,
  entryQuery,
  settingsQuery,
  invalidatePickerLists,
  updateEntry,
  type Category,
  type Entry,
  type EntryChange,
} from "@/api/entries";
import { vendorLabelFor } from "@/api/vendors";
import { CurrencyButton, CurrencySheet } from "@/components/currency-picker";
import { EntrySheet } from "@/components/entry-sheet";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { VendorPicker } from "@/components/vendor-picker";
import { todayIn } from "@/lib/dates";
import { findCurrency, parseAmount, toTyped, type Currency } from "@/lib/money";
import { useBackToEntries } from "@/lib/navigation";
import { useUndoToasts } from "@/lib/undo-toasts";
import { cn } from "@/lib/utils";

// The amount is read in the currency the form has now, which the user may change.
function entryForm(currencies: Currency[]) {
  return z
    .object({
      amount: z.string(),
      currency: z.string(),
      refund: z.boolean(),
      vendorName: z.string(),
      categoryId: z.string(),
      entryDate: z.iso.date("Pick a date."),
      note: z.string(),
    })
    .superRefine(({ amount, currency: code }, ctx) => {
      const currency = findCurrency(currencies, code);
      const example = currency.minorUnits > 0 ? `1780.${"8".padEnd(currency.minorUnits, "0")}` : "1780";
      const parsed = parseAmount(amount, currency);
      if (parsed === undefined) ctx.addIssue({ code: "custom", path: ["amount"], message: `Type an amount like ${example}.` });
      else if (parsed === 0) ctx.addIssue({ code: "custom", path: ["amount"], message: "The amount must not be 0." });
    });
}

type EntryForm = z.infer<ReturnType<typeof entryForm>>;

// An archived category stays on its entries, so the entry's own one is offered even when the picker hides it.
function categoryChoices(categories: Category[], entry: Entry) {
  const choices: Pick<Category, "id" | "name">[] = categories.filter((c) => c.kind === entry.kind);
  if (!choices.some((c) => c.id === entry.categoryId)) choices.push({ id: entry.categoryId, name: entry.categoryName });
  return choices;
}


export function EditEntryScreen({ entryId }: { entryId: string }) {
  const api = useApi();
  const queryClient = useQueryClient();
  const backToEntries = useBackToEntries();
  const undoToasts = useUndoToasts();
  const { data: entry } = useSuspenseQuery(entryQuery(api, entryId));
  const { data: settings } = useSuspenseQuery(settingsQuery(api));
  const { data: categories } = useSuspenseQuery(categoriesQuery(api));
  const { data: currencies } = useSuspenseQuery(currenciesQuery(api));
  const [today] = useState(() => todayIn(settings.timeZone));
  const [sheet, setSheet] = useState<"vendor" | "currency">();
  const titleId = useId();
  const vendorLabel = vendorLabelFor(entry.kind);

  const { control, register, handleSubmit, setValue, formState } = useForm<EntryForm>({
    resolver: zodResolver(entryForm(currencies)),
    defaultValues: {
      amount: toTyped(entry.amount, findCurrency(currencies, entry.currency)),
      currency: entry.currency,
      refund: entry.amount < 0,
      vendorName: entry.vendorName ?? "",
      categoryId: entry.categoryId,
      entryDate: entry.entryDate,
      note: entry.note,
    },
  });
  const vendorName = useWatch({ control, name: "vendorName" });
  const currencyCode = useWatch({ control, name: "currency" });

  async function showList() {
    void invalidatePickerLists(queryClient);
    await queryClient.resetQueries({ queryKey: entriesQueryKey });
    backToEntries();
  }

  const save = useMutation({
    mutationFn: (body: EntryChange) => updateEntry(api, entry.id, body),
    onSuccess: async (updated) => {
      queryClient.setQueryData(entryQuery(api, updated.id).queryKey, updated);
      await showList();
    },
  });

  const remove = useMutation({
    mutationFn: () => deleteEntry(api, entry.id),
    onSuccess: async () => {
      undoToasts.deleted(entry.id);
      await showList();
    },
  });

  const busy = save.isPending || remove.isPending;

  const submit = handleSubmit((values) => {
    const magnitude = parseAmount(values.amount, findCurrency(currencies, values.currency)) ?? 0;
    const vendor = values.vendorName.trim();
    save.mutate({
      amount: values.refund && entry.kind === "expense" ? -magnitude : magnitude,
      currency: values.currency,
      categoryId: values.categoryId,
      entryDate: values.entryDate,
      note: values.note.trim(),
      ...(vendor && { vendorName: vendor }),
    });
  });

  function pickVendor(name: string) {
    setValue("vendorName", name, { shouldDirty: true });
    setSheet(undefined);
  }

  return (
    <section className="flex flex-col gap-4 md:max-w-md">
      <header className="grid grid-cols-[1fr_auto_1fr] items-center">
        <Button variant="ghost" className="text-primary h-11 justify-self-start px-2" onClick={backToEntries}>
          Cancel
        </Button>
        <h1 id={titleId} className="text-lg font-semibold">
          Edit {entry.kind}
        </h1>
      </header>

      <form aria-labelledby={titleId} noValidate onSubmit={(event) => void submit(event)} className="flex flex-col gap-4">
        <Field label="Amount" error={formState.errors.amount?.message}>
          {(field) => (
            <div className="flex items-center gap-3">
              <Input
                {...field}
                {...register("amount")}
                inputMode="decimal"
                autoComplete="off"
                className="h-11 text-base tabular-nums"
              />
              <CurrencyButton
                code={currencyCode}
                primaryCurrency={settings.primaryCurrency}
                onClick={() => {
                  setSheet("currency");
                }}
              />
            </div>
          )}
        </Field>

        {entry.kind === "expense" && (
          <Controller
            control={control}
            name="refund"
            render={({ field: { value, onChange } }) => (
              <button
                type="button"
                aria-pressed={value}
                onClick={() => {
                  onChange(!value);
                }}
                className={cn(
                  "flex h-11 items-center gap-1.5 self-start rounded-full border px-4 text-sm",
                  value ? "border-refund text-refund font-semibold" : "text-muted-foreground",
                )}
              >
                <Undo2 className="size-4" aria-hidden />
                Refund
              </button>
            )}
          />
        )}

        <button
          type="button"
          onClick={() => {
            setSheet("vendor");
          }}
          className="bg-muted flex min-h-14 min-w-0 flex-col items-start justify-center rounded-xl px-3 py-2 text-left"
        >
          <span className="text-muted-foreground text-xs font-medium tracking-wide uppercase">{vendorLabel}</span>
          <span className={cn("w-full truncate font-medium", !vendorName && "text-muted-foreground font-normal")}>
            {vendorName || "Optional"}
          </span>
        </button>

        <Field label="Category">
          {(field) => (
            <select
              {...field}
              {...register("categoryId")}
              className="border-input dark:bg-input/30 h-11 w-full rounded-md border bg-transparent px-3 text-base"
            >
              {categoryChoices(categories, entry).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          )}
        </Field>

        <Field label="Date" error={formState.errors.entryDate?.message}>
          {(field) => <Input {...field} {...register("entryDate")} type="date" max={today} className="h-11" />}
        </Field>

        <Field label="Note">
          {(field) => <Input {...field} {...register("note")} placeholder="Optional note" className="h-11" />}
        </Field>

        {save.error && (
          <p role="alert" className="text-destructive text-sm">
            {saveError(save.error)}
          </p>
        )}
        {remove.error && (
          <p role="alert" className="text-destructive text-sm">
            {deleteFailed}
          </p>
        )}

        <Button type="submit" className="h-12 text-base" disabled={busy}>
          Save
        </Button>
        <Button
          type="button"
          variant="ghost"
          className="text-destructive h-11"
          disabled={busy}
          onClick={() => {
            remove.mutate();
          }}
        >
          <Trash2 className="size-4" aria-hidden />
          Delete
        </Button>
      </form>

      <CurrencySheet
        title="Currency"
        open={sheet === "currency"}
        primaryCurrency={settings.primaryCurrency}
        selected={currencyCode}
        onPick={(code) => {
          setValue("currency", code, { shouldDirty: true });
          setSheet(undefined);
        }}
        onClose={() => {
          setSheet(undefined);
        }}
      />
      <EntrySheet
        title={vendorLabel}
        open={sheet === "vendor"}
        onClose={() => {
          setSheet(undefined);
        }}
      >
        <VendorPicker
          kind={entry.kind}
          label={vendorLabel}
          primaryCurrency={settings.primaryCurrency}
          initialName={vendorName}
          open={sheet === "vendor"}
          onPick={(picked) => {
            pickVendor(picked.name);
          }}
          onCreate={pickVendor}
          onLeaveEmpty={() => {
            pickVendor("");
          }}
        />
      </EntrySheet>
    </section>
  );
}

interface FieldProps {
  id: string;
  "aria-invalid": boolean;
  "aria-describedby": string | undefined;
}

function Field({
  label,
  error,
  children,
}: {
  label: string;
  error?: string | undefined;
  children: (field: FieldProps) => ReactNode;
}) {
  const id = useId();
  const errorId = `${id}-error`;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      {children({ id, "aria-invalid": error !== undefined, "aria-describedby": error ? errorId : undefined })}
      {error && (
        <p id={errorId} className="text-destructive text-sm">
          {error}
        </p>
      )}
    </div>
  );
}
