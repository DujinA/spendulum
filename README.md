# Spendulum

A personal budget tracker. Each user records their own expenses and income, and Spendulum converts amounts between currencies at the exchange rate of each entry's own date. A single Go binary serves both the API and an installable web app (PWA), which works on desktop and on iPhone.

## What works today

- **Entries**: record, edit and delete an expense or an income, with undo after a delete. Entries can be searched and filtered, and the list shows the count and total of whatever matches.
- **Categories**: separate expense and income categories, each with an optional note. You can rename, archive or reorder them, and delete one that has no entries.
- **Budget targets**: a monthly amount on an expense or income category, in its own currency. A change or an end applies from a month you choose, and earlier months keep their target.
- **Vendors**: picked or created while you record an entry. You can rename, archive or delete them, or merge one vendor into another.
- **Currencies**: each entry keeps the currency it was typed in. Totals appear in your primary currency or in a display currency you switch to. Daily rates come from [Frankfurter](https://frankfurter.dev). If an amount had to use an earlier day's rate because its own date's rate isn't published yet, it is marked as provisional.
- **Accounts**: email and password sign-in. Sessions last 30 days, and repeated failed logins are rate-limited. There is no sign-up: the operator creates accounts from the command line.

Not built yet: the dashboard (currently a placeholder screen), progress against budget targets, reports and import. [`GLOSSARY.md`](GLOSSARY.md) defines every domain term, including these planned features.

## Stack

| Part | Tech |
|---|---|
| API | Go, an [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) strict server generated from [`api/openapi.yaml`](api/openapi.yaml), errors as RFC 9457 problem+json |
| Database | PostgreSQL 18, [sqlc](https://sqlc.dev) queries, [Goose](https://github.com/pressly/goose) migrations embedded in the binary |
| Web app | React 19, Vite, TanStack Router and Query, Tailwind, Radix, `vite-plugin-pwa`; types generated from the OpenAPI spec |
| Tests | `go test` with testcontainers, Vitest with MSW, Playwright on WebKit (iPhone 15) and Chromium |
| Deploy | Distroless image on GHCR, single-node k3s, Argo CD, CloudNativePG, Sealed Secrets |

## Getting started

You need Go, a C compiler (sqlc builds with cgo), Node 26, pnpm, [Task](https://taskfile.dev) and Docker.

```sh
task dev
```

This starts PostgreSQL in Docker Compose, applies the migrations, and runs the Go server on `:8080` together with the Vite dev server, which proxies `/api` to Go. Open the URL Vite prints.

Before you can log in, create an account. The command prompts twice for the password:

```sh
cd backend
SPENDULUM_DATABASE_URL='postgres://spendulum:spendulum@localhost:5432/spendulum?sslmode=disable' \
  go run ./cmd/spendulum user create --email you@example.test
```

## Commands

| Command | What it does |
|---|---|
| `task dev` | Database, migrations, Go server and Vite dev server |
| `task gen` | Regenerates the Go server stubs, sqlc code and TypeScript API types |
| `task lint` | Redocly, golangci-lint, govulncheck, eslint, `tsc` and the deploy manifests |
| `task test` | Go tests with the race detector (needs Docker) and Vitest |
| `task check` | `gen`, a check that generated code is committed, `lint` and `test`. Stage your changes first |
| `task e2e` | Builds the image and runs the Playwright smoke tests |
| `task migrations` | Migrations on an empty database, plus the forward-only checks against `master` |
| `task build` | Builds the image as `spendulum:dev` |

Run `task` with no arguments to list every task.

## The binary

```
spendulum serve                                 HTTP server (API, web app, /healthz, /readyz)
spendulum migrate                               apply pending migrations
spendulum user create --email <email>           create an account
spendulum user reset-password --user <email>    set a new password
```

All configuration comes from environment variables:

| Variable | Default | |
|---|---|---|
| `SPENDULUM_DATABASE_URL` | none (required) | `postgres://` URL |
| `SPENDULUM_HTTP_ADDR` | `:8080` | |
| `SPENDULUM_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `SPENDULUM_DB_TIMEOUT` | `5s` | |
| `SPENDULUM_MIGRATE_TIMEOUT` | `5m` | |
| `SPENDULUM_SHUTDOWN_TIMEOUT` | `20s` | |
| `SPENDULUM_COOKIE_SECURE` | `true` | Set to `false` only when serving plain HTTP on a host other than localhost |
| `SPENDULUM_TRUSTED_PROXIES` | none | CIDRs whose `X-Forwarded-For` header is trusted |
| `SPENDULUM_RATE_PROVIDER_URL` | `https://api.frankfurter.dev/v2` | Exchange rate provider |

## Layout

```
api/openapi.yaml     the API contract; change it first, then run task gen
backend/             Go module: cmd/spendulum, internal/<feature>, migrations, queries
web/                 the React PWA; tests sit beside the code
e2e/                 Playwright smoke tests and their compose file
deploy/              Kustomize base, prod overlay, Argo CD app-of-apps, manifest tests
docs/adr/            architecture decision records
docs/agents/         Go, web and testing conventions
```

## Deployment

Each push to `master` runs CI. When it passes and the push changes what the image ships, CI pushes the image to `ghcr.io/dujina/spendulum` and commits the new image digest to `deploy/overlays/prod` as a `deploy(prod): <sha>` commit. Argo CD then syncs that commit to a single-node k3s cluster. Migrations run as an Argo CD sync-hook Job, and they must be forward-only and additive so that the previous image keeps working. The ADRs in [`docs/adr/`](docs/adr/) explain each of these choices.

## Contributing

[`AGENTS.md`](AGENTS.md) holds the working rules, the Definition of Done and the PR format. Use the terms in [`GLOSSARY.md`](GLOSSARY.md) in code, UI copy and tests. Issues are tracked on GitHub.
