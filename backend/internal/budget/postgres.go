package budget

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/DujinA/spendulum/backend/internal/platform/db/gen"
)

const foreignKeyViolation = "23503"

type Postgres struct {
	q *gen.Queries
}

func NewPostgres(q *gen.Queries) *Postgres {
	return &Postgres{q: q}
}

func (p *Postgres) Versions(ctx context.Context, userID, categoryID uuid.UUID) ([]Version, error) {
	rows, err := p.q.BudgetTargetVersions(ctx, gen.BudgetTargetVersionsParams{UserID: userID, CategoryID: categoryID})

	switch {
	case err != nil:
		return nil, fmt.Errorf("budget: select versions: %w", err)
	case len(rows) == 0:
		return nil, ErrCategoryNotFound
	}

	out := make([]Version, 0, len(rows))

	for _, r := range rows {
		// A category without versions is one row of nulls.
		if r.StartMonth == nil {
			continue
		}

		v := Version{StartMonth: *r.StartMonth}
		if r.Amount != nil && r.Currency != nil {
			v.Target = &Target{Amount: *r.Amount, Currency: *r.Currency}
		}

		out = append(out, v)
	}

	return out, nil
}

func (p *Postgres) TargetsInMonth(ctx context.Context, userID uuid.UUID, month time.Time) (map[uuid.UUID]Target, error) {
	rows, err := p.q.BudgetTargetsInMonth(ctx, gen.BudgetTargetsInMonthParams{UserID: userID, Month: month})
	if err != nil {
		return nil, fmt.Errorf("budget: select targets in a month: %w", err)
	}

	out := make(map[uuid.UUID]Target, len(rows))
	for _, r := range rows {
		out[r.CategoryID] = Target{Amount: r.Amount, Currency: r.Currency}
	}

	return out, nil
}

func (p *Postgres) Save(ctx context.Context, userID, categoryID uuid.UUID, v Version) error {
	params := gen.SaveBudgetTargetVersionParams{UserID: userID, CategoryID: categoryID, StartMonth: v.StartMonth}
	if v.Target != nil {
		params.Amount, params.Currency = &v.Target.Amount, &v.Target.Currency
	}

	err := p.q.SaveBudgetTargetVersion(ctx, params)

	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == foreignKeyViolation {
		return ErrCategoryNotFound
	}

	if err != nil {
		return fmt.Errorf("budget: save version: %w", err)
	}

	return nil
}

func (p *Postgres) DeleteAfter(ctx context.Context, userID, categoryID uuid.UUID, month time.Time) error {
	err := p.q.DeleteBudgetTargetVersionsAfter(ctx, gen.DeleteBudgetTargetVersionsAfterParams{UserID: userID, CategoryID: categoryID, Month: month})
	if err != nil {
		return fmt.Errorf("budget: delete later versions: %w", err)
	}

	return nil
}
