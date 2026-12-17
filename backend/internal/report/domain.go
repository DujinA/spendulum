package report

import (
	"math/big"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/fx"
)

// Period is calendar days in UTC, both ends included. A zero From is the month of the first entry or the current month, whichever comes first; a zero To the end of the current month.
type Period struct {
	From, To time.Time
}

func (p Period) resolve(first, today time.Time) Period {
	if p.From.IsZero() {
		p.From = monthStart(earlier(first, today))
	}

	if p.To.IsZero() {
		p.To = monthEnd(today)
	}

	return p
}

func (p Period) covers(from, to time.Time) bool {
	return !from.Before(p.From) && !to.After(p.To)
}

// Figure is a rounded total. It has no amount when one of the amounts in it has no rate yet, or when it is too large.
type Figure struct {
	Amount      *int64
	Provisional bool
	RateDate    time.Time
}

type Totals struct {
	Income, Expenses, Savings Figure
	// SavingsRate is nil without income.
	SavingsRate *float64
}

type MonthTotals struct {
	Totals

	Month time.Time
}

type CategoryTotals struct {
	Category category.Category
	Total    Figure
	// Average is nil when no completed month counts. SoFar is nil when the period leaves out the current month.
	Average, SoFar *Figure
}

type Dashboard struct {
	Period     Period
	Currency   string
	EntryCount int
	Totals     Totals
	Categories []CategoryTotals
	Months     []MonthTotals
}

type categoryMonth struct {
	category uuid.UUID
	month    time.Time
}

func newDashboard(p Period, first, today time.Time, categories []category.Category, days []entry.ConvertedDay) Dashboard {
	d := Dashboard{Period: p}
	amounts, used, last := map[categoryMonth][]fx.Conversion{}, map[uuid.UUID]bool{}, today

	for _, day := range days {
		k := categoryMonth{day.CategoryID, monthStart(day.EntryDate)}
		amounts[k] = append(amounts[k], day.Conversion)
		used[day.CategoryID] = true
		last = later(last, day.EntryDate)
		d.EntryCount += day.Count
	}

	var months []time.Time
	if !p.To.Before(p.From) {
		// Months after the current one are listed only up to the last entry, so a far end date adds no empty ones.
		months = monthsOf(Period{From: p.From, To: earlier(p.To, last)})
	}

	current := monthStart(today)
	income, expenses := make([][]fx.Conversion, len(months)), make([][]fx.Conversion, len(months))

	for _, c := range categories {
		sums, completed := make([]fx.Conversion, len(months)), []fx.Conversion{}

		for i, m := range months {
			sums[i] = fx.Total(amounts[categoryMonth{c.ID, m}])

			// Months before the first entry are not counted (#10).
			if !m.Before(monthStart(first)) && m.Before(current) && p.covers(m, monthEnd(m)) {
				completed = append(completed, sums[i])
			}

			if c.Kind == category.Income {
				income[i] = append(income[i], sums[i])
			} else {
				expenses[i] = append(expenses[i], sums[i])
			}
		}

		if c.Archived && !used[c.ID] {
			continue
		}

		row := CategoryTotals{Category: c, Total: figure(fx.Total(sums)), Average: average(completed)}
		if p.covers(current, today) {
			row.SoFar = new(figure(fx.Total(amounts[categoryMonth{c.ID, current}])))
		}

		d.Categories = append(d.Categories, row)
	}

	allIncome, allExpenses := make([]fx.Conversion, len(months)), make([]fx.Conversion, len(months))

	for i, m := range months {
		allIncome[i], allExpenses[i] = fx.Total(income[i]), fx.Total(expenses[i])
		d.Months = append(d.Months, MonthTotals{Month: m, Totals: newTotals(allIncome[i], allExpenses[i])})
	}

	d.Totals = newTotals(fx.Total(allIncome), fx.Total(allExpenses))

	return d
}

func newTotals(income, expenses fx.Conversion) Totals {
	minusExpenses := expenses
	if expenses.Amount != nil {
		minusExpenses.Amount = new(big.Rat).Neg(expenses.Amount)
	}

	savings := fx.Total([]fx.Conversion{income, minusExpenses})
	t := Totals{Income: figure(income), Expenses: figure(expenses), Savings: figure(savings)}

	if savings.Amount != nil && income.Amount.Sign() > 0 {
		rate := new(big.Rat).Quo(savings.Amount, income.Amount)
		if thousandths, err := fx.Round(rate.Mul(rate, big.NewRat(1000, 1))); err == nil {
			t.SavingsRate = new(float64(thousandths) / 1000)
		}
	}

	return t
}

func average(months []fx.Conversion) *Figure {
	if len(months) == 0 {
		return nil
	}

	total := fx.Total(months)
	if total.Amount != nil {
		total.Amount = new(big.Rat).Quo(total.Amount, big.NewRat(int64(len(months)), 1))
	}

	return new(figure(total))
}

func figure(c fx.Conversion) Figure {
	f := Figure{Provisional: c.Provisional, RateDate: c.RateDate}

	if c.Amount != nil {
		if amount, err := fx.Round(c.Amount); err == nil {
			f.Amount = &amount
		}
	}

	return f
}

func monthStart(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func monthEnd(d time.Time) time.Time {
	return monthStart(d).AddDate(0, 1, -1)
}

func monthsOf(p Period) []time.Time {
	var out []time.Time
	for m := monthStart(p.From); !m.After(p.To); m = m.AddDate(0, 1, 0) {
		out = append(out, m)
	}

	return out
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}

	return a
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}

	return a
}
