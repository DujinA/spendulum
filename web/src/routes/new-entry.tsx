import { useMutation, usePrefetchQuery, useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Check, Delete, Undo2 } from "lucide-react";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { saveError } from "@/api/client";
import { useApi } from "@/api/context";
import {
  categoriesQuery,
  createEntry,
  currenciesQuery,
  entriesQueryKey,
  invalidateEntryUses,
  settingsQuery,
  type Category,
  type Entry,
  type Kind,
  type NewEntry,
} from "@/api/entries";
import { vendorLabelFor, vendorsQuery, type Vendor } from "@/api/vendors";
import { CurrencyButton, CurrencySheet } from "@/components/currency-picker";
import { EntrySheet } from "@/components/entry-sheet";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { VendorPicker } from "@/components/vendor-picker";
import { addDays, dayLabel, todayIn } from "@/lib/dates";
import {
  currencyLabel,
  findCurrency,
  fitTyped,
  formatMoney,
  formatTyped,
  isAmountKey,
  pressKey,
  toMinorUnits,
  toTyped,
} from "@/lib/money";
import { useBackToEntries } from "@/lib/navigation";
import { useUndoToasts } from "@/lib/undo-toasts";
import { cn } from "@/lib/utils";
import { newIdempotencyKey } from "@/lib/idempotency";

type Sheet = "vendor" | "category" | "date" | "note" | "currency";

const keys = ["1", "2", "3", "4", "5", "6", "7", "8", "9", ".", "0", "Backspace"] as const;

function isTextField(target: EventTarget | null) {
  return (
    target instanceof HTMLInputElement ||
    target instanceof HTMLTextAreaElement ||
    target instanceof HTMLSelectElement ||
    (target instanceof HTMLElement && target.isContentEditable)
  );
}

function isControl(target: EventTarget | null) {
  return target instanceof HTMLElement && target.closest("button, a") !== null;
}


// Repeat copies an entry into a new one dated today; its category and currency count as the user's picks.
export function NewEntryScreen({ repeat }: { repeat?: Entry | undefined }) {
  const api = useApi();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const backToEntries = useBackToEntries();
  const undoToasts = useUndoToasts();
  const { data: settings } = useSuspenseQuery(settingsQuery(api));
  const { data: categories } = useSuspenseQuery(categoriesQuery(api));
  const { data: currencies } = useSuspenseQuery(currenciesQuery(api));

  const [idempotencyKey, setIdempotencyKey] = useState(() => newIdempotencyKey());
  const [today] = useState(() => todayIn(settings.timeZone));
  const [kind, setKind] = useState<Kind>(repeat?.kind ?? "expense");
  const [currencyCode, setCurrencyCode] = useState(repeat?.currency ?? settings.primaryCurrency);
  // A currency the user picked is never replaced; the primary one, or one Save + another kept, is a vendor's to replace.
  const [currencyFrom, setCurrencyFrom] = useState<"user" | "default">(repeat ? "user" : "default");
  const currency = findCurrency(currencies, currencyCode);
  const [typed, setTyped] = useState(repeat ? toTyped(repeat.amount, currency) : "");
  const [refund, setRefund] = useState(repeat ? repeat.amount < 0 : false);
  const [vendor, setVendor] = useState<{ name: string; isNew: boolean } | undefined>(
    repeat?.vendorName ? { name: repeat.vendorName, isNew: false } : undefined,
  );
  const [categoryId, setCategoryId] = useState<string | undefined>(repeat?.categoryId);
  // A category the user picked is never replaced; one from the vendor's latest entry shows "last time".
  const [categoryFrom, setCategoryFrom] = useState<"user" | "vendor" | undefined>(repeat && "user");
  const [entryDate, setEntryDate] = useState(today);
  const [note, setNote] = useState(repeat?.note ?? "");
  const [sheet, setSheet] = useState<Sheet>();
  // Only a control reached with Tab keeps its own Enter; after a tap or click, Enter saves.
  const focusedByTab = useRef(false);

  const vendorLabel = vendorLabelFor(kind);
  const magnitude = toMinorUnits(typed, currency);
  const kindCategories = categories.filter((c) => c.kind === kind);
  // An archived category is hidden from the picker but stays on a repeated entry.
  const category: Pick<Category, "id" | "name"> | undefined =
    kindCategories.find((c) => c.id === categoryId) ??
    (repeat && repeat.categoryId === categoryId && repeat.kind === kind
      ? { id: repeat.categoryId, name: repeat.categoryName }
      : undefined);
  const draft: NewEntry | undefined =
    magnitude > 0 && category
      ? {
          kind,
          amount: refund ? -magnitude : magnitude,
          currency: currency.code,
          categoryId: category.id,
          entryDate,
          note: note.trim(),
          ...(vendor && { vendorName: vendor.name }),
        }
      : undefined;

  usePrefetchQuery(vendorsQuery(api, kind, ""));

  const save = useMutation({
    mutationFn: ({ body }: { body: NewEntry; another: boolean }) => createEntry(api, idempotencyKey, body),
    onSuccess: async (entry, { another }) => {
      undoToasts.saved(entry.id, `Saved ${formatMoney(entry.amount, findCurrency(currencies, entry.currency))}`);
      void invalidateEntryUses(queryClient);
      if (another) startAnother();
      await queryClient.resetQueries({ queryKey: entriesQueryKey });
      if (!another) await navigate({ to: "/entries", replace: true });
    },
  });

  function submit(another = false) {
    if (draft && !save.isPending) save.mutate({ body: draft, another });
  }

  // The next entry keeps the kind, the date and the currency, and is a new request with its own key.
  function startAnother() {
    setIdempotencyKey(newIdempotencyKey());
    setCurrencyFrom("default");
    setTyped("");
    setRefund(false);
    setVendor(undefined);
    setCategoryId(undefined);
    setCategoryFrom(undefined);
    setNote("");
  }

  function switchKind(next: Kind) {
    if (next === kind) return;
    setKind(next);
    setCategoryId(undefined);
    setCategoryFrom(undefined);
    setRefund(false);
  }

  function forgetPrefill() {
    setCategoryFrom((from) => (from === "vendor" ? undefined : from));
  }

  function switchCurrency(code: string) {
    setCurrencyCode(code);
    setTyped((t) => fitTyped(t, findCurrency(currencies, code)));
  }

  function pickVendor(picked: Vendor) {
    const { latest } = picked;
    setVendor({ name: picked.name, isNew: false });
    if (latest && currencyFrom === "default") switchCurrency(latest.currency);
    if (categoryFrom === "user") return;
    if (latest && kindCategories.some((c) => c.id === latest.categoryId)) {
      setCategoryId(latest.categoryId);
      setCategoryFrom("vendor");
    } else {
      forgetPrefill();
    }
  }

  function toggleRefund() {
    if (kind === "expense") setRefund((on) => !on);
  }

  const onKeyDown = useEffectEvent((event: KeyboardEvent) => {
    if (event.key === "Tab") focusedByTab.current = true;
    if (sheet || event.ctrlKey || event.metaKey || event.altKey || isTextField(event.target)) return;

    if (isAmountKey(event.key)) {
      event.preventDefault();
      setTyped((t) => pressKey(t, event.key, currency));
    } else if (event.key === "-") {
      event.preventDefault();
      toggleRefund();
    } else if (event.key === "Enter" && !(focusedByTab.current && isControl(event.target))) {
      event.preventDefault();
      submit();
    }
  });

  useEffect(() => {
    const onPointerDown = () => {
      focusedByTab.current = false;
    };
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("pointerdown", onPointerDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("pointerdown", onPointerDown);
    };
  }, []);

  return (
    <section className="flex min-h-0 flex-1 flex-col gap-3 md:mx-auto md:w-full md:max-w-sm md:flex-none">
      <h1 className="sr-only">Add entry</h1>
      <header className="grid grid-cols-[1fr_auto_1fr] items-center">
        <Button variant="ghost" className="text-primary h-11 justify-self-start px-2" onClick={backToEntries}>
          Cancel
        </Button>
        <KindSwitch kind={kind} onChange={switchKind} />
      </header>

      <div className="flex flex-1 flex-col items-center justify-center gap-3 py-2">
        <div className="flex max-w-full items-center gap-2">
          <output
            aria-label="Amount"
            className={cn(
              "min-w-0 truncate text-5xl font-light tracking-tight tabular-nums",
              !typed && "text-muted-foreground",
              refund && "text-refund",
              kind === "income" && "text-income",
            )}
          >
            {refund && "−"}
            {formatTyped(typed)}
            <span className="sr-only"> {currencyLabel(currency.code)}</span>
          </output>
          <CurrencyButton
            code={currency.code}
            primaryCurrency={settings.primaryCurrency}
            onClick={() => {
              setSheet("currency");
            }}
          />
        </div>
        {kind === "expense" && (
          <button
            type="button"
            aria-pressed={refund}
            onClick={toggleRefund}
            className={cn(
              "flex h-11 items-center gap-1.5 rounded-full border px-4 text-sm",
              refund ? "border-refund text-refund font-semibold" : "text-muted-foreground",
            )}
          >
            <Undo2 className="size-4" aria-hidden />
            Refund
          </button>
        )}
      </div>

      <div className="grid grid-cols-2 gap-2">
        <Tile
          label={vendorLabel}
          value={vendor?.name}
          hint={vendor?.isNew ? "new" : undefined}
          placeholder="Optional"
          onClick={() => { setSheet("vendor"); }}
        />
        <Tile
          label="Category"
          value={category?.name}
          hint={category && categoryFrom === "vendor" ? "last time" : undefined}
          placeholder="Pick one"
          onClick={() => { setSheet("category"); }}
        />
        <Tile label="Date" value={dayLabel(entryDate, today)} onClick={() => { setSheet("date"); }} />
        <Tile label="Note" value={note.trim() || undefined} placeholder="Optional" onClick={() => { setSheet("note"); }} />
      </div>

      {save.error && (
        <p role="alert" className="text-destructive text-sm">
          {saveError(save.error)}
        </p>
      )}

      <Keypad
        onKey={(key) => {
          setTyped((t) => pressKey(t, key, currency));
        }}
      />

      <div className="grid grid-cols-2 gap-2">
        <Button
          variant="outline"
          className="h-12 text-base"
          disabled={!draft || save.isPending}
          onClick={() => {
            submit(true);
          }}
        >
          Save + another
        </Button>
        <Button
          className="h-12 text-base"
          disabled={!draft || save.isPending}
          onClick={() => {
            submit();
          }}
        >
          Save
        </Button>
      </div>

      <CurrencySheet
        title="Currency"
        open={sheet === "currency"}
        primaryCurrency={settings.primaryCurrency}
        selected={currency.code}
        onPick={(code) => {
          switchCurrency(code);
          setCurrencyFrom("user");
          setSheet(undefined);
        }}
        onClose={() => {
          setSheet(undefined);
        }}
      />
      <EntrySheet title={vendorLabel} open={sheet === "vendor"} onClose={() => { setSheet(undefined); }}>
        <VendorPicker
          kind={kind}
          label={vendorLabel}
          primaryCurrency={settings.primaryCurrency}
          initialName={vendor?.name ?? ""}
          open={sheet === "vendor"}
          onPick={(picked) => {
            pickVendor(picked);
            setSheet(undefined);
          }}
          onCreate={(name) => {
            setVendor({ name, isNew: true });
            forgetPrefill();
            setSheet(undefined);
          }}
          onLeaveEmpty={() => {
            setVendor(undefined);
            forgetPrefill();
            setSheet(undefined);
          }}
        />
      </EntrySheet>
      <EntrySheet title="Category" open={sheet === "category"} onClose={() => { setSheet(undefined); }}>
        <CategoryList
          categories={kindCategories}
          selected={category?.id}
          onPick={(id) => {
            setCategoryId(id);
            setCategoryFrom("user");
            setSheet(undefined);
          }}
        />
      </EntrySheet>
      <EntrySheet title="Date" open={sheet === "date"} onClose={() => { setSheet(undefined); }}>
        <DatePicker
          today={today}
          value={entryDate}
          onPick={(date) => {
            setEntryDate(date);
            setSheet(undefined);
          }}
          onChange={setEntryDate}
        />
      </EntrySheet>
      <EntrySheet title="Note" open={sheet === "note"} onClose={() => { setSheet(undefined); }}>
        <form
          className="px-4 pb-4"
          onSubmit={(event) => {
            event.preventDefault();
            setSheet(undefined);
          }}
        >
          <Input
            aria-label="Note"
            autoFocus
            enterKeyHint="done"
            placeholder="Optional note"
            className="h-11"
            value={note}
            onChange={(event) => {
              setNote(event.target.value);
            }}
          />
        </form>
      </EntrySheet>
    </section>
  );
}

function KindSwitch({ kind, onChange }: { kind: Kind; onChange: (kind: Kind) => void }) {
  const options: { value: Kind; label: string }[] = [
    { value: "expense", label: "Expense" },
    { value: "income", label: "Income" },
  ];
  return (
    <div role="radiogroup" aria-label="Kind" className="bg-muted flex rounded-lg p-1">
      {options.map(({ value, label }) => (
        <button
          key={value}
          type="button"
          role="radio"
          aria-checked={kind === value}
          onClick={() => {
            onChange(value);
          }}
          className={cn(
            "text-muted-foreground h-9 rounded-md px-4 text-sm font-medium",
            kind === value && "bg-background text-foreground shadow-sm",
            kind === value && value === "income" && "text-income",
          )}
        >
          {label}
        </button>
      ))}
    </div>
  );
}

function Tile({
  label,
  value,
  hint,
  placeholder,
  onClick,
}: {
  label: string;
  value: string | undefined;
  hint?: string | undefined;
  placeholder?: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="bg-muted flex min-h-14 min-w-0 flex-col items-start justify-center rounded-xl px-3 py-2 text-left"
    >
      <span className="text-muted-foreground text-xs font-medium tracking-wide uppercase">
        {label}
        {hint && <span className="text-primary tracking-normal normal-case"> · {hint}</span>}
      </span>
      <span className={cn("w-full truncate font-medium", !value && "text-muted-foreground font-normal")}>
        {value ?? placeholder}
      </span>
    </button>
  );
}

// The keys never take focus, so Enter on a physical keyboard still saves after a click.
function Keypad({ onKey }: { onKey: (key: string) => void }) {
  return (
    <div role="group" aria-label="Keypad" className="grid grid-cols-3 border-t">
      {keys.map((key) => (
        <button
          key={key}
          type="button"
          tabIndex={-1}
          aria-label={key === "." ? "Decimal point" : key === "Backspace" ? "Delete" : undefined}
          onMouseDown={(event) => {
            event.preventDefault();
          }}
          onClick={() => {
            onKey(key);
          }}
          className="active:bg-muted flex h-13 items-center justify-center border-b text-2xl [&:not(:nth-child(3n))]:border-r"
        >
          {key === "Backspace" ? <Delete className="size-6" aria-hidden /> : key}
        </button>
      ))}
    </div>
  );
}

function CategoryList({
  categories,
  selected,
  onPick,
}: {
  categories: Category[];
  selected: string | undefined;
  onPick: (id: string) => void;
}) {
  return (
    <ul>
      {categories.map((c) => (
        <li key={c.id}>
          <button
            type="button"
            aria-pressed={c.id === selected}
            onClick={() => {
              onPick(c.id);
            }}
            className={cn(
              "flex h-12 w-full items-center justify-between border-b px-4 text-left",
              c.id === selected && "text-primary font-semibold",
            )}
          >
            {c.name}
            {c.id === selected && <Check className="size-4" aria-hidden />}
          </button>
        </li>
      ))}
    </ul>
  );
}

function DatePicker({
  today,
  value,
  onPick,
  onChange,
}: {
  today: string;
  value: string;
  onPick: (date: string) => void;
  onChange: (date: string) => void;
}) {
  const shortcuts = [today, addDays(today, -1), addDays(today, -2)];
  return (
    <div className="flex flex-col gap-4 px-4 pb-4">
      <div className="flex flex-wrap gap-2">
        {shortcuts.map((date) => (
          <button
            key={date}
            type="button"
            aria-pressed={date === value}
            onClick={() => {
              onPick(date);
            }}
            className={cn(
              "bg-muted h-11 rounded-full px-4 text-sm",
              date === value && "bg-primary text-primary-foreground font-semibold",
            )}
          >
            {dayLabel(date, today)}
          </button>
        ))}
      </div>
      <Input
        type="date"
        aria-label="Pick a date"
        max={today}
        className="h-11"
        value={value}
        onChange={(event) => {
          if (event.target.value) onChange(event.target.value);
        }}
      />
    </div>
  );
}
