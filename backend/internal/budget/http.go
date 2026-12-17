package budget

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/DujinA/spendulum/backend/internal/auth"
	"github.com/DujinA/spendulum/backend/internal/httpapi/gen"
	"github.com/DujinA/spendulum/backend/internal/httpapi/problem"
)

const monthLayout = "2006-01"

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) Handler {
	return Handler{svc: svc}
}

func (h Handler) ListBudgetTargetVersions(ctx context.Context, req gen.ListBudgetTargetVersionsRequestObject) (gen.ListBudgetTargetVersionsResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	versions, err := h.svc.Versions(ctx, session.UserID, req.Id)

	switch {
	case errors.Is(err, ErrCategoryNotFound):
		return gen.ListBudgetTargetVersions404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	out := make(gen.ListBudgetTargetVersions200JSONResponse, len(versions))
	for i, v := range versions {
		out[i] = gen.BudgetTargetVersion{StartMonth: v.StartMonth.Format(monthLayout)}
		if v.Target != nil {
			out[i].Target = &gen.BudgetTarget{Amount: &v.Target.Amount, Currency: v.Target.Currency}
		}
	}

	return out, nil
}

func (h Handler) SetBudgetTarget(ctx context.Context, req gen.SetBudgetTargetRequestObject) (gen.SetBudgetTargetResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	month, ok := parseMonth(req.StartMonth)
	if !ok {
		return gen.SetBudgetTarget400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badMonth()}, nil
	}

	if req.Body.Amount == nil {
		return refused(ErrAmountRequired), nil
	}

	err := h.svc.Set(ctx, session.UserID, req.Id, month, Target{Amount: *req.Body.Amount, Currency: req.Body.Currency})

	if rule, ok := errors.AsType[RuleError](err); ok {
		return refused(rule), nil
	}

	switch {
	case errors.Is(err, ErrCategoryNotFound):
		return gen.SetBudgetTarget404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	return gen.SetBudgetTarget204Response{}, nil
}

func (h Handler) EndBudgetTarget(ctx context.Context, req gen.EndBudgetTargetRequestObject) (gen.EndBudgetTargetResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	month, ok := parseMonth(req.StartMonth)
	if !ok {
		return gen.EndBudgetTarget400ApplicationProblemPlusJSONResponse{BadRequestApplicationProblemPlusJSONResponse: badMonth()}, nil
	}

	err := h.svc.End(ctx, session.UserID, req.Id, month)

	switch {
	case errors.Is(err, ErrCategoryNotFound):
		return gen.EndBudgetTarget404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	return gen.EndBudgetTarget204Response{}, nil
}

func refused(rule RuleError) gen.SetBudgetTarget422ApplicationProblemPlusJSONResponse {
	return gen.SetBudgetTarget422ApplicationProblemPlusJSONResponse{
		UnprocessableContentApplicationProblemPlusJSONResponse: gen.UnprocessableContentApplicationProblemPlusJSONResponse(
			problem.New(http.StatusUnprocessableEntity, rule.Error()),
		),
	}
}

func parseMonth(s string) (time.Time, bool) {
	month, err := time.Parse(monthLayout, s)

	return month, err == nil
}

func notFound() gen.NotFoundApplicationProblemPlusJSONResponse {
	return gen.NotFoundApplicationProblemPlusJSONResponse(problem.New(http.StatusNotFound, ""))
}

func badMonth() gen.BadRequestApplicationProblemPlusJSONResponse {
	return gen.BadRequestApplicationProblemPlusJSONResponse(problem.New(http.StatusBadRequest, "The start month must be a month like 2026-03."))
}
