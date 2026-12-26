# server/: the Go server

The same server as `../src/lib/server` + `../src/routes/**/+*.ts`, as one binary without a runtime.
It is the server of the released image; the TypeScript server is published as `<version>-bun`, the way back.
**The TypeScript code is the specification**: same routes, same answers, same texts, same rows, same files, same
environment variables. An existing database (SQLite or PostgreSQL) must work with either server at any time, so the
Go server never changes the schema on its own: migrations are copies of `../drizzle` (a test compares them).

A feature starts in `../src` with its tests and is then ported here. `.github/workflows/go-server.yml` finds what is
missing: recorded calls that are answered differently or not replayed, a page, action or endpoint without a
counterpart (`cmd/kept/routes_test.go`), a schema that is not copied. A release waits for it.

## Commands (in `server/`)

```bash
go vet ./... && gofmt -l .           # both must print nothing
go test ./internal/<package>         # unit tests and the replay of the recorded calls
KEPT_PARITY_CASE=<id> go test ./internal/<package>   # one recorded call, with its arguments and outcome
KEPT_PARITY_POSTGRES="$(devdb kept_go)" go test ./internal/<package>   # the same on PostgreSQL
go run ./cmd/kept                    # the server
bun run server:schema                # in the root: copies the schema, the migrations and the list of routes
parity/record.sh corpus.db           # records the calls the tests replay (about 6 minutes)
bun parity/peek.ts "<name>" [n]      # print recorded calls ("ledger/accounts.createAccount", "page:(app)/bills?/create")
```

## Parity: how a port is proved

`parity/` records every call the TypeScript test suite makes to an exported function of `$lib/server/**`
(and the shared `$lib/*.ts` helpers), to a page load, an action or an endpoint: arguments, clock,
environment, database and files before, the outcome, database and files after. `internal/parity` replays
them against the Go code. In a package's `parity_test.go`:

```go
parity.Run(t, parity.Funcs{"ledger/accounts.createAccount": CreateAccount, …}, parity.Skip{…})
parity.RunRoutes(t, nil, "(app)/settings/categories*")        // pages, actions, endpoints by route
parity.RunRoutes(t, nil, "http:* /api/external/v1/*")          // whole requests through the server
```

- A recorded name is `<module below src/lib/server>.<function>` or `lib/<module>.<function>`.
- Every recorded function of a module you port is either in `Funcs` or in `Skip` with the reason. The test
  log lists what is missing ("recorded but not replayed").
- **Never skip a case because it is hard to match.** Valid reasons: the function has no counterpart (a
  brand constructor, a reset helper of the TypeScript tests), the test spies on or stubs something inside the
  TypeScript process (a fake `fetch`, a mocked module, a forced failure), or a race the recorder produced.
- A Go function takes `ctx` first and then the recorded arguments in order. When the signatures differ, wrap
  it in a closure in the test; do not bend the Go API to the harness.
- When a replay fails, the Go code is wrong until shown otherwise: read the TypeScript code and its test.
- Things without recorded calls (failures of outside services, HTTP clients, races) get a normal Go test.

Look at `internal/ledger/categories.go`, `rules.go`, `internal/pages/settings/` and their tests first: they are the pattern.

## Building blocks (read the package comments and signatures before writing your own)

| Package                                           | For                                                                                                                                                                                                                       |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `db`                                              | `All/First/Value/Exec` with plain SQL and `?`, `Insert/InsertRow/InsertOn/InsertAll/Update/UpdateRows/Delete` with `db.Values`, `Tx/TxLock/TxValue`, `ReadSnapshotValue`, `AfterCommit`, `Cols[T](alias)`, `LikeContains` |
| `model`                                           | one struct per table (generated)                                                                                                                                                                                          |
| `errs`                                            | `errs.NotFound("Bill")`, `errs.New/ForField(code, message, field)`; `errs.Describe(err)` for logs                                                                                                                         |
| `form`                                            | what Zod did: same checks, same order, same messages; shared fields in `form/fields.go`                                                                                                                                   |
| `jsonx`                                           | JSON as `JSON.stringify` writes it; `jsonx.Object` / `jsonx.Map[V]` keep insertion order; `jsonx.Set`                                                                                                                     |
| `js`                                              | string length, slicing, trimming, case, `localeCompare`, rounding as JavaScript does them                                                                                                                                 |
| `money`, `quantity`, `iban`, `reference`, `dates` | amounts (minor units), 1e-8 decimals, IBANs, QRR/SCOR, calendar arithmetic                                                                                                                                                |
| `clock`                                           | the only source of the time (`clock.Now()`, `clock.Today()`)                                                                                                                                                              |
| `audit`                                           | the change log: `audit.Record`, `audit.RecordUpdate`, `audit.Pick`, `audit.Object`, summaries                                                                                                                             |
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
  a total `ORDER BY`. Text comparisons in SQL order differ between the databases: sort in Go (`js.Compare`)
  where the TypeScript code does.
- The transaction travels in `ctx`: inside `db.Tx(ctx, func(ctx) …)` use the inner `ctx` for everything. Nested
  calls are savepoints. No network or file access inside: do it before, or in `db.AfterCommit`. A transaction
  takes one lock key and no other; the same key again in a nested call is fine.
- `json` names are the wire format, `db` names the columns. `*T` is "can be null". A field that TypeScript leaves
  out (`undefined`) is `omitempty` on a pointer, slice or map: it is omitted only when nil. A nil slice is written
  as `[]`. `db.Instant` is a JavaScript `Date` (ISO string in JSON); when the TypeScript code returns
  `.getTime()`, use `int64`.
- Snapshots of the change log hold plain values: `int64` epoch milliseconds, never an `Instant`.
- Every create, update and delete of user data records its change inside the transaction that writes it.
- Texts a person can read stay exactly as they are.
- Log with `log.Printf`, never a description, counterparty, IBAN, amount, token, secret or the text of a
  database error (`errs.Describe(err)` instead).
- Handle every error; return it or log it with a user-visible outcome.
- Comments: carry over the ones that explain **why**; no comments that repeat the code. Do not mention
  the TypeScript code in comments.
- Prefer less code: plain functions, small structs next to their use, no interfaces for a single
  implementation, no option structs for one option. Standard library first; a new dependency needs a reason.
- Tests next to the code, synthetic data only (this repository is public; see `../CLAUDE.md`).

## Packages

Imports go down this list only. Pages never import pages.

`clock errs jsonx js` → `db model money quantity iban reference dates form crypto qrcode storage` → `bg events audit locks
visibility jobs safenet` → `auth web` → `investments` `pillarvalue` → `balances` → `pillar3a` `goals` → `transfers` → `manualmatch` →
`ledger` (accounts, transactions, institutions, categories, rules, payments) → `budgets` → `qrbill` `pdfread` `bills` → `receipts` →
`recurring` → `dashboard` → `forecast` `pension` `tax` `review` `search` `calendar` → `paymentfiles` → `importers` `imports` → `reports` `export` →
`revert` → `externalapi` `oauth` `mcp` `notifications` `paperless` `marketdata` `inbox` `backup` `reminders` → `pages/<area>` → `cmd/kept`
