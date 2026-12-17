import type { components } from "@/api/schema.gen";

export type Currency = components["schemas"]["Currency"];

// Before the first rate sync the list is empty, so a missing code takes 2, the most common minor units.
export function findCurrency(currencies: readonly Currency[], code: string): Currency {
  return currencies.find((c) => c.code === code) ?? { code, minorUnits: 2 };
}

const symbols: Partial<Record<string, string>> = { RSD: "din" };

const maxIntegerDigits = 12;

export function currencyLabel(currency: string) {
  return symbols[currency] ?? currency;
}

function groupThousands(digits: string) {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

// Amounts are integer minor units, so this works on digits, never on floats: 178080 in RSD is "1780" and "80".
function splitDigits(amount: number, units: number) {
  const digits = String(Math.abs(amount)).padStart(units + 1, "0");
  return { whole: digits.slice(0, digits.length - units), fraction: digits.slice(digits.length - units) };
}

export function formatMoney(amount: number, currency: Currency) {
  const { whole, fraction } = splitDigits(amount, currency.minorUnits);
  const decimals = currency.minorUnits > 0 ? `.${fraction}` : "";
  return `${amount < 0 ? "−" : ""}${groupThousands(whole)}${decimals} ${currencyLabel(currency.code)}`;
}

const compact = new Intl.NumberFormat("en-GB", { notation: "compact", maximumSignificantDigits: 3 });

// For a chart axis: 12500000 in RSD is "125K".
export function formatCompact(amount: number, currency: Currency) {
  return `${amount < 0 ? "−" : ""}${compact.format(toTyped(amount, currency) as `${number}`)}`;
}

const percent = new Intl.NumberFormat("en-GB", { style: "percent", maximumFractionDigits: 1 });

export function formatPercent(ratio: number) {
  return percent.format(ratio).replace("-", "−");
}

export function isAmountKey(key: string) {
  return /^[0-9.,]$/.test(key) || key === "Backspace";
}

export function pressKey(typed: string, key: string, currency: Currency) {
  if (key === "Backspace") return typed.slice(0, -1);

  const units = currency.minorUnits;
  const [whole = "", fraction] = typed.split(".");

  if (key === "." || key === ",") {
    if (fraction !== undefined || units === 0) return typed;
    return `${whole || "0"}.`;
  }

  if (!/^[0-9]$/.test(key)) return typed;
  if (fraction !== undefined) return fraction.length < units ? typed + key : typed;
  if (whole === "0") return key;
  return whole.length < maxIntegerDigits ? typed + key : typed;
}

export function toMinorUnits(typed: string, currency: Currency) {
  const units = currency.minorUnits;
  const [whole = "", fraction = ""] = typed.split(".");
  return Number(`${whole}${fraction.padEnd(units, "0")}`);
}

export function formatTyped(typed: string) {
  const [whole = "", fraction] = typed.split(".");
  const grouped = groupThousands(whole || "0");
  return fraction === undefined ? grouped : `${grouped}.${fraction}`;
}

export function toTyped(amount: number, currency: Currency) {
  const { whole, fraction } = splitDigits(amount, currency.minorUnits);
  return currency.minorUnits > 0 ? `${whole}.${fraction}` : whole;
}

const typedAmount = new RegExp(`^(\\d{1,${String(maxIntegerDigits)}})(?:[.,](\\d*))?$`);

export function parseAmount(text: string, currency: Currency) {
  const match = typedAmount.exec(text.trim());
  if (!match) return undefined;
  const [, whole = "", fraction = ""] = match;
  if (fraction.length > currency.minorUnits) return undefined;
  return Number(whole + fraction.padEnd(currency.minorUnits, "0"));
}

export function amountExample(currency: Currency) {
  return currency.minorUnits > 0 ? `1780.${"8".padEnd(currency.minorUnits, "0")}` : "1780";
}

export function fitTyped(typed: string, currency: Currency) {
  const [whole = "", fraction] = typed.split(".");
  if (fraction === undefined) return typed;
  if (currency.minorUnits === 0) return whole;
  return `${whole}.${fraction.slice(0, currency.minorUnits)}`;
}

export interface CurrencyChoice {
  code: string;
  hint?: "Primary" | "Recently used";
}

// The primary currency is offered even before the first rate sync lists it; a recent one the provider dropped is not.
export function currencyChoices(primary: string, recent: readonly string[], supported: readonly string[]): CurrencyChoice[] {
  const recentOthers = recent.filter((code) => code !== primary && supported.includes(code));
  return [
    { code: primary, hint: "Primary" },
    ...recentOthers.map((code) => ({ code, hint: "Recently used" as const })),
    ...supported.filter((code) => code !== primary && !recentOthers.includes(code)).map((code) => ({ code })),
  ];
}
