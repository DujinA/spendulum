import { useMutation, useQuery, useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { useId, useState, type SubmitEvent } from "react";

import { budgetTargetVersionsQuery, endBudgetTarget, setBudgetTarget, type BudgetTarget } from "@/api/budget-targets";
import { saveError } from "@/api/client";
import { useApi } from "@/api/context";
import { currenciesQuery, settingsQuery, type Category } from "@/api/entries";
import { CurrencyButton, CurrencyList } from "@/components/currency-picker";
import { SheetHeader } from "@/components/sheet-header";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { monthLabel, todayIn } from "@/lib/dates";
import { amountExample, findCurrency, formatMoney, parseAmount } from "@/lib/money";

export type TargetEdit = "change" | "end";

function useThisMonth() {
  const { data: settings } = useSuspenseQuery(settingsQuery(useApi()));
  return todayIn(settings.timeZone).slice(0, 7);
}

export function BudgetTargetSection({ category, onEdit }: { category: Category; onEdit: (edit: TargetEdit) => void }) {
  const api = useApi();
  const { data: currencies } = useSuspenseQuery(currenciesQuery(api));
  const { data: versions, isError } = useQuery(budgetTargetVersionsQuery(api, category.id));
  const thisMonth = useThisMonth();
  const headingId = useId();

  const current = versions?.find((v) => v.startMonth <= thisMonth);
  const endsOnArchive = !category.archived && versions?.some((v) => v.target && (v === current || v.startMonth > thisMonth));
  const money = (target: BudgetTarget) => formatMoney(target.amount, findCurrency(currencies, target.currency));

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-2">
      <h3 id={headingId} className="text-sm font-medium">
        Budget target
      </h3>
      {!versions && isError && (
        <p role="alert" className="text-destructive text-sm">
          Could not load the budget target. Check your connection and try again.
        </p>
      )}
      {versions && (
        <>
          <p className="tabular-nums">{current?.target ? `${money(current.target)} a month` : "No target this month"}</p>
          {versions.length > 0 && (
            <ul aria-label="Budget target history" className="border-t text-sm">
              {versions.map((v) => (
                <li key={v.startMonth} className="flex min-h-10 items-center justify-between gap-3 border-b">
                  <span>
                    From {monthLabel(v.startMonth)}
                    {v === current && <span className="text-muted-foreground"> (current)</span>}
                  </span>
                  <span className="tabular-nums">{v.target ? money(v.target) : "No target"}</span>
                </li>
              ))}
            </ul>
          )}
          <div className="grid grid-cols-2 gap-2">
            <Button
              type="button"
              variant="outline"
              className="h-11 px-2"
              onClick={() => {
                onEdit("change");
              }}
            >
              Change from month…
            </Button>
            {versions.some((v) => v.target) && (
              <Button
                type="button"
                variant="outline"
                className="h-11 px-2"
                onClick={() => {
                  onEdit("end");
                }}
              >
                No target from month…
              </Button>
            )}
          </div>
          {endsOnArchive && (
            <p className="text-muted-foreground text-sm">
              Archiving the category ends its target from {monthLabel(thisMonth)} and removes later versions.
            </p>
          )}
        </>
      )}
    </section>
  );
}

export function BudgetTargetForm({ category, edit, onDone }: { category: Category; edit: TargetEdit; onDone: () => void }) {
  const api = useApi();
  const queryClient = useQueryClient();
  const { data: settings } = useSuspenseQuery(settingsQuery(api));
  const { data: currencies } = useSuspenseQuery(currenciesQuery(api));
  const { data: versions = [] } = useQuery(budgetTargetVersionsQuery(api, category.id));
  const [startMonth, setStartMonth] = useState(useThisMonth());
  const [typed, setTyped] = useState("");
  const [currencyCode, setCurrencyCode] = useState(settings.primaryCurrency);
  const [pickingCurrency, setPickingCurrency] = useState(false);
  const monthId = useId();
  const amountId = useId();
  const amountErrorId = useId();

  const currency = findCurrency(currencies, currencyCode);
  const amount = parseAmount(typed, currency);
  const amountRefused = typed.trim() !== "" && amount === undefined;
  const removed = versions.filter((v) => v.target && v.startMonth >= startMonth);

  const save = useMutation({
    mutationFn: async () => {
      if (edit === "end") await endBudgetTarget(api, category.id, startMonth);
      else if (amount !== undefined) await setBudgetTarget(api, category.id, startMonth, { amount, currency: currencyCode });
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: budgetTargetVersionsQuery(api, category.id).queryKey });
      onDone();
    },
  });

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!save.isPending) save.mutate();
  }

  if (pickingCurrency) {
    const close = () => {
      setPickingCurrency(false);
    };
    return (
      <>
        <SheetHeader title="Currency" onClose={close} />
        <div className="overflow-y-auto pb-2">
          <CurrencyList
            primaryCurrency={settings.primaryCurrency}
            selected={currencyCode}
            onPick={(code) => {
              setCurrencyCode(code);
              close();
            }}
          />
        </div>
      </>
    );
  }

  return (
    <>
      <SheetHeader title={edit === "end" ? "End budget target" : "Change budget target"} onClose={onDone} />
      <form className="flex flex-col gap-4 overflow-y-auto px-4 pt-2 pb-4" onSubmit={submit}>
        <p className="text-muted-foreground text-sm">
          {edit === "end"
            ? `${category.name} has no target from the start month on. Earlier months keep theirs.`
            : `The target of ${category.name} applies from the start month until the next version starts. Earlier months keep theirs.`}
        </p>
        {edit === "change" && (
          <div className="flex flex-col gap-2">
            <Label htmlFor={amountId}>Amount a month</Label>
            <div className="flex items-center gap-3">
              <Input
                id={amountId}
                inputMode="decimal"
                autoComplete="off"
                className="h-11 tabular-nums"
                aria-invalid={amountRefused}
                aria-describedby={amountRefused ? amountErrorId : undefined}
                value={typed}
                onChange={(event) => {
                  setTyped(event.target.value);
                }}
              />
              <CurrencyButton
                code={currencyCode}
                primaryCurrency={settings.primaryCurrency}
                onClick={() => {
                  setPickingCurrency(true);
                }}
              />
            </div>
            {amountRefused && (
              <p id={amountErrorId} className="text-destructive text-sm">
                Type an amount like {amountExample(currency)}.
              </p>
            )}
          </div>
        )}
        <div className="flex flex-col gap-2">
          <Label htmlFor={monthId}>Start month</Label>
          {/* A browser without a month picker shows a text field, where the pattern applies. */}
          <Input
            id={monthId}
            type="month"
            required
            pattern="\d{4}-(0[1-9]|1[0-2])"
            title="A month like 2026-03"
            className="h-11"
            value={startMonth}
            onChange={(event) => {
              setStartMonth(event.target.value);
            }}
          />
        </div>
        {edit === "end" && removed.length > 0 && (
          <p className="text-sm">
            Saving removes the {removed.length > 1 ? "targets that start" : "target that starts"} in{" "}
            {removed.map((v) => monthLabel(v.startMonth)).join(" and ")}.
          </p>
        )}
        {save.error && (
          <p role="alert" className="text-destructive text-sm">
            {saveError(save.error)}
          </p>
        )}
        <Button type="submit" className="h-11" disabled={save.isPending || (edit === "change" && amount === undefined)}>
          Save
        </Button>
      </form>
    </>
  );
}
