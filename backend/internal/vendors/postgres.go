package vendors

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/platform/db/gen"
)

const (
	uniqueViolation     = "23505"
	foreignKeyViolation = "23503"
	keyConstraint       = "vendors_user_id_key_key"
)

type Postgres struct {
	q *gen.Queries
}

func NewPostgres(q *gen.Queries) *Postgres {
	return &Postgres{q: q}
}

func (p *Postgres) Use(ctx context.Context, userID uuid.UUID, v Vendor) (uuid.UUID, error) {
	id, err := p.q.UseVendor(ctx, gen.UseVendorParams{ID: v.ID, UserID: userID, Name: v.Name, Key: v.Key})
	if err != nil {
		return uuid.Nil, fmt.Errorf("vendors: upsert: %w", err)
	}

	return id, nil
}

func (p *Postgres) Get(ctx context.Context, userID, id uuid.UUID) (Vendor, error) {
	r, err := p.q.Vendor(ctx, gen.VendorParams{UserID: userID, ID: id})

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Vendor{}, ErrNotFound
	case err != nil:
		return Vendor{}, fmt.Errorf("vendors: select one: %w", err)
	}

	return Vendor{ID: r.ID, Name: r.Name, Key: r.Key, Archived: r.Archived, UseCount: int(r.UseCount)}, nil
}

func (p *Postgres) ByKey(ctx context.Context, userID uuid.UUID, key string) (Vendor, error) {
	r, err := p.q.VendorByKey(ctx, gen.VendorByKeyParams{UserID: userID, Key: key})

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Vendor{}, ErrNotFound
	case err != nil:
		return Vendor{}, fmt.Errorf("vendors: select by key: %w", err)
	}

	return Vendor{ID: r.ID, Name: r.Name, Key: r.Key, Archived: r.Archived, UseCount: int(r.UseCount)}, nil
}

func (p *Postgres) Update(ctx context.Context, userID uuid.UUID, v Vendor) error {
	n, err := p.q.UpdateVendor(ctx, gen.UpdateVendorParams{UserID: userID, ID: v.ID, Name: v.Name, Key: v.Key, Archived: v.Archived})

	switch {
	case isKeyTaken(err):
		return errNameTaken
	case err != nil:
		return fmt.Errorf("vendors: update: %w", err)
	case n == 0:
		return ErrNotFound
	}

	return nil
}

func (p *Postgres) MoveEntries(ctx context.Context, userID, from, to uuid.UUID) error {
	if err := p.q.MoveVendorEntries(ctx, gen.MoveVendorEntriesParams{UserID: userID, FromID: from, ToID: to}); err != nil {
		return fmt.Errorf("vendors: move entries: %w", err)
	}

	return nil
}

// Every entry row, a deleted entry's too, holds a foreign key to its vendor, so a vendor with entries cannot go.
func (p *Postgres) Delete(ctx context.Context, userID, id uuid.UUID) error {
	n, err := p.q.DeleteVendor(ctx, gen.DeleteVendorParams{UserID: userID, ID: id})

	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == foreignKeyViolation {
		return ErrInUse
	}

	switch {
	case err != nil:
		return fmt.Errorf("vendors: delete: %w", err)
	case n == 0:
		return ErrNotFound
	}

	return nil
}

func (p *Postgres) List(ctx context.Context, userID uuid.UUID, kind category.Kind) ([]Vendor, error) {
	rows, err := p.q.Vendors(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("vendors: select: %w", err)
	}

	uses, err := p.q.VendorUses(ctx, gen.VendorUsesParams{UserID: userID, Kind: string(kind)})
	if err != nil {
		return nil, fmt.Errorf("vendors: select uses: %w", err)
	}

	byVendor := make(map[uuid.UUID]gen.VendorUsesRow, len(uses))
	for _, u := range uses {
		byVendor[u.VendorID] = u
	}

	out := make([]Vendor, len(rows))
	for i, r := range rows {
		out[i] = Vendor{ID: r.ID, Name: r.Name, Key: r.Key, Archived: r.Archived}

		if u, ok := byVendor[r.ID]; ok {
			out[i].UseCount = int(u.UseCount)
			out[i].Latest = &LatestUse{CategoryID: u.CategoryID, CategoryName: u.CategoryName, Currency: u.Currency}
		}
	}

	return out, nil
}

func isKeyTaken(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)

	return ok && pgErr.Code == uniqueViolation && pgErr.ConstraintName == keyConstraint
}
