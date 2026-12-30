# App API

The API of Kept's own mobile apps, under `/api/app/v1/`. It gives a signed-in user what the web
gives them, as JSON. It is not a general integration API: for companion apps and scripts use the
token-authenticated [external API](external-api.md), which is small, scoped and stable by design.

## Authentication

An app signs in with the user's password (and second factor), or through the browser, and gets a
session token, which it sends as a bearer token:

```bash
export KEPT=https://kept.example.org

curl -sS "$KEPT/api/app/v1/server"
curl -sS -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"…"}' "$KEPT/api/app/v1/auth/login"
curl -sS -H "Authorization: Bearer $TOKEN" "$KEPT/api/app/v1/session"
```

- Only `Authorization: Bearer <session token>` counts under the prefix. Cookies are never read
  there, a session token as bearer token is ignored everywhere else, and an API token (`kept_…`)
  is not a session.
- The session is the same kind the web uses: 30 days, extended while it is used, ended by
  `auth/logout`, by a password change or by an administrator.
- Sign-in shares the web's rate limits (`429` with a `Retry-After` header). A bearer that cannot
  be a session token (wrong length or characters) counts against its address: after 20 of them
  in 15 minutes that address is answered `429` with `Retry-After`. A well-formed token that
  matches no session (ended, expired or unknown) is just `401`, however often it is sent.
- Responses carry `Cache-Control: no-store`, and errors are always `{ "message": "…" }`.

| Endpoint                   | Auth    | Purpose                                                                                                                                |
| -------------------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /server`              | none    | `{ app: "kept", version, apiLevel, setupRequired }`: lets an app check the address before asking for a password                        |
| `POST /auth/login`         | none    | `{ username, password }` → `{ status: "ok", token, expiresAt, user }` or `{ status: "second_factor", pendingToken, expiresAt, totp }`  |
| `POST /auth/verify`        | none    | `{ pendingToken, code }` (authenticator or recovery code) → `{ status: "ok", token, expiresAt, user }`; `410` when the sign-in expired |
| `POST /auth/browser`       | none    | Starts a sign-in through the browser → `{ request, secret, path, expiresAt }`, see below                                               |
| `POST /auth/browser/token` | none    | `{ request, secret }` → `{ status: "ok", token, expiresAt, user }`; `409` until the user approved, `410` when it expired or was used   |
| `POST /auth/logout`        | session | Ends the session the request was made with                                                                                             |
| `GET /session`             | session | `{ user, today, overdueBills, preferences, twoFactor, sessionExpiresAt }`                                                              |
| `GET /reminders`           | session | What a device should notify about, see below                                                                                           |
| `GET /pages/<page>`        | session | A page's data                                                                                                                          |
| `POST /pages/<page>`       | session | A page's form action, named by `?_action=`                                                                                             |
| `GET /endpoints/…`         | session | Files the web serves, and its JSON previews (`POST` for the ones that take a body)                                                     |

**Sign-in through the browser.** The app's own form takes a password and a code. For everything
else the web offers (passkeys, a password manager that fills in by web address) the app lets the
server's login page do the work:

1. `POST /auth/browser` answers a public `request` id, a `secret` that stays in the app, and the
   `path` to open (`/login/app?request=…`). The request lives for ten minutes.
2. The app opens that path on the server in a browser (`ASWebAuthenticationSession`, a Custom Tab).
   The user signs in as on the web and confirms that the app may sign in as them.
3. The page sends the browser to `ch.orellbuehler.kept://signin?request=…&code=…`, which brings
   the app back with a one-time `code`.
4. `POST /auth/browser/token` with `request`, `secret` and `code` answers the session, once. The
   session is a new one of its own, independent of the one in the browser.

Neither half is worth anything alone. Another app that catches the return address has the code
but no `secret`. Someone who starts a request and talks a user into approving the link has the
`secret`, but the `code` only reaches the device the approval happened on. With the password form,
an account that has only passkeys signs in with a recovery code (`totp` is `false` then). It gets
its codes with the first passkey, or under Settings → Security on the web.

## Pages

The bridge runs the `Load` function and the form actions of the web pages
(`server/internal/pages/`), so the apps can do what the web can without a second set
of handlers. A page is part of it when its `web.Page` has an `App` name; the path under `/pages/`
is the web path (`/pages/dashboard` for `/`). Pages that hand out or manage credentials (security
settings, API tokens), the integrations and the administrator pages are not bridged: the apps
open those in the browser. The calendar link is: a phone is where people subscribe to it, and it
only shows the due dates of open bills.

**Data.** `GET /pages/bills/<id>?…` answers `{ "data": … }` with what the page's `load` returns:
dates as ISO 8601 strings, amounts as integers in minor units. The query string is the one the
web page reads. A page that sends the browser elsewhere answers `{ "redirect": "/import/…" }`
instead. A missing row is `404`.

**Actions.** `POST /pages/bills/<id>?_action=allocate` with `Content-Type: application/json` and
the form as a JSON object: every value is what the HTML form would send, a string or a list of
strings for a repeated field; `null` means "not sent". A file is
`{ "$file": { "name": "bill.pdf", "type": "application/pdf", "base64": "…" } }`.

```json
{ "ok": true, "data": { "success": true }, "redirect": "/bills/…" }
```

`redirect` is present when the web page navigates after the action. A refused form (validation,
conflict) answers the action's status (usually `400`) with

```json
{
  "ok": false,
  "message": "Enter an amount.",
  "data": { "errors": { "amount": ["Enter an amount."] }, "values": {} }
}
```

where `data.errors` is keyed by form field (`form` for errors that belong to no field).

**Endpoints.** `GET /endpoints/bills/<id>/document`, `/endpoints/reports/<kind>?…`,
`/endpoints/institutions/<id>/logo`, `/endpoints/payments/export?…` (CSV of the payments the
page's filters in the query select), `/endpoints/payments/<id>/receipts/<receiptId>` and
`/endpoints/reports/year-end?year=<YYYY>` (ZIP) answer the file as the web does; `POST /endpoints/imports/<pendingId>/preview` and
`GET /endpoints/pillar-3a/buy-in-check` are the JSON previews the web's forms use.
`POST /endpoints/bills/pay/file` makes the payment file (pain.001) of the chosen bills and answers it
as XML with its name in `Content-Disposition`. It takes the fields of the web's form as a JSON object,
like an action: `accountId`, `billIds`, `repeatBillIds` (bills of `billIds` that are in an earlier file
and should be paid again), `debtorName`, `when` (`due` or `date`) and `date`. A refusal is
`{ "message": "…" }` with `400`, or `409` when a bill is already in a file.
`POST /endpoints/bills/read-code` takes `{ "text": "<text of a Swiss QR-bill code>" }`, as a camera
reads it, and answers `{ draft, extraction: { source: "qr", warnings } }` with the `draft` of
`pages/bills/new`; `422` with a `message` when the text is not a valid QR-bill. Nothing is stored.

`GET /endpoints/search-index` answers the names the iPhone app puts into the phone's search when the
user switches that on: `{ payees: [{ name, count, lastDate }], bills: [{ id, creditorName,
invoiceNumber, dueDate, settled }] }`. No amounts, IBANs, references or descriptions. `payees` are
the counterparty names of the payments of the last 24 months (names that differ only in case or
surrounding blanks are one), most recent first, at most 1000. `bills` are those not cancelled, newest
first, at most 500; `settled` means nothing is left to pay.

## Import

`?_action=upload` on `/pages/import` takes `file` and an optional `accountId`. Without it the server
picks the account: by the IBAN in a camt or MT940 file, by the one saved column mapping that fits a
CSV or Excel file, or because there is only one account. When it cannot tell, it answers `400` with
`data.needsAccount: true` and the reason in `data.errors.accountId`; send the same file again with an
`accountId`.

`GET /pages/import/<pendingId>` has `matchingAccount` (`{ "id", "name" }` or `null`): the other
account a statement belongs to when its IBAN is not the chosen account's. When the chosen account has
no IBAN this is only a hint: `canConfirm` stays `true`, so offer both.
`?_action=changeAccount` with `accountId` moves the upload there and redirects to the preview or the
column mapping. `?_action=confirm` takes an optional `accountId`, the account of the preview on screen:
the import is refused when the upload has moved to another one since.

## The contract

An installed app keeps working after the server was updated, whatever its version (0.6.0 is the
first). Released apps depend on the shape of every page's data and on the fields of its actions, so
**page data and action fields change additively only**:

- Add a field, never remove or retype one, and do not let one become `null` or missing that never was:
  an iPhone app cannot read that.
- Keep the names of actions and of their fields. A new field of an existing action is optional, and a
  request without it leaves the stored value as it is (`form.has("websiteUrl")` in the account form).

The tests in `server/internal/compat/` enforce it:

- `TestContract` loads every page for a synthetic dataset and compares the shape with the fixtures
  in `src/lib/testing/fixtures/app-contract/`, which the apps' models are tested against. After an
  intended, additive change regenerate them with
  `UPDATE_APP_CONTRACT=1 go test ./internal/compat -run TestContract` (in `server/`).
- `TestReleasedRequests` replays the requests of every released version against the current server.
- `TestReleased` checks that no request of the last release was changed or removed from them.

The last two read `src/lib/testing/fixtures/app-compat/`; its README says how to add a request and what
to run when the version is raised.

`apiLevel` in `GET /server` is raised when an app has to know that something was added.
`version` is the release the server is from, such as `0.10.0`. The apps of a release carry the same one, so they
compare it with their own to say in their settings whether the app or the server should be updated. The last number does
not count: a fix may be released for one of them only.

## Import

`GET /pages/import/<pendingId>` is the preview of an uploaded file. Each row has a `status`:
`new`, `duplicate`, `duplicate_in_file`, `replaces_mirror` (takes the place of a transfer Kept
filled in, `mirrorId`) or `replaces_manual` (a payment the user already added by hand, `manualId`).
`counts.new` counts every row that will be imported, the two kinds of replacement included.

`manualMatches` lists every `replaces_manual` row, whatever the page and filter:
`{ index, tx, manual: { id, bookingDate, amount, currency, counterpartyName, description } }`,
where `tx` is the row in the file. `?_action=confirm` updates those payments: they keep their id,
category, note and links, and get the date and text of the file. For a pair that is not the same
payment, send `separate` (repeatable) with its `manual.id`, and both are kept.

Undoing an import turns such payments back into what was typed. On `/pages/accounts/<id>/imports`
they are counted in `impacts.<import id>.restored`, and `?_action=undo` answers `restoredManual`.

## Payments

`GET /pages/payments?…` is one list of every transaction of every account (current, savings, credit
card, cash, …) plus what is expected but not booked yet. All state of the list is in the query
string. A value that does not parse is ignored and reported in `filterErrors`, the rest still
applies.

The one action, `?_action=categorize`, files up to 200 payments as one change: `transactionId` (a
list of ids) and `categoryId` (empty clears the category). It answers with `categorized`, the number
of payments that changed.

Elsewhere: on `accounts/<id>`, `setCategory` answers with `offer` (`{ categoryId, payee }` or
`null`), which `?_action=alwaysCategorize` with the same `transactionId` and `categoryId` accepts
(a rule for the payee, filing its payments without a category). `addTransaction` takes an optional
`categoryId`; without one the user's rules apply. A client that may send a payment late or a second
time adds a `requestId` (a UUID of its own): a payment already saved under it, or found in a statement
imported meanwhile, is not added again, and the answer has the `id` of the one that is there. While the
user is still at the form it also sends `typedNow=on`: then only the `requestId` counts, and a payment
like one in a statement is added as another one. On `settings/categories`,
`?_action=addCommonCategories` adds a starting set while there are no categories.

| Parameter       | Values                                                                                                                                                 |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `account`       | account id, repeatable (`account=a&account=b`) or comma-separated (`account=a,b`); ids not the user's are dropped and reported                         |
| `category`      | category id, including its subcategories                                                                                                               |
| `direct`        | `true` / `1`: the `category` alone, without its subcategories (ignored without `category`)                                                             |
| `uncategorized` | `true` / `1`: only payments without a category, leaving out transfers between own accounts (ignored while `category` is set)                           |
| `from`, `to`    | booking date `YYYY-MM-DD`, inclusive                                                                                                                   |
| `q`             | text in description, counterparty or note (case-insensitive)                                                                                           |
| `min`, `max`    | signed decimal amount (`-12.50`; outgoing is negative), read in each payment's own currency (up to 4 decimals; finer than the currency rounds inwards) |
| `atLeast`       | plain amount compared with the size of the payment, money in or out; a leading `-` or `+` is ignored; read and rounded like `min`                      |
| `atMost`        | the same as an upper bound, rounded like `max`; both combine with `min` and `max`                                                                      |
| `direction`     | `all` (default), `in` (amount above zero), `out` (below zero)                                                                                          |
| `currency`      | three-letter code: only payments in this currency                                                                                                      |
| `transfers`     | `false` / `0`: leaves out transfers between own accounts, as budgets and the dashboard do                                                              |
| `sort`          | `date` (default), `amount`, `counterparty`, `account`                                                                                                  |
| `order`         | `asc` / `desc`; default `desc` for `date` and `amount`, `asc` for `counterparty` and `account`                                                         |
| `page`          | 1-based, clamped to the last page                                                                                                                      |
| `pageSize`      | 1 to 200, default is the user's preference (50)                                                                                                        |
| `days`          | horizon of `upcoming` in days, 1 to 365, default 90                                                                                                    |

Every sort ends in a fixed tie-break (booking date newest first, then insertion order, then id),
so paging never repeats or skips a row. Names sort case-insensitively; a payment without
counterparty sorts last in both orders.

```json
{
  "data": {
    "today": "2026-10-01",
    "transactions": {
      "items": [
        {
          "id": "…",
          "accountId": "…",
          "accountName": "Example Checking",
          "accountType": "current",
          "importId": null,
          "source": "import",
          "externalId": "…",
          "bookingDate": "2026-09-30",
          "valueDate": null,
          "amount": -194975,
          "currency": "CHF",
          "originalAmount": null,
          "originalCurrency": null,
          "counterpartyName": "Example Supplier AG",
          "counterpartyIban": "…",
          "description": "Invoice 2001",
          "reference": "…",
          "referenceType": "QRR",
          "reversal": false,
          "note": null,
          "categoryId": null,
          "categoryName": null,
          "taxYear": null,
          "deductionYear": null,
          "createdAt": 1790000000000,
          "mirrorOf": null,
          "transfer": null
        }
      ],
      "total": 71,
      "page": 1,
      "pageSize": 50,
      "pageCount": 2
    },
    "totals": [
      {
        "currency": "CHF",
        "count": 67,
        "inflow": 3370500,
        "outflow": -2814490,
        "transfers": { "count": 6, "inflow": 900000, "outflow": -900000 }
      }
    ],
    "upcoming": [
      {
        "date": "2026-10-04",
        "amount": -8550,
        "currency": "CHF",
        "accountId": "…",
        "accountName": "Example Checking",
        "source": "bill",
        "label": "Example Utilities GmbH",
        "ref": "…"
      }
    ],
    "upcomingDays": 90,
    "accounts": [
      {
        "id": "…",
        "name": "Example Checking",
        "type": "current",
        "currency": "CHF",
        "archived": false
      }
    ],
    "categories": [
      {
        "id": "…",
        "name": "Food",
        "parentId": null,
        "kind": "expense",
        "color": null,
        "icon": null
      }
    ],
    "filters": {
      "account": [],
      "category": "",
      "uncategorized": false,
      "from": "",
      "to": "",
      "q": "",
      "min": "",
      "max": "",
      "atLeast": "",
      "atMost": "",
      "direction": "all",
      "currency": "",
      "direct": false,
      "transfers": true
    },
    "filterErrors": {},
    "sort": { "key": "date", "order": "desc" },
    "options": {
      "sorts": ["date", "amount", "counterparty", "account"],
      "orders": ["asc", "desc"],
      "directions": ["all", "in", "out"],
      "defaultSort": { "key": "date", "order": "desc" }
    }
  }
}
```

- `transactions.items` has every field of a transaction on the account page, plus `accountName`,
  `accountType` and `categoryName`. Archived accounts' payments are listed too.
- `totals` is money in (`inflow`, the sum of payments above zero) and out (`outflow`, at most zero)
  of **everything the filters match**, not just the page, one entry per currency by currency code.
  Currencies are never added up. A transfer between two of the user's accounts counts on both,
  unless `transfers=false` or `uncategorized` leaves it out. Each entry's `transfers`
  (`{ count, inflow, outflow }`) is the part of its figures that comes from such transfers (all zero
  when they are left out), so `inflow - transfers.inflow` is money received from elsewhere.
- `upcoming` is not paged and not affected by the payment filters: only `account` and `days`
  narrow it (payments with no account to name are then left out). Soonest first, ties in a fixed
  order. `source` is `bill` (an open invoice with a due date and an amount; an overdue one counts
  as today, `ref` is the bill id for `/bills/<id>`), `planned` (an item entered for the forecast,
  `ref` is its id) or `recurring` (an expected occurrence of a confirmed recurring payment, `ref` is
  the series id, which several items share; one an open bill or a planned item already stands for is
  left out). The forecast page lists the same three in `forecast.items`, and `suggestedRecurring`
  counts the detected series that wait for a decision and are therefore not counted. An item without an account gets the default payment account of its currency,
  as in the forecast; `accountId` is `null` when there is none. A planned item whose date has passed
  counts as today, as in the forecast, only while the data of its account (latest booked payment,
  latest balance or "nothing new" confirmation) does not reach that date; without an account it is
  no longer listed. The forecast page still returns such an item in `planned`, with `over` true.
- `filters` echoes what to put back into the form: text as typed, `direction` as the value in
  effect, `account` the ids kept. `filterErrors` is keyed by parameter name.

## Pension

`GET /pages/pension?age=63&lump=25&buyIn=5000` is the pension certificates, the AHV pension and
pillar 3a, with the estimate for one choice. The types are in `src/lib/pension-types.ts`; every key
is always there, `null` means not known, amounts are CHF. A value that does not parse, or an age
that is not in `ages`, is the default.

| Parameter | Values                                                                      |
| --------- | --------------------------------------------------------------------------- |
| `age`     | retirement age, one of `ages` (default 65)                                  |
| `lump`    | share of the pension fund taken as a lump sum, percent `0` to `100`         |
| `buyIn`   | one-off buy-in now, an amount such as `5000`; capped at `scenario.maxBuyIn` |

- `missing` lists what to fill in, in this order: `certificate`, `birthMonth`, `ahv`. `projection`
  is `null` while `birthMonth` or `ahv` is missing; without a certificate it shows AHV and 3a. It is
  also `null`, with `missing` empty, once 65 is reached: there is nothing left to project.
- `spending.own` is `true` for the amount the user typed (`monthlySpending`) and `false` for the
  average of their payments. `spending` is `null` with neither.
- `current` are the ids of the certificates that count: the newest of each account that is not
  archived. `uncounted` names the accounts left out: `empty` has a certificate, but its balance is
  zero since; `no_certificate` holds money and has none.
- `projection.phases` are the monthly amounts from each start, with `low` and `high` for a fund
  interest one point lower and higher.
- `projection.warnings` are stable codes, ignore those you do not know: `buy_in_lump_sum`,
  `home_withdrawal_first`, `lump_sum_consent`, `ahv_until_65`, `ahv_women_born_1961_1969`.
- `certificates[].problem` is `null`, `projected_too_low`, `after_retirement` or `early_too_high`.
- `projection.lumpSumTax` (since 0.11.0) is the tax on what is paid out once: `payouts` by calendar
  year, each with `pensionFund`, `pillar3a`, `federalTax`, `cantonalTax` (the municipality included) and
  `net`; `tax` and `net` in total; `savedApart`, how much less it would be with pillar 3a in an earlier
  year, or `0`; `canton`, `married` and `ratesOf`, the tax year of the rates. It is `null` while
  `profile.canton` is, and when nothing is paid out once. The monthly amounts are before this tax.
- `cantons` (since 0.11.0) are the ones to choose from, by name: `code`, `name` and `town`, the main town
  whose rates are used.
- The 13th AHV pension is not in `ahv.monthly` or `profile.ahvMonthly`; `phases[].ahv` includes it,
  spread over the year.

Actions:

- `?_action=readCertificate` (since 0.11.0): `file`, the PDF of a certificate. It answers `certificate` with
  `asOf`, `savings`, `projected`, `interestBps`, `yearlyPension`, `maxBuyIn`, `homeWithdrawal` (each `null`
  when it was not found) and `early`, to fill in the form with. Nothing is stored. A PDF without text or
  without such numbers is refused with an error for `file`.
- `?_action=saveCertificate`: `id` (empty for a new one), `accountId` or `accountName` (creates the
  pension account), `asOf`, `savings`, `projected`, `interest` (percent, empty is 1.25),
  `yearlyPension`, `maxBuyIn`, `homeWithdrawal`, and the rows of earlier ages as the lists
  `earlyAge`, `earlyCapital`, `earlyPension`. An update replaces the whole certificate, so send
  every field. It answers `certificateId`, `accountId` and `balanceKept`: the savings become the
  account's balance of `asOf`, unless the account already has another one, which stays. Correcting
  the savings, date or account moves the balance the certificate recorded; a balance the user
  entered or changed stays.
- `?_action=deleteCertificate`: `id`. The balance stays on the account.
- `?_action=saveProfile`: `birthMonth` (`YYYY-MM`), `ahvSource` (`amount`, `estimate`, `none`),
  `ahvMonthly` for `amount`, `ahvIncome` and `ahvMissingYears` for `estimate`, `monthlySpending`
  (empty uses the user's own average). It replaces the whole profile. Since 0.11.0 also `canton` (the code,
  empty for none) and `married` (`yes` or `no`); either keeps its value when it is not sent.

## Recurring payments

`GET /pages/recurring` answers `series`, `totals` per currency and `cancelByDays`, how many days before a
cancel-by date the reminder comes. A server without `cancelByDays` does not know such dates, so leave out the field.
`series[].cancelBy` is the last day to cancel or `null`, `series[].cancelInDays` the days until then (negative once
it has passed). `?_action=edit` takes it as `cancelBy`: empty removes it, and left out it stays. The dashboard lists
the near ones in `cancelDeadlines`.

## Reminders

`GET /reminders?billDueDays=3&billOverdue=true&budgetPercent=100&staleImportDays=14&lowBalance=true&pillar3a=true&cancelByDays=14`
evaluates the same triggers as the server's notification channels, with the thresholds the device
asks for (a parameter that is left out switches that reminder off). `lowBalance` reports accounts the
forecast takes below zero or their limit within 30 days (kind `low-balance`, one key per account and
month); `pillar3a` reports, from 1 December, what can still be paid into pillar 3a (kind `pillar3a`,
one key per year); `cancelByDays` (1 to 90) reports recurring payments whose cancel-by date is that near
(kind `cancel-by`, one key per payment and date, and another one for the last two days).

```json
{
  "today": "2026-10-01",
  "events": [
    {
      "key": "bill-overdue:…:2026-09-20",
      "kind": "bill-overdue",
      "title": "Bill overdue",
      "body": "Example Supplier AG (CHF 123.45) was due on 2026-09-20 (11 days ago)."
    }
  ],
  "bills": [
    {
      "id": "…",
      "creditorName": "Example Supplier AG",
      "invoiceNumber": null,
      "remaining": 12345,
      "currency": "CHF",
      "dueDate": "2026-10-05",
      "creditorIban": "CH93…"
    }
  ]
}
```

`events` is what is worth a notification now; `key` is stable, so a device shows each key once.
`bills` are the open bills with a due date, for notifications the device schedules ahead;
`creditorIban` (or `null`) is for the notification's "Copy IBAN", which the apps leave out when the
user hides IBANs. The
server sends nothing to Apple or Google: the apps poll this endpoint and notify locally.

The same switches are `lowBalanceEnabled`, `pillar3aEnabled` and `cancelByEnabled` (with `cancelByDays`) in
`settings` of the `settings/notifications` page. Its `saveSettings` action keeps the stored value when one of
these fields is left out, so send `"on"` or `"off"`.
