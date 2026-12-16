package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/auth"
	"github.com/DujinA/spendulum/backend/internal/budget"
	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/entry"
	"github.com/DujinA/spendulum/backend/internal/fx"
	"github.com/DujinA/spendulum/backend/internal/httpapi"
	"github.com/DujinA/spendulum/backend/internal/platform/config"
	"github.com/DujinA/spendulum/backend/internal/platform/db"
	"github.com/DujinA/spendulum/backend/internal/report"
	"github.com/DujinA/spendulum/backend/internal/settings"
	"github.com/DujinA/spendulum/backend/internal/vendors"
	"github.com/DujinA/spendulum/backend/internal/webui"
)

func newAuthService(d *db.DB) *auth.Service {
	q := d.Queries()

	return auth.NewService(auth.Deps{
		Repo:    auth.NewPostgres(q),
		Tx:      d,
		Hasher:  auth.NewHasher(),
		Limiter: auth.NewLimiter(),
		Defaults: []auth.AccountDefaults{
			settings.NewService(settings.Deps{Repo: settings.NewPostgres(q)}),
			newCategoryService(d, newBudgetService(d)),
		},
	})
}

func newCategoryService(d *db.DB, targets *budget.Service) *category.Service {
	repo := category.NewPostgres(d.Queries())

	return category.NewService(category.Deps{Repo: repo, Keys: repo, Tx: d, Targets: targets})
}

func newBudgetService(d *db.DB) *budget.Service {
	q := d.Queries()

	return budget.NewService(budget.Deps{
		Repo:       budget.NewPostgres(q),
		Tx:         d,
		Settings:   settings.NewService(settings.Deps{Repo: settings.NewPostgres(q)}),
		Currencies: fx.NewService(fx.Deps{Repo: fx.NewPostgres(q)}),
	})
}

func newAPIDeps(d *db.DB, cfg config.Config, logger *slog.Logger) httpapi.Deps {
	q := d.Queries()
	fxSvc := fx.NewService(fx.Deps{Repo: fx.NewPostgres(q)})
	settingsSvc := settings.NewService(settings.Deps{Repo: settings.NewPostgres(q), Currencies: fxSvc})
	budgetSvc := newBudgetService(d)

	var entrySvc *entry.Service

	vendorSvc := vendors.NewService(vendors.Deps{
		Repo: vendors.NewPostgres(q), Tx: d,
		MoveEntries: func(ctx context.Context, userID, from, to uuid.UUID) error {
			return entrySvc.ReplaceVendor(ctx, userID, from, to)
		},
	})
	entryRepo := entry.NewPostgres(q)
	entrySvc = entry.NewService(entry.Deps{Repo: entryRepo, Keys: entryRepo, Vendors: vendorSvc, Tx: d, Settings: settingsSvc, Rates: fxSvc})
	categorySvc := newCategoryService(d, budgetSvc)
	reportSvc := report.NewService(report.Deps{Entries: entrySvc, Categories: categorySvc, Settings: settingsSvc})

	return httpapi.Deps{
		DB:         d,
		WebUI:      webui.Handler(webui.FS()),
		Logger:     logger,
		Auth:       auth.NewHandler(newAuthService(d), logger, cfg.CookieSecure, cfg.TrustedProxies),
		Settings:   settings.NewHandler(settingsSvc),
		Categories: category.NewHandler(categorySvc),
		Targets:    budget.NewHandler(budgetSvc),
		Vendors:    vendors.NewHandler(vendorSvc),
		Entries:    entry.NewHandler(entrySvc, logger),
		Currencies: fx.NewHandler(fxSvc),
		Reports:    report.NewHandler(reportSvc),
	}
}

func newRateScheduler(d *db.DB, providerURL string, logger *slog.Logger) (*fx.Scheduler, error) {
	q := d.Queries()
	svc := fx.NewService(fx.Deps{
		Provider: fx.NewFrankfurter(providerURL, &http.Client{Timeout: time.Minute}),
		Repo:     fx.NewPostgres(q),
		Entries:  entry.NewService(entry.Deps{Repo: entry.NewPostgres(q)}),
	})

	return fx.NewScheduler(svc, logger) //nolint:wrapcheck // the error names the fx package
}
