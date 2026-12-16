package settings

import (
	"context"
	"errors"
	"net/http"

	"github.com/DujinA/spendulum/backend/internal/auth"
	"github.com/DujinA/spendulum/backend/internal/httpapi/gen"
	"github.com/DujinA/spendulum/backend/internal/httpapi/problem"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) Handler {
	return Handler{svc: svc}
}

func (h Handler) GetSettings(ctx context.Context, _ gen.GetSettingsRequestObject) (gen.GetSettingsResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	s, err := h.svc.Get(ctx, session.UserID)
	if err != nil {
		return nil, err
	}

	return gen.GetSettings200JSONResponse{PrimaryCurrency: s.PrimaryCurrency, TimeZone: s.TimeZone}, nil
}

func (h Handler) UpdateSettings(ctx context.Context, req gen.UpdateSettingsRequestObject) (gen.UpdateSettingsResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	s, err := h.svc.Update(ctx, session.UserID, Change{PrimaryCurrency: req.Body.PrimaryCurrency, TimeZone: req.Body.TimeZone})

	if rule, ok := errors.AsType[RuleError](err); ok {
		return gen.UpdateSettings422ApplicationProblemPlusJSONResponse{
			UnprocessableContentApplicationProblemPlusJSONResponse: gen.UnprocessableContentApplicationProblemPlusJSONResponse(
				problem.New(http.StatusUnprocessableEntity, rule.Error()),
			),
		}, nil
	}

	if err != nil {
		return nil, err
	}

	return gen.UpdateSettings200JSONResponse{PrimaryCurrency: s.PrimaryCurrency, TimeZone: s.TimeZone}, nil
}
