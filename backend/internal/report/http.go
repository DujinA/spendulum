package report

import (
	"context"
	"errors"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/DujinA/spendulum/backend/internal/auth"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/httpapi/gen"
	"github.com/DujinA/spendulum/backend/internal/httpapi/problem"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) Handler {
	return Handler{svc: svc}
}

func (h Handler) GetDashboard(ctx context.Context, req gen.GetDashboardRequestObject) (gen.GetDashboardResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	var (
		p       Period
		display string
	)

	if req.Params.From != nil {
		p.From = req.Params.From.Time
	}

	if req.Params.To != nil {
		p.To = req.Params.To.Time
	}

	if req.Params.DisplayCurrency != nil {
		display = *req.Params.DisplayCurrency
	}

	d, err := h.svc.Dashboard(ctx, session.UserID, p, display)
	if rule, ok := errors.AsType[entry.RuleError](err); ok {
		return gen.GetDashboard400ApplicationProblemPlusJSONResponse{
			BadRequestApplicationProblemPlusJSONResponse: gen.BadRequestApplicationProblemPlusJSONResponse(problem.New(http.StatusBadRequest, rule.Error())),
		}, nil
	}

	if err != nil {
		return nil, err
	}

	return gen.GetDashboard200JSONResponse(toJSON(d)), nil
}

func toJSON(d Dashboard) gen.Dashboard {
	out := gen.Dashboard{
		From: jsonDate(d.Period.From), To: jsonDate(d.Period.To), Currency: d.Currency, EntryCount: d.EntryCount, Totals: totalsJSON(d.Totals),
		Categories: make([]gen.CategoryTotals, len(d.Categories)), Months: make([]gen.MonthTotals, len(d.Months)),
	}

	for i, c := range d.Categories {
		out.Categories[i] = gen.CategoryTotals{
			CategoryId: c.Category.ID, Kind: gen.Kind(c.Category.Kind), Name: c.Category.Name, Archived: c.Category.Archived,
			Total: figureJSON(c.Total), Average: optionalFigureJSON(c.Average), SoFar: optionalFigureJSON(c.SoFar),
		}
	}

	for i, m := range d.Months {
		out.Months[i] = gen.MonthTotals{Month: jsonDate(m.Month), Totals: totalsJSON(m.Totals)}
	}

	return out
}

func totalsJSON(t Totals) gen.PeriodTotals {
	return gen.PeriodTotals{Income: figureJSON(t.Income), Expenses: figureJSON(t.Expenses), Savings: figureJSON(t.Savings), SavingsRate: t.SavingsRate}
}

func optionalFigureJSON(f *Figure) *gen.Figure {
	if f == nil {
		return nil
	}

	return new(figureJSON(*f))
}

func figureJSON(f Figure) gen.Figure {
	out := gen.Figure{Amount: f.Amount, Provisional: f.Provisional}

	if !f.RateDate.IsZero() {
		out.RateDate = new(jsonDate(f.RateDate))
	}

	return out
}

func jsonDate(d time.Time) openapi_types.Date {
	return openapi_types.Date{Time: d}
}
