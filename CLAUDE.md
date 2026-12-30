# CLAUDE.md — Kept

Kept is a self-hosted personal finance app: accounts and their transactions, bills matched to
payments, tax payments reconciled against what the tax office counted, and balance history.
Paperless-ngx is an optional integration, never a requirement.

## This repository is public

- **Never commit real financial data.** No real account numbers, IBANs, card numbers, statement
  exports, amounts from real documents, names of the maintainer's banks, employers, addresses or
  people. Test fixtures are synthetic and live in `src/lib/testing/fixtures/`; use documented
  example IBANs only.
- **Code is format-based, not institution-based.** Importers are named after file formats
  (`camt053`, `csv`), never after a bank. Institution-specific CSV column mappings are user
  configuration stored in the database, not code.
- The `leak-guard` hook blocks locally configured private terms (`.private-terms`, gitignored).
  If it fires, remove the data — never weaken the hook or add the term to a tracked file.
- Commit messages and PR texts follow the same rules. Never mention AI tools in them.

## Commands

```bash
bun run build:spa        # the web app for the Go server (10 s); then in server/: go run ./cmd/kept
cd server && go test ./...   # the server's tests; one package: go test ./internal/<package>
bun run verify           # format:check + lint + check + test of src/ — run before every commit that touches it
bun dev                  # the web app on the old server: fine for pages whose data did not change since 0.10.0
bun run format           # prettier --write
bun run lint:fix         # eslint --fix
bun run check            # svelte-kit sync + svelte-check
bun run test             # vitest (unit, SQLite)
bun run test:coverage
bun run test:pg          # the suite on PostgreSQL (needs KEPT_TEST_DATABASE_URL; CI runs it too)
bun run build && bun run start
bun run db:generate      # after editing src/lib/server/db/schema.ts: writes drizzle/sqlite and drizzle/postgres
bun run server:schema    # right after it: copies the migrations and the table descriptions to server/
bun run leak-guard --all # scan the whole tree for private terms
bun run security         # semgrep, bun audit, trivy
```

Bun only — never npm, pnpm or yarn. Hooks run via prek: `prek install` once per clone.

## Stack

Server: Go, one binary, on SQLite (the default) or PostgreSQL 17+, files on disk or in S3.
Web app: SvelteKit 3 as a single-page app · Svelte 5 runes · TypeScript strict · Tailwind CSS v4 ·
shadcn-svelte (`$lib/components/ui/`, add with `bunx shadcn-svelte@latest add <name>`) · `@lucide/svelte` · Vitest.
Schema and migrations: Drizzle.

## Architecture

```
server/                          the server (Go): everything the server does; see server/CLAUDE.md
src/routes/                      the web pages (`+page.svelte`), with the type of their data in `+page.ts`
src/lib/components/              Svelte components
src/lib/page-data.ts             pageLoad<T>(): how a page gets its data from the Go server
src/lib/money.ts                 minor-unit money type + parsing/formatting (the only way to handle amounts in the web app)
src/lib/{iban,references}.ts     client-safe helpers for IBANs, QRR/SCOR references
src/lib/server/db/schema.ts      the database schema (Drizzle, written with db/columns.ts); every table has created_at/updated_at
drizzle/{sqlite,postgres}/       generated migrations, one folder per dialect (never edit by hand, except for data fix-ups)
src/lib/testing/fixtures/        synthetic sample files for the tests of server/, src/ and mobile/, and what the apps rely on
scripts/build-spa.ts             builds the web app into the Go server
mobile/                          Android and iOS apps (Kotlin Multiplatform); see mobile/CLAUDE.md
src/lib/server/, +page.server.ts, +layout.server.ts, +server.ts, hooks.server.ts    the old server, see below
```

## Server changes are made in Go only

The old server in `src/` is what release 0.10.0 had, and it stays that way: **no feature, fix or test is added to it.**
Its last image, `0.10.0-bun`, is the way back from the Go server; later releases publish none. Only dependency updates touch it.

- **A page whose data or actions change in Go** gets a `+page.ts` next to its `+page.svelte`, which declares the type of
  the data (`pageLoad<T>()` in `src/lib/page-data.ts`; the types go into a `types.ts` beside it). Its `+page.server.ts` stays
  untouched. A new page has no `+page.server.ts`. `docker.yml` builds the web app against the pages of the Go server.
- **The schema is shared.** Edit `schema.ts`, then `bun run db:generate && bun run server:schema`, and commit all of it. The
  image `0.10.0-bun` runs on the same database: a new column is nullable or has a default, and nothing is renamed or dropped.
- **Checks**: `go-server.yml` runs the tests of `server/`, on SQLite and PostgreSQL. They replay what 0.10.0 answered
  from a recording that never changes; `server/CLAUDE.md` says what to do when an answer changes on purpose.

## Invariants

- **Money is integer minor units plus an ISO 4217 currency code**: `int64` in Go, `Minor` in the web app. Never floats,
  never `Number(amountString)`. In the web app parse with `parseAmount`, format with `formatAmount`.
- **Booking/value dates are `YYYY-MM-DD` strings**; instants are epoch milliseconds.
- **Importers are pure**: file contents and options in, normalized statements out. Each transaction carries a stable
  external id (bank reference, or a hash of the raw row when the file has none), so re-importing overlapping files
  never duplicates transactions.
- **Every query is scoped to the current user.** No endpoint returns another user's data.
- **External input is checked at the boundary** (forms, API bodies, imported files, integration payloads).
- **Every create, update and delete of user data records its change in the same transaction** (`audit.Record`), so the
  audit log commits or rolls back with it. A new action also gets its label in `$lib/changes`, and a way to undo it
  when there is one. Sign-ins, keys and accounts go through `auth.LogEvent`, never with a secret in a snapshot.
- **Token surfaces filter by the grant.** `/api/external/v1` and `/api/mcp` show and change only what the credential's
  grant allows (`server/internal/visibility`); a new MCP tool declares its scopes and is probed with restricted grants
  in `internal/mcp/restrictions_test.go`.
- **Paperless is an adapter.** Nothing outside `server/internal/paperless` and its pages knows about it; a bill may
  reference a Paperless document id, but works without one.
- **No network or file access inside a transaction**: the whole database waits behind it on SQLite.
- **User files go only through the store** (`server/internal/storage`), so disk and S3 both keep working.
- **Everything runs on SQLite and PostgreSQL**, and every list a user sees has a total `ORDER BY`.
- **Page data and action fields are an API.** The mobile apps reach the pages that have an `App` name in the Go server
  through `/api/app/v1/pages/` (`docs/app-api.md`), and released apps depend on the JSON of the data and on the field names
  of the actions. Change them additively only (add fields, never remove, rename or retype one, or make one nullable or
  optional; a new form field is optional and keeps the stored value when it is not sent). `server/internal/compat`
  enforces it: it compares every page with `src/lib/testing/fixtures/app-contract/` and replays what every released app
  sends (`app-compat/README.md`). Fix the server, not the recorded request.
- **No swallowed errors.** No empty `catch`, no error that is only dropped: log it and give a user-visible outcome.
- Never log transaction descriptions, counterparties, IBANs or amounts, nor the text of a database error: it carries
  bound values (password hashes, TOTP secrets).

## Svelte 5

Runes only: `$state`, `$derived`, `$effect`, `$props`, `{@render children()}`. No `export let`,
no `$:`, no `<slot />`, no stores for component state. Use Tailwind classes and `cn()` from
`$lib/utils`; no component CSS files.

## Testing

- Unit tests sit next to the code (`foo.go` → `foo_test.go`, `foo.ts` → `foo.test.ts`).
- Importers and matching are tested against synthetic fixtures covering edge cases: overlapping
  files, missing references, foreign currencies, reversals, negative amounts.
- Bug fixes start with a failing test.

## Subagents (`.claude/agents/`)

| Agent        | Scope                                                                              |
| ------------ | ---------------------------------------------------------------------------------- |
| `backend`    | the Go server in `server/`, and the schema with its migrations                     |
| `importer`   | file-format parsers + their synthetic fixtures and tests                           |
| `frontend`   | Svelte pages and components, forms, tables, charts                                 |
| `reviewer`   | read-only review of a change against these invariants and the privacy rules        |
| `researcher` | read-only research on external systems, standards and APIs; returns a cited report |

Split a feature by layer: backend first (with tests), then frontend, then `reviewer`.

## Git

Conventional commits (`feat:`, `fix:`, `refactor:`, `chore:`, `docs:`, `test:`, `ci:`).
Before committing run `bun run verify` for `src/`, `go vet ./... && gofmt -l . && go test ./...` for `server/`. Never commit `.private-terms`, `.env` or anything in `data/`.
