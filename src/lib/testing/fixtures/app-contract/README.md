# App API contract fixtures

One file per bridged page of the app API (`GET /api/app/v1/pages/…`), plus `session`, `server`
and `reminders`: the exact response body, captured from the synthetic dataset of
the recorded calls (`server/CLAUDE.md`). The mobile apps' DTOs are written and tested against these
files, and `server/internal/compat/contract_test.go` fails when a change of the server removes or
retypes a field they contain (it compares the shape, not the values).

- Everything here is invented: "Example" names, documented example IBANs, meaningless amounts.
  Ids, dates and amounts change on every capture.
- A field that is `null` in a file may hold a value elsewhere: see the other captures of the same
  page (`accounts.id.*`, `bills.id.*`).
- Secrets in page data are replaced by `REDACTED…` placeholders (the list is in the test).
- After an intended, additive change to page data, run `UPDATE_APP_CONTRACT=1 go test ./internal/compat -run TestContract`
  in `server/` and commit the diff. A page that is new for the apps gets an entry in `later` in that test.
