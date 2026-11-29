package vendors

import (
	"context"
	"errors"
	"net/http"

	"github.com/DujinA/spendulum/backend/internal/auth"
	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/httpapi/gen"
	"github.com/DujinA/spendulum/backend/internal/httpapi/problem"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) Handler {
	return Handler{svc: svc}
}

func (h Handler) ListVendors(ctx context.Context, req gen.ListVendorsRequestObject) (gen.ListVendorsResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	// Without a kind, entries of either kind count.
	var kind category.Kind
	if req.Params.Kind != nil {
		kind = category.Kind(*req.Params.Kind)
	}

	if kind != "" && kind != category.Expense && kind != category.Income {
		return gen.ListVendors400ApplicationProblemPlusJSONResponse{
			BadRequestApplicationProblemPlusJSONResponse: gen.BadRequestApplicationProblemPlusJSONResponse(
				problem.New(http.StatusBadRequest, "The kind must be expense or income."),
			),
		}, nil
	}

	var name string
	if req.Params.Name != nil {
		name = *req.Params.Name
	}

	m, err := h.svc.Search(ctx, session.UserID, kind, name, req.Params.IncludeArchived != nil && *req.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}

	out := gen.ListVendors200JSONResponse{Vendors: toJSONs(m.Vendors), NearMatches: toJSONs(m.NearMatches)}

	if m.Match != nil {
		match := toJSON(*m.Match)
		out.Match = &match
	}

	return out, nil
}

func (h Handler) UpdateVendor(ctx context.Context, req gen.UpdateVendorRequestObject) (gen.UpdateVendorResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	v, err := h.svc.Update(ctx, session.UserID, req.Id, Change{Name: req.Body.Name, Archived: req.Body.Archived})

	if rule, ok := errors.AsType[RuleError](err); ok {
		return gen.UpdateVendor422ApplicationProblemPlusJSONResponse{UnprocessableContentApplicationProblemPlusJSONResponse: unprocessable(rule)}, nil
	}

	if taken, ok := errors.AsType[NameTakenError](err); ok {
		p := problem.New(http.StatusConflict, taken.Error())

		return gen.UpdateVendor409ApplicationProblemPlusJSONResponse{
			Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Vendor: toJSON(taken.Vendor),
		}, nil
	}

	switch {
	case errors.Is(err, ErrNotFound):
		return gen.UpdateVendor404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	return gen.UpdateVendor200JSONResponse(toJSON(v)), nil
}

func unprocessable(rule RuleError) gen.UnprocessableContentApplicationProblemPlusJSONResponse {
	return gen.UnprocessableContentApplicationProblemPlusJSONResponse(problem.New(http.StatusUnprocessableEntity, rule.Error()))
}

func notFound() gen.NotFoundApplicationProblemPlusJSONResponse {
	return gen.NotFoundApplicationProblemPlusJSONResponse(problem.New(http.StatusNotFound, ""))
}

func (h Handler) DeleteVendor(ctx context.Context, req gen.DeleteVendorRequestObject) (gen.DeleteVendorResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	err := h.svc.Delete(ctx, session.UserID, req.Id)

	switch {
	case errors.Is(err, ErrNotFound):
		return gen.DeleteVendor404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case errors.Is(err, ErrInUse):
		return gen.DeleteVendor409ApplicationProblemPlusJSONResponse{
			ConflictApplicationProblemPlusJSONResponse: gen.ConflictApplicationProblemPlusJSONResponse(problem.New(
				http.StatusConflict, "This vendor still has entries, deleted ones included, so it cannot be deleted. Archive it or merge it into another vendor instead.",
			)),
		}, nil
	case err != nil:
		return nil, err
	}

	return gen.DeleteVendor204Response{}, nil
}

func (h Handler) MergeVendor(ctx context.Context, req gen.MergeVendorRequestObject) (gen.MergeVendorResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	err := h.svc.Merge(ctx, session.UserID, req.Id, req.Body.SurvivorId)

	if rule, ok := errors.AsType[RuleError](err); ok {
		return gen.MergeVendor422ApplicationProblemPlusJSONResponse{UnprocessableContentApplicationProblemPlusJSONResponse: unprocessable(rule)}, nil
	}

	switch {
	case errors.Is(err, ErrNotFound):
		return gen.MergeVendor404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	return gen.MergeVendor204Response{}, nil
}

func toJSONs(vs []Vendor) []gen.Vendor {
	out := make([]gen.Vendor, len(vs))
	for i, v := range vs {
		out[i] = toJSON(v)
	}

	return out
}

func toJSON(v Vendor) gen.Vendor {
	out := gen.Vendor{Id: v.ID, Name: v.Name, Archived: v.Archived, UseCount: v.UseCount, EntryCount: v.EntryCount}

	if v.Latest != nil {
		out.Latest = &gen.LatestUse{CategoryId: v.Latest.CategoryID, CategoryName: v.Latest.CategoryName, Currency: v.Latest.Currency}
	}

	return out
}
