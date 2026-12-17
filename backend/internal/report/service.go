package report

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/settings"
)

type Entries interface {
	FirstEntryDate(ctx context.Context, userID uuid.UUID) (time.Time, bool, error)
	ConvertedDays(ctx context.Context, userID uuid.UUID, from, to time.Time, display string) ([]entry.ConvertedDay, error)
}

type Categories interface {
	All(ctx context.Context, userID uuid.UUID) ([]category.Category, error)
}

type Settings interface {
	Get(ctx context.Context, userID uuid.UUID) (settings.Settings, error)
}

type Deps struct {
	Entries    Entries
	Categories Categories
	Settings   Settings
	Now        func() time.Time
}

type Service struct {
	d Deps
}

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}

	return &Service{d: d}
}

// Dashboard is in the display currency, or in the primary currency when it is empty.
func (s *Service) Dashboard(ctx context.Context, userID uuid.UUID, p Period, display string) (Dashboard, error) {
	st, err := s.d.Settings.Get(ctx, userID)
	if err != nil {
		return Dashboard{}, fmt.Errorf("report: read settings: %w", err)
	}

	today, err := s.today(st.TimeZone)
	if err != nil {
		return Dashboard{}, err
	}

	first, ok, err := s.d.Entries.FirstEntryDate(ctx, userID)
	if err != nil {
		return Dashboard{}, fmt.Errorf("report: first entry date: %w", err)
	}

	if !ok {
		first = today
	}

	p = p.resolve(first, today)
	display = cmp.Or(display, st.PrimaryCurrency)

	days, err := s.d.Entries.ConvertedDays(ctx, userID, p.From, p.To, display)
	if err != nil {
		return Dashboard{}, fmt.Errorf("report: entries: %w", err)
	}

	// Read after the entries, so every category they use is there.
	categories, err := s.d.Categories.All(ctx, userID)
	if err != nil {
		return Dashboard{}, fmt.Errorf("report: categories: %w", err)
	}

	d := newDashboard(p, first, today, categories, days)
	d.Currency = display

	return d, nil
}

// today is the calendar day in the user's time zone, as entry dates are stored: midnight UTC.
func (s *Service) today(zone string) (time.Time, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, fmt.Errorf("report: time zone: %w", err)
	}

	y, m, d := s.d.Now().In(loc).Date()

	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), nil
}
