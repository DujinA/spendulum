import type { ReactNode } from "react";
import {
  Bar,
  BarChart,
  CartesianGrid,
  LabelList,
  Line,
  LineChart,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

import type { Figure, MonthTotals } from "@/api/dashboard";
import { longDate, shortMonth } from "@/lib/dates";
import { formatCompact, formatMoney, formatPercent, type Currency } from "@/lib/money";

// One band per row of the list in front of it, so the bar lands in the middle of its row.
export function CategoryBars({ totals }: { totals: (number | undefined)[] }) {
  const bars = totals.map((total) => ({ total: total ?? 0 }));
  const amounts = bars.map((bar) => bar.total);
  return (
    <ResponsiveContainer>
      <BarChart
        layout="vertical"
        data={bars}
        margin={{ top: 0, right: 0, bottom: 0, left: 0 }}
        accessibilityLayer={false}
      >
        <XAxis type="number" domain={[Math.min(0, ...amounts), Math.max(1, ...amounts)]} hide />
        <YAxis type="category" hide />
        <Bar dataKey="total" barSize={8} radius={[0, 4, 4, 0]} fill="var(--chart-expense)" isAnimationActive={false} />
      </BarChart>
    </ResponsiveContainer>
  );
}

const tick = { fontSize: 12, fill: "var(--muted-foreground)" };
const margin = { top: 12, right: 4, bottom: 0, left: 0 };
const yAxisWidth = 48;
const markStyle = { fontSize: 14, fill: "var(--foreground)" };

// Amounts and rates have different scales, so they get a plot each over the same months.
export function MonthCharts({ months, currency }: { months: MonthTotals[]; currency: Currency }) {
  return (
    <div className="flex h-full flex-col gap-1">
      <ul className="text-muted-foreground flex gap-4 text-xs">
        <LegendItem className="bg-chart-income size-2.5 rounded-xs">Income</LegendItem>
        <LegendItem className="bg-chart-expense size-2.5 rounded-xs">Expenses</LegendItem>
        <LegendItem className="bg-primary h-0.5 w-4">Savings rate</LegendItem>
      </ul>
      <div className="min-h-0 flex-2">
        <ResponsiveContainer>
          <BarChart data={months} margin={margin} syncId="months" barGap={2} barCategoryGap="20%">
            <CartesianGrid vertical={false} stroke="var(--border)" />
            <XAxis
              dataKey="month"
              tickFormatter={shortMonth}
              tick={tick}
              tickLine={false}
              axisLine={false}
              minTickGap={12}
            />
            <YAxis
              width={yAxisWidth}
              allowDecimals={false}
              tickFormatter={(amount: number) => formatCompact(amount, currency)}
              tick={tick}
              tickLine={false}
              axisLine={false}
            />
            <ReferenceLine y={0} stroke="var(--muted-foreground)" strokeOpacity={0.5} />
            <Tooltip
              cursor={{ fill: "var(--muted)" }}
              filterNull={false}
              isAnimationActive={false}
              content={({ active, payload }) => {
                const month = payload[0]?.payload as MonthTotals | undefined;
                return active && month && <MonthTooltip month={month} currency={currency} />;
              }}
            />
            {(["income", "expenses"] as const).map((kind) => (
              <Bar
                key={kind}
                dataKey={(month: MonthTotals) => month.totals[kind].amount}
                fill={kind === "income" ? "var(--chart-income)" : "var(--chart-expense)"}
                radius={[4, 4, 0, 0]}
                maxBarSize={24}
                isAnimationActive={false}
              >
                <LabelList
                  dataKey={(month: MonthTotals) => (month.totals[kind].provisional ? "*" : "")}
                  position="top"
                  {...markStyle}
                />
              </Bar>
            ))}
          </BarChart>
        </ResponsiveContainer>
      </div>
      <div className="min-h-0 flex-1">
        <ResponsiveContainer>
          <LineChart data={months} margin={{ ...margin, bottom: 8 }} syncId="months">
            <CartesianGrid vertical={false} stroke="var(--border)" />
            {/* A band per month, so each point sits under its month's bars. */}
            <XAxis dataKey="month" scale="band" hide />
            <YAxis
              width={yAxisWidth}
              tickFormatter={formatPercent}
              tickCount={3}
              interval={0}
              tick={tick}
              tickLine={false}
              axisLine={false}
            />
            <ReferenceLine y={0} stroke="var(--muted-foreground)" strokeOpacity={0.5} />
            <Tooltip cursor={{ stroke: "var(--muted-foreground)" }} isAnimationActive={false} content={() => null} />
            <Line
              dataKey={(month: MonthTotals) => month.totals.savingsRate}
              stroke="var(--primary)"
              strokeWidth={2}
              dot={{ r: months.length > 24 ? 2 : 4, fill: "var(--primary)", stroke: "var(--background)", strokeWidth: 1 }}
              isAnimationActive={false}
            >
              <LabelList
                dataKey={(month: MonthTotals) => (month.totals.savingsRate !== undefined && month.totals.savings.provisional ? "*" : "")}
                position="top"
                {...markStyle}
              />
            </Line>
          </LineChart>
        </ResponsiveContainer>
      </div>
    </div>
  );
}

function LegendItem({ className, children }: { className: string; children: ReactNode }) {
  return (
    <li className="flex items-center gap-1.5">
      <span aria-hidden className={className} />
      {children}
    </li>
  );
}

function MonthTooltip({ month: { month, totals }, currency }: { month: MonthTotals; currency: Currency }) {
  const amount = (figure: Figure) => (figure.amount === undefined ? "No rate yet" : formatMoney(figure.amount, currency));
  const rows = [
    { label: "Income", value: amount(totals.income), provisional: totals.income.provisional, line: "bg-chart-income" },
    { label: "Expenses", value: amount(totals.expenses), provisional: totals.expenses.provisional, line: "bg-chart-expense" },
    {
      label: "Savings rate",
      value: totals.savingsRate === undefined ? "–" : formatPercent(totals.savingsRate),
      provisional: totals.savingsRate !== undefined && totals.savings.provisional,
      line: "bg-primary",
    },
  ];
  const rateDate = totals.savings.rateDate;
  return (
    <div className="bg-popover text-popover-foreground rounded-md border px-3 py-2 text-xs shadow-md">
      <p className="text-muted-foreground pb-1">{shortMonth(month)}</p>
      {rows.map(({ label, value, provisional, line }) => (
        <p key={label} className="flex items-center gap-2">
          <span aria-hidden className={`h-0.5 w-3 ${line}`} />
          <span className="text-muted-foreground mr-auto">{label}</span>
          <span className="font-semibold tabular-nums">
            {value}
            {provisional && "*"}
          </span>
        </p>
      ))}
      {rateDate !== undefined && <p className="text-muted-foreground pt-1">* uses rate from {longDate(rateDate)}</p>}
    </div>
  );
}
