import { useQuery, useSuspenseQuery } from "@tanstack/react-query";
import { Check, ChevronDown } from "lucide-react";

import { useApi } from "@/api/context";
import { currenciesQuery, recentCurrenciesQuery } from "@/api/entries";
import { EntrySheet } from "@/components/entry-sheet";
import { currencyChoices, currencyLabel } from "@/lib/money";
import { cn } from "@/lib/utils";

// Highlighted while the entry is in another currency than the primary one.
export function CurrencyButton({
  code,
  primaryCurrency,
  className,
  onClick,
}: {
  code: string;
  primaryCurrency: string;
  className?: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      data-other-currency={code !== primaryCurrency}
      onClick={onClick}
      className={cn(
        "text-muted-foreground flex h-11 shrink-0 items-center gap-1 rounded-full border px-3 text-base font-medium",
        "data-[other-currency=true]:border-primary data-[other-currency=true]:bg-primary/10",
        "data-[other-currency=true]:text-primary data-[other-currency=true]:font-semibold",
        className,
      )}
    >
      <span className="sr-only">Currency </span>
      {currencyLabel(code)}
      <ChevronDown className="size-4" aria-hidden />
    </button>
  );
}

export function CurrencySheet({
  title,
  open,
  primaryCurrency,
  selected,
  onPick,
  onClose,
}: {
  title: string;
  open: boolean;
  primaryCurrency: string;
  selected: string;
  onPick: (code: string) => void;
  onClose: () => void;
}) {
  return (
    <EntrySheet title={title} open={open} onClose={onClose}>
      <CurrencyList primaryCurrency={primaryCurrency} selected={selected} onPick={onPick} />
    </EntrySheet>
  );
}

function CurrencyList({
  primaryCurrency,
  selected,
  onPick,
}: {
  primaryCurrency: string;
  selected: string;
  onPick: (code: string) => void;
}) {
  const api = useApi();
  const { data: currencies } = useSuspenseQuery(currenciesQuery(api));
  // The list opens at once; recently used currencies move up when they arrive.
  const { data: recent = [] } = useQuery(recentCurrenciesQuery(api));
  const choices = currencyChoices(primaryCurrency, recent, currencies.map((c) => c.code));

  return (
    <ul aria-label="Currencies">
      {choices.map(({ code, hint }) => (
        <li key={code}>
          <button
            type="button"
            aria-pressed={code === selected}
            onClick={() => {
              onPick(code);
            }}
            className={cn(
              "flex h-12 w-full items-center gap-3 border-b px-4 text-left",
              code === selected && "text-primary font-semibold",
            )}
          >
            <span className="font-medium tabular-nums">{code}</span>
            {hint && <span className="text-muted-foreground text-sm font-normal">{hint}</span>}
            {code === selected && <Check className="ml-auto size-4" aria-hidden />}
          </button>
        </li>
      ))}
    </ul>
  );
}
