import { useSuspenseQuery } from "@tanstack/react-query";
import { CatchBoundary, useLocation, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useId, type ReactNode } from "react";

import { useApi } from "@/api/context";
import { dashboardQuery, type CategoryTotals, type Figure, type MonthTotals, type PeriodTotals } from "@/api/dashboard";
import { currenciesQuery, settingsQuery } from "@/api/entries";
import { ChoiceChips, type Choice } from "@/components/choice-chips";
import { ShowIn } from "@/components/currency-picker";
import { CustomRange } from "@/components/custom-range";
import { ProvisionalMarker } from "@/components/provisional-marker";
import {
  dashboardPeriodLabels,
  dashboardRange,
  validateDashboardSearch,
  type DashboardPeriod,
  type DashboardSearch,
} from "@/lib/dashboard-search";
import { longDate, shortMonth, todayIn } from "@/lib/dates";
import { useDisplayCurrency } from "@/lib/display-currency";
import { findCurrency, formatMoney, formatPercent, type Currency } from "@/lib/money";
import { cn } from "@/lib/utils";

// Recharts is half the size of the whole app, so the figures show without waiting for it.
const CategoryBars = lazy(() => import("@/components/dashboard-charts").then((m) => ({ default: m.CategoryBars })));
const MonthCharts = lazy(() => import("@/components/dashboard-charts").then((m) => ({ default: m.MonthCharts })));

const periodChoices = Object.entries(dashboardPeriodLabels).map(
  ([value, label]): Choice<DashboardPeriod> => ({ value: value as DashboardPeriod, label }),
);

export function DashboardScreen({ search }: { search: DashboardSearch }) {
  const api = useApi();
  const navigate = useNavigate();
  const { data: settings } = useSuspenseQuery(settingsQuery(api));
  const { data: currencies } = useSuspenseQuery(currenciesQuery(api));
  const { displayCurrency, switchTo, switching } = useDisplayCurrency(settings.primaryCurrency, currencies);
  const { data } = useSuspenseQuery({
    ...dashboardQuery(api, { ...dashboardRange(search, todayIn(settings.timeZone)), displayCurrency }),
    // A refetch renders even with the same figures, so a preset moves on when the app comes back in a later month.
    notifyOnChangeProps: "all",
  });
  // The route's search changes only once its figures have loaded, so the chips read the location to show a pick at once.
  const pending = validateDashboardSearch(useLocation({ select: (location) => location.search as Record<string, unknown> }));
  const update = (change: (latest: DashboardSearch) => DashboardSearch) => {
    void navigate({ to: "/", search: change, replace: true });
  };
  const currency = findCurrency(currencies, data.currency);
  const expenses = data.categories.filter((c) => c.kind === "expense");
  const severalMonths = data.from.slice(0, 7) < data.to.slice(0, 7);

  return (
    <section className="flex flex-col gap-4 md:max-w-5xl">
      <header className="flex items-center gap-2">
        <h1 className="mr-auto text-2xl font-semibold tracking-tight">Dashboard</h1>
        <ShowIn
          primaryCurrency={settings.primaryCurrency}
          displayCurrency={displayCurrency}
          switching={switching}
          onPick={switchTo}
        />
      </header>

      <fieldset>
        <legend className="sr-only">Period</legend>
        <ChoiceChips
          choices={periodChoices}
          picked={pending.period ?? "this-month"}
          className="flex-wrap"
          chipClassName="px-3.5"
          onPick={(period) => {
            update(() => (period === "custom" ? { period, from: data.from, to: data.to } : { period }));
          }}
        />
      </fieldset>

      {pending.period === "custom" && (
        <div className="md:max-w-sm">
          <CustomRange
            range={pending}
            onChange={(change) => {
              update((latest) => ({ ...latest, ...change }));
            }}
          />
        </div>
      )}

      <p className="text-muted-foreground -mb-1 text-sm">
        {longDate(data.from)} – {longDate(data.to)}
      </p>

      <div className="grid gap-2 sm:grid-cols-3 sm:gap-3">
        <Card label="Income" figure={data.totals.income} currency={currency} />
        <Card label="Expenses" figure={data.totals.expenses} currency={currency} />
        <Card label="Savings" figure={data.totals.savings} currency={currency}>
          {data.totals.savingsRate !== undefined && (
            <p className="text-muted-foreground text-sm">
              Savings rate <SavingsRate totals={data.totals} />
            </p>
          )}
        </Card>
      </div>

      {data.entryCount === 0 && <p className="text-muted-foreground">No entries in this period. Tap + to record one.</p>}

      <div className="grid gap-6 pt-2 lg:grid-cols-2 lg:items-start lg:gap-10">
        <CategorySection title="Expenses by category" categories={largestFirst(expenses)} currency={currency} bars />
        <div className="flex min-w-0 flex-col gap-6">
          <CategorySection
            title="Income by category"
            categories={data.categories.filter((c) => c.kind === "income")}
            currency={currency}
          />
          {severalMonths && <MonthSection months={data.months} currency={currency} />}
        </div>
      </div>
    </section>
  );
}

// The figures stay on screen when the chart code fails to load.
function Chart({ children, error }: { children: ReactNode; error?: ReactNode }) {
  return (
    <CatchBoundary getResetKey={() => "chart"} errorComponent={() => error}>
      <Suspense>{children}</Suspense>
    </CatchBoundary>
  );
}

// A total with no rate yet goes last; equal totals keep their manual order.
function largestFirst(categories: CategoryTotals[]) {
  return categories.toSorted((a, b) => (b.total.amount ?? -Infinity) - (a.total.amount ?? -Infinity) || 0);
}

function FigureText({ figure, currency }: { figure: Figure; currency: Currency }) {
  return (
    <span className="whitespace-nowrap">
      {figure.amount === undefined ? "No rate yet" : formatMoney(figure.amount, currency)}
      {figure.provisional && <ProvisionalMarker rateDate={figure.rateDate} />}
    </span>
  );
}

// The rate includes every amount that savings do, so it is provisional with them.
function SavingsRate({ totals }: { totals: PeriodTotals }) {
  if (totals.savingsRate === undefined) return "–";
  return (
    <span className="whitespace-nowrap">
      {formatPercent(totals.savingsRate)}
      {totals.savings.provisional && <ProvisionalMarker rateDate={totals.savings.rateDate} />}
    </span>
  );
}

function Card({
  label,
  figure,
  currency,
  children,
}: {
  label: string;
  figure: Figure;
  currency: Currency;
  children?: ReactNode;
}) {
  const id = useId();
  return (
    <div
      role="group"
      aria-labelledby={id}
      className="bg-card text-card-foreground flex flex-wrap items-baseline justify-between gap-x-3 rounded-lg border px-4 py-3 sm:flex-col sm:justify-start sm:gap-1"
    >
      <h2 id={id} className="text-muted-foreground text-sm font-medium">
        {label}
      </h2>
      <p className="text-xl font-semibold">
        <FigureText figure={figure} currency={currency} />
      </p>
      {children && <div className="w-full text-right sm:text-left">{children}</div>}
    </div>
  );
}

function CategorySection({
  title,
  categories,
  currency,
  bars = false,
}: {
  title: string;
  categories: CategoryTotals[];
  currency: Currency;
  bars?: boolean;
}) {
  const id = useId();
  const detailed = categories.some((c) => c.average ?? c.soFar);
  return (
    <section aria-labelledby={id} className="flex min-w-0 flex-col gap-2">
      <h2 id={id} className="text-base font-semibold">
        {title}
      </h2>
      <div className="relative">
        {/* Rows of one height, each with a strip left free, line up with the bands of the chart behind them. */}
        <ul className="grid auto-rows-fr">
          {categories.map((c) => (
            <li
              key={c.categoryId}
              className={cn("grid py-1.5", bars && (detailed ? "grid-rows-[1fr_1rem_1fr]" : "grid-rows-[1.5rem_1rem]"))}
            >
              <div className="flex items-end justify-between gap-3">
                <span className="min-w-0 truncate">
                  {c.name}
                  {c.archived && <span className="text-muted-foreground ml-2 text-sm">Archived</span>}
                </span>
                <span className="font-medium tabular-nums">
                  <FigureText figure={c.total} currency={currency} />
                </span>
              </div>
              {bars && <div />}
              {detailed && (
                <div className="text-muted-foreground flex flex-wrap justify-between gap-x-3 text-xs tabular-nums">
                  {c.average && (
                    <span>
                      Monthly average <FigureText figure={c.average} currency={currency} />
                    </span>
                  )}
                  {c.soFar && (
                    <span>
                      So far <FigureText figure={c.soFar} currency={currency} />
                    </span>
                  )}
                </div>
              )}
            </li>
          ))}
        </ul>
        {bars && (
          // Without a third line the strip sits 0.75rem below the middle of its row.
          <div aria-hidden className={cn("pointer-events-none absolute inset-0", !detailed && "top-3 -bottom-3")}>
            <Chart>
              <CategoryBars totals={categories.map((c) => c.total.amount)} />
            </Chart>
          </div>
        )}
      </div>
    </section>
  );
}

function MonthSection({ months, currency }: { months: MonthTotals[]; currency: Currency }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="flex min-w-0 flex-col gap-2">
      <h2 id={id} className="text-base font-semibold">
        Income vs expenses by month
      </h2>
      <div className="h-80">
        <Chart
          error={<p className="text-muted-foreground text-sm">Could not load the chart. The table has the same figures.</p>}
        >
          <MonthCharts months={months} currency={currency} />
        </Chart>
      </div>
      <details>
        <summary className="text-muted-foreground cursor-pointer py-3 text-sm">Show as a table</summary>
        <div className="overflow-x-auto">
          <table className="w-full text-right text-xs tabular-nums">
            <thead>
              <tr className="text-muted-foreground border-b">
                <th className="py-2 text-left font-medium">Month</th>
                <th className="font-medium">Income</th>
                <th className="font-medium">Expenses</th>
                <th className="font-medium">Savings rate</th>
              </tr>
            </thead>
            <tbody>
              {months.map(({ month, totals }) => (
                <tr key={month} className="border-b">
                  <th className="py-2 text-left font-normal">{shortMonth(month)}</th>
                  <td>
                    <FigureText figure={totals.income} currency={currency} />
                  </td>
                  <td>
                    <FigureText figure={totals.expenses} currency={currency} />
                  </td>
                  <td>
                    <SavingsRate totals={totals} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </section>
  );
}
