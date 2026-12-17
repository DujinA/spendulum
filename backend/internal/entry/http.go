package entry

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/DujinA/spendulum/backend/internal/auth"
	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/httpapi/gen"
	"github.com/DujinA/spendulum/backend/internal/httpapi/problem"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
)

type Handler struct {
	svc    *Service
	logger *slog.Logger
}

func NewHandler(svc *Service, logger *slog.Logger) Handler {
	return Handler{svc: svc, logger: logger}
}

func (h Handler) CreateEntry(ctx context.Context, req gen.CreateEntryRequestObject) (gen.CreateEntryResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	e, err := h.svc.Create(ctx, session.UserID, req.Params.IdempotencyKey, NewEntry{
		Kind:       category.Kind(req.Body.Kind),
		Amount:     req.Body.Amount,
		Currency:   valueOf(req.Body.Currency),
		CategoryID: req.Body.CategoryId,
		VendorName: valueOf(req.Body.VendorName),
		EntryDate:  req.Body.EntryDate.Time,
		Note:       valueOf(req.Body.Note),
	})

	if rule, ok := errors.AsType[RuleError](err); ok {
		h.logger.InfoContext(ctx, "entry refused", slog.String("user_id", session.UserID.String()), slog.String("reason", rule.Error()))

		return gen.CreateEntry422ApplicationProblemPlusJSONResponse{
			UnprocessableContentApplicationProblemPlusJSONResponse: gen.UnprocessableContentApplicationProblemPlusJSONResponse(
				problem.New(http.StatusUnprocessableEntity, rule.Error()),
			),
		}, nil
	}

	if err != nil {
		return nil, err
	}

	h.logger.InfoContext(ctx, "entry created", slog.String("user_id", session.UserID.String()), slog.String("entry_id", e.ID.String()))

	return gen.CreateEntry201JSONResponse(toJSON(e)), nil
}

func (h Handler) ListEntries(ctx context.Context, req gen.ListEntriesRequestObject) (gen.ListEntriesResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	limit := defaultPageSize
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}

	if limit < 1 || limit > maxPageSize {
		return listBadRequest("The limit must be between 1 and 100."), nil
	}

	var after *Cursor

	if req.Params.Cursor != nil {
		c, ok := decodeCursor(*req.Params.Cursor)
		if !ok {
			return listBadRequest("The cursor is not one this API gave out."), nil
		}

		after = &c
	}

	p := req.Params
	f := filterOf(gen.GetEntrySummaryParams{Q: p.Q, Kind: p.Kind, CategoryId: p.CategoryId, VendorId: p.VendorId, From: p.From, To: p.To, Refunds: p.Refunds})

	page, err := h.svc.List(ctx, session.UserID, f, valueOf(p.DisplayCurrency), after, limit)
	if rule, ok := errors.AsType[RuleError](err); ok {
		return listBadRequest(rule.Error()), nil
	}

	if err != nil {
		return nil, err
	}

	out := gen.ListEntries200JSONResponse{Entries: make([]gen.Entry, len(page.Entries))}
	for i, e := range page.Entries {
		out.Entries[i] = toJSON(e)
	}

	if page.Next != nil {
		next := encodeCursor(*page.Next)
		out.NextCursor = &next
	}

	return out, nil
}

func (h Handler) GetEntrySummary(ctx context.Context, req gen.GetEntrySummaryRequestObject) (gen.GetEntrySummaryResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	sum, err := h.svc.Summarize(ctx, session.UserID, filterOf(req.Params), valueOf(req.Params.DisplayCurrency))
	if rule, ok := errors.AsType[RuleError](err); ok {
		return gen.GetEntrySummary400ApplicationProblemPlusJSONResponse{
			BadRequestApplicationProblemPlusJSONResponse: gen.BadRequestApplicationProblemPlusJSONResponse(problem.New(http.StatusBadRequest, rule.Error())),
		}, nil
	}

	if err != nil {
		return nil, err
	}

	out := gen.GetEntrySummary200JSONResponse{Count: sum.Count, Totals: make([]gen.EntryTotal, len(sum.Totals))}
	for i, t := range sum.Totals {
		out.Totals[i] = gen.EntryTotal{Kind: gen.Kind(t.Kind), Currency: t.Currency, Amount: t.Amount}
	}

	if req.Params.DisplayCurrency != nil {
		totals := make([]gen.DisplayTotal, len(sum.DisplayTotals))
		for i, t := range sum.DisplayTotals {
			totals[i] = gen.DisplayTotal{
				Kind: gen.Kind(t.Kind), Amount: t.Amount, Currency: t.Currency, Provisional: t.Provisional, RateDate: jsonDate(t.RateDate),
			}
		}

		out.DisplayTotals = &totals
	}

	return out, nil
}

func (h Handler) ExportEntries(ctx context.Context, req gen.ExportEntriesRequestObject) (gen.ExportEntriesResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	file, err := h.svc.Export(ctx, session.UserID, filterOf(gen.GetEntrySummaryParams(req.Params)), valueOf(req.Params.DisplayCurrency))
	if rule, ok := errors.AsType[RuleError](err); ok {
		return gen.ExportEntries400ApplicationProblemPlusJSONResponse{
			BadRequestApplicationProblemPlusJSONResponse: gen.BadRequestApplicationProblemPlusJSONResponse(problem.New(http.StatusBadRequest, rule.Error())),
		}, nil
	}

	if err != nil {
		return nil, err
	}

	return gen.ExportEntries200TextcsvResponse{
		Body:          bytes.NewReader(file.Content),
		ContentLength: int64(len(file.Content)),
		Headers:       gen.ExportEntries200ResponseHeaders{ContentDisposition: `attachment; filename="` + file.Name + `"`},
	}, nil
}

func (h Handler) ListRecentCurrencies(ctx context.Context, _ gen.ListRecentCurrenciesRequestObject) (gen.ListRecentCurrenciesResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	codes, err := h.svc.RecentCurrencies(ctx, session.UserID)
	if err != nil {
		return nil, err
	}

	return gen.ListRecentCurrencies200JSONResponse(codes), nil
}

func filterOf(p gen.GetEntrySummaryParams) Filter {
	f := Filter{Text: valueOf(p.Q), RefundsOnly: p.Refunds != nil && *p.Refunds}

	if p.Kind != nil {
		f.Kind = category.Kind(*p.Kind)
	}

	if p.CategoryId != nil {
		f.CategoryIDs = *p.CategoryId
	}

	if p.VendorId != nil {
		f.VendorID = *p.VendorId
	}

	if p.From != nil {
		f.From = p.From.Time
	}

	if p.To != nil {
		f.To = p.To.Time
	}

	return f
}

func (h Handler) GetEntry(ctx context.Context, req gen.GetEntryRequestObject) (gen.GetEntryResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	e, err := h.svc.Get(ctx, session.UserID, req.Id)

	switch {
	case errors.Is(err, ErrNotFound):
		return gen.GetEntry404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	return gen.GetEntry200JSONResponse(toJSON(e)), nil
}

func (h Handler) UpdateEntry(ctx context.Context, req gen.UpdateEntryRequestObject) (gen.UpdateEntryResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	e, err := h.svc.Update(ctx, session.UserID, req.Id, Change{
		Amount:     req.Body.Amount,
		Currency:   valueOf(req.Body.Currency),
		CategoryID: req.Body.CategoryId,
		VendorName: valueOf(req.Body.VendorName),
		EntryDate:  req.Body.EntryDate.Time,
		Note:       valueOf(req.Body.Note),
	})

	if rule, ok := errors.AsType[RuleError](err); ok {
		h.logger.InfoContext(ctx, "entry edit refused", slog.String("user_id", session.UserID.String()), slog.String("reason", rule.Error()))

		return gen.UpdateEntry422ApplicationProblemPlusJSONResponse{
			UnprocessableContentApplicationProblemPlusJSONResponse: gen.UnprocessableContentApplicationProblemPlusJSONResponse(
				problem.New(http.StatusUnprocessableEntity, rule.Error()),
			),
		}, nil
	}

	switch {
	case errors.Is(err, ErrNotFound):
		return gen.UpdateEntry404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	h.logger.InfoContext(ctx, "entry updated", slog.String("user_id", session.UserID.String()), slog.String("entry_id", e.ID.String()))

	return gen.UpdateEntry200JSONResponse(toJSON(e)), nil
}

func (h Handler) DeleteEntry(ctx context.Context, req gen.DeleteEntryRequestObject) (gen.DeleteEntryResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	err := h.svc.Delete(ctx, session.UserID, req.Id)

	switch {
	case errors.Is(err, ErrNotFound):
		return gen.DeleteEntry404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	h.logger.InfoContext(ctx, "entry deleted", slog.String("user_id", session.UserID.String()), slog.String("entry_id", req.Id.String()))

	return gen.DeleteEntry204Response{}, nil
}

func (h Handler) RestoreEntry(ctx context.Context, req gen.RestoreEntryRequestObject) (gen.RestoreEntryResponseObject, error) {
	session, _ := auth.SessionFrom(ctx)

	e, err := h.svc.Restore(ctx, session.UserID, req.Id)

	switch {
	case errors.Is(err, ErrNotFound):
		return gen.RestoreEntry404ApplicationProblemPlusJSONResponse{NotFoundApplicationProblemPlusJSONResponse: notFound()}, nil
	case err != nil:
		return nil, err
	}

	h.logger.InfoContext(ctx, "entry restored", slog.String("user_id", session.UserID.String()), slog.String("entry_id", e.ID.String()))

	return gen.RestoreEntry200JSONResponse(toJSON(e)), nil
}

func notFound() gen.NotFoundApplicationProblemPlusJSONResponse {
	return gen.NotFoundApplicationProblemPlusJSONResponse(problem.New(http.StatusNotFound, ""))
}

func listBadRequest(detail string) gen.ListEntries400ApplicationProblemPlusJSONResponse {
	return gen.ListEntries400ApplicationProblemPlusJSONResponse{
		BadRequestApplicationProblemPlusJSONResponse: gen.BadRequestApplicationProblemPlusJSONResponse(problem.New(http.StatusBadRequest, detail)),
	}
}

func toJSON(e Entry) gen.Entry {
	out := gen.Entry{
		Id: e.ID, Kind: gen.Kind(e.Kind), Amount: e.Amount, Currency: e.Currency,
		CategoryId: e.CategoryID, CategoryName: e.CategoryName, EntryDate: openapi_types.Date{Time: e.EntryDate},
		Note: e.Note, CreatedAt: e.CreatedAt,
	}

	if e.VendorID != uuid.Nil {
		out.VendorId, out.VendorName = &e.VendorID, &e.VendorName
	}

	if c := e.Converted; c != nil {
		out.Converted = &gen.ConvertedAmount{Amount: c.Amount, Currency: c.Currency, Provisional: c.Provisional, RateDate: jsonDate(c.RateDate)}
	}

	return out
}

func jsonDate(d time.Time) *openapi_types.Date {
	if d.IsZero() {
		return nil
	}

	return &openapi_types.Date{Time: d}
}

func valueOf(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

func encodeCursor(c Cursor) string {
	raw := strings.Join([]string{c.EntryDate.Format(time.DateOnly), c.CreatedAt.UTC().Format(time.RFC3339Nano), c.ID.String()}, " ")

	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(s string) (Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, false
	}

	parts := strings.Split(string(raw), " ")
	if len(parts) != 3 {
		return Cursor{}, false
	}

	date, dateErr := time.Parse(time.DateOnly, parts[0])
	created, createdErr := time.Parse(time.RFC3339Nano, parts[1])
	id, idErr := uuid.Parse(parts[2])

	if dateErr != nil || createdErr != nil || idErr != nil {
		return Cursor{}, false
	}

	return Cursor{EntryDate: date, CreatedAt: created, ID: id}, true
}
