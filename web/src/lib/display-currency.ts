import { useState, useTransition } from "react";

// Remembered on this device only (ADR 0007); without a choice, totals follow the primary currency.
const storageKey = "spendulum.displayCurrency";

export function storedDisplayCurrency(): string | undefined {
  return localStorage.getItem(storageKey) ?? undefined;
}

export function displayCurrencyOf(primaryCurrency: string) {
  return storedDisplayCurrency() ?? primaryCurrency;
}

// Picking the primary currency forgets the choice, so totals follow a later change of the primary currency.
function storeDisplayCurrency(code: string, primaryCurrency: string) {
  if (code === primaryCurrency) localStorage.removeItem(storageKey);
  else localStorage.setItem(storageKey, code);
}

// A switch is a transition, so the list for the previous currency stays on screen while the new one loads.
export function useDisplayCurrency(primaryCurrency: string) {
  const [stored, setStored] = useState(storedDisplayCurrency);
  const [switching, startTransition] = useTransition();
  const switchTo = (code: string) => {
    storeDisplayCurrency(code, primaryCurrency);
    startTransition(() => {
      setStored(code === primaryCurrency ? undefined : code);
    });
  };
  return { displayCurrency: stored ?? primaryCurrency, switchTo, switching };
}
