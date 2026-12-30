# server/: the Go server

What Kept's server does, as one binary without a runtime. It is the server of the released image and the only place
where the server changes. It began as a copy of the TypeScript server in `../src`, which stays as release 0.10.0 had it
and whose last image `0.10.0-bun` is the way back: **never add anything to that one.** Both run on the same database
(SQLite or PostgreSQL), so migrations only add to it: a new column is nullable or has a default.

## Commands (in `server/`)

```bash
go vet ./... && gofmt -l .           # both must print nothing
go test ./...                        # everything on SQLite (3 minutes)
go test ./internal/<package>         # unit tests and the replay of the recorded calls
KEPT_PARITY_CASE=<id> go test ./internal/<package>   # one recorded call, with its arguments and outcome
KEPT_PARITY_POSTGRES="$(devdb kept_go)" go test ./internal/<package>   # the same on PostgreSQL
go run ./cmd/kept                    # the server; `bun run build:spa` in the root builds its web app first (10 s)
UPDATE_ROUTES=1 go test ./cmd/kept   # after adding a page or endpoint: writes routes.json, which the web build reads
bun run server:schema                # in the root, after `bun run db:generate`: copies the schema and the migrations
bun parity/peek.ts "<name>" [n]      # print recorded calls ("ledger/accounts.createAccount", "page:(app)/bills?/create")
```

## A change, from start to end

1. **Schema**, if it changes: `../src/lib/server/db/schema.ts`, then `bun run db:generate && bun run server:schema`.
2. **Server**, with Go tests next to the code. A bug fix starts with a failing test.
3. **Page**: when the data or the actions of a page change, give it a `+page.ts` that declares them (below). Its
   `+page.server.ts` belongs to the old server and stays untouched; a new page has none.
4. **Apps**: a page with an `App` name is a contract with released apps, see "The apps".

```ts
// src/routes/(app)/bills/+page.ts, with the types in types.ts beside it
import { pageLoad } from "$lib/page-data";
import type { BillsData } from "./types";

export const load = pageLoad<BillsData>({ search: true }); // search: the page reads the query string
```

`PageProps` in `+page.svelte` then has that type. Keep `search` as the page needs it: with `true` the data is loaded again
when the query string changes. The page cannot import anything of `$lib/server`, except types.

## The recording: what 0.10.0 answered

`parity/recording.db.gz` holds 17,000 calls of the TypeScript test suite as of 0.10.0, to the functions of `$lib/server/**`,
to page loads, actions and endpoints: arguments, clock, environment, database and files before, the outcome, database and
files after. `internal/parity` replays them, so they are the regression tests of everything the server did then. **The
recording never changes and there is no way to add to it**: what is new gets Go tests. In a package's `parity_test.go`:

```go
parity.Run(t, parity.Funcs{"ledger/accounts.createAccount": CreateAccount, …}, parity.Skip{…})
parity.RunRoutes(t, nil, "(app)/settings/categories*")        // pages, actions, endpoints by route
parity.RunRoutes(t, nil, "http:* /api/external/v1/*")          // whole requests through the server
```

A Go function takes `ctx` first and then the recorded arguments in order. When its signature changes, wrap it in a closure
in the test; do not bend the Go API to the harness.

**When a replay fails**, the change broke something that worked, unless it was meant to. Then say so in one of these:

| What changed on purpose                             | What to do                                                                                                     |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| A new column or table                               | Nothing: the recording does not know it, so it is not compared                                                 |
| A new field in an answer, or another value in one   | A line in `changedFields` in `internal/parity/since.go`, as narrow as possible                                 |
| A row that was not written before (a new audit row) | A line in `newRows` in the same file                                                                           |
| Other behaviour, or a function that is gone         | The recorded test or function in the package's `parity.Skip`, with the reason: what it does now and since when |

Each of these is compared by nothing from then on, so **it needs a Go test of its own**. Never use them because a case is
hard to match.

## The apps

Released apps read the data of the pages with an `App` name and send the fields of their actions (`../docs/app-api.md`).
`internal/compat` holds what they rely on, and all of it has to stay green:

- `TestContract` compares every page's data with `../src/lib/testing/fixtures/app-contract/`: nothing may disappear, change
  its type or become null. After adding a field, `UPDATE_APP_CONTRACT=1 go test ./internal/compat -run TestContract`
  writes it to the fixtures.
- `TestReleasedRequests` replays what each released app sends (`../src/lib/testing/fixtures/app-compat/`, README there).
- `TestReleased` fails when the version in `../package.json` is raised, until
  `RECORD_APP_RELEASE=1 go test ./internal/compat -run TestReleased` wrote down what the new release promises.

## Where to look first

`internal/ledger/categories.go`, `rules.go`, `internal/pages/settings/` and their tests are the pattern.

## Building blocks (read the package comments and signatures before writing your own)

| Package                                           | For                                                                                                                                                                                                                       |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `db`                                              | `All/First/Value/Exec` with plain SQL and `?`, `Insert/InsertRow/InsertOn/InsertAll/Update/UpdateRows/Delete` with `db.Values`, `Tx/TxLock/TxValue`, `ReadSnapshotValue`, `AfterCommit`, `Cols[T](alias)`, `LikeContains` |
| `model`                                           | one struct per table (generated)                                                                                                                                                                                          |
| `errs`                                            | `errs.NotFound("Bill")`, `errs.New/ForField(code, message, field)`; `errs.Describe(err)` for logs                                                                                                                         |
| `form`                                            | checks of forms and API bodies, with the messages people see; shared fields in `form/fields.go`                                                                                                                           |
| `jsonx`                                           | JSON as `JSON.stringify` writes it; `jsonx.Object` / `jsonx.Map[V]` keep insertion order; `jsonx.Set`                                                                                                                     |
| `js`                                              | string length, slicing, trimming, case, `localeCompare`, rounding as JavaScript does them                                                                                                                                 |
| `money`, `quantity`, `iban`, `reference`, `dates` | amounts (minor units), 1e-8 decimals, IBANs, QRR/SCOR, calendar arithmetic                                                                                                                                                |
| `clock`                                           | the only source of the time (`clock.Now()`, `clock.Today()`)                                                                                                                                                              |
| `audit`                                           | the audit log: `audit.Record`, `audit.RecordUpdate`, `audit.Pick`, `audit.Object`, summaries                                                                                                                              |
| `locks`                                           | names of the per-user locks, row locks of transactions                                                                                                                                                                    |
| `visibility`                                      | what an API token may see                                                                                                                                                                                                 |
| `storage`                                         | user files (`storage.Get(ctx)`), on disk or in S3                                                                                                                                                                         |
| `crypto`                                          | `Encrypt/Decrypt` of stored secrets, random tokens, SHA-256                                                                                                                                                               |
| `bg`, `jobs`                                      | detached work (`bg.Go`), tickers and "only one process runs this" (`jobs.RunExclusive`)                                                                                                                                   |
| `events`                                          | what the core tells integrations (`BillChanged`)                                                                                                                                                                          |
| `web`                                             | `RegisterPage/RegisterEndpoint` in `init()`, `Event`, `FormAction`, `Fail`, `Redirect`, `Error`, `JSON`                                                                                                                   |

## Rules

- **Money is `int64` minor units plus a currency code**, quantities `int64` scaled by 1e8. Never floats.
- Every query is scoped to the user. Plain SQL that runs on SQLite and PostgreSQL alike: no `::`, `ifnull`,
  `strftime`, `group_concat`, `rowid`, no `ILIKE`; text search is `db.LikeContains`. Every list a user sees has
  a total `ORDER BY`. Text sorts differently in the two databases: sort names in Go (`js.Compare`).
- The transaction travels in `ctx`: inside `db.Tx(ctx, func(ctx) …)` use the inner `ctx` for everything. Nested
  calls are savepoints. No network or file access inside: do it before, or in `db.AfterCommit`. A transaction
  takes one lock key and no other; the same key again in a nested call is fine.
- `json` names are the wire format, `db` names the columns. `*T` is "can be null". A field that can be missing
  is `omitempty` on a pointer, slice or map: it is omitted only when nil. A nil slice is written as `[]`.
  `db.Instant` is an ISO string in JSON; use `int64` for epoch milliseconds.
- Snapshots of the audit log hold plain values: `int64` epoch milliseconds, never an `Instant`.
- Every create, update and delete of user data records its change inside the transaction that writes it.
- Log with `log.Printf`, never a description, counterparty, IBAN, amount, token, secret or the text of a
  database error (`errs.Describe(err)` instead).
- Handle every error; return it or log it with a user-visible outcome.
- Comments explain **why**; no comments that repeat the code.
- Prefer less code: plain functions, small structs next to their use, no interfaces for a single
  implementation, no option structs for one option. Standard library first; a new dependency needs a reason.
- Tests next to the code, synthetic data only (this repository is public; see `../CLAUDE.md`).

## Packages

Imports go down this list only. Pages never import pages.

`clock errs jsonx js` → `db model money quantity iban reference dates form crypto qrcode storage` → `bg events audit locks
visibility jobs safenet` → `auth web` → `investments` `pillarvalue` → `balances` → `pillar3a` `goals` → `transfers` → `manualmatch` →
`ledger` (accounts, transactions, institutions, categories, rules, payments) → `budgets` → `qrbill` `pdfread` `bills` → `receipts` →
`recurring` → `dashboard` → `forecast` `pension` `tax` `review` `search` `calendar` → `health` → `paymentfiles` → `importers` `imports` → `reports` `export` →
`revert` → `externalapi` `oauth` `mcp` `notifications` `paperless` `marketdata` `inbox` `backup` `reminders` → `pages/<area>` → `cmd/kept`
