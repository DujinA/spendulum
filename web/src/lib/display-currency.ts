import { useState, useTransition } from "react";

import type { Currency } from "@/lib/money";

// Remembered on this device only (ADR 0007); without a choice, totals follow the primary currency.
const storageKey = "spendulum.displayCurrency";

// A remembered currency the rate provider no longer supports falls back to the primary currency.
function storedDisplayCurrency(currencies: Currency[]): string | undefined {
  const code = localStorage.getItem(storageKey);
  return currencies.find((c) => c.code === code)?.code;
}

export function displayCurrencyOf(primaryCurrency: string, currencies: Currency[]) {
  return storedDisplayCurrency(currencies) ?? primaryCurrency;
}

// Picking the primary currency forgets the choice, so totals follow a later change of the primary currency.
function storeDisplayCurrency(code: string, primaryCurrency: string) {
  if (code === primaryCurrency) localStorage.removeItem(storageKey);
  else localStorage.setItem(storageKey, code);
}

// A switch is a transition, so the list for the previous currency stays on screen while the new one loads.
export function useDisplayCurrency(primaryCurrency: string, currencies: Currency[]) {
  const [stored, setStored] = useState(() => storedDisplayCurrency(currencies));
  const [switching, startTransition] = useTransition();
  const switchTo = (code: string) => {
    storeDisplayCurrency(code, primaryCurrency);
    startTransition(() => {
      setStored(code === primaryCurrency ? undefined : code);
    });
  };
  return { displayCurrency: stored ?? primaryCurrency, switchTo, switching };
}
