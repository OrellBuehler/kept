<div align="center">

<img src="static/icon-512.png" alt="Kept app icon" width="112" height="112">

# Kept

### Your money, on your server.

Self-hosted personal finance for **web, iPhone and Android**: import your bank statements, match
bills to the payments that settled them, and keep budgets, investments, taxes and net worth in one
place you run yourself.

**[Product page](https://orellbuehler.github.io/kept/) · [Run it](#run-it) · [App Store](https://apps.apple.com/app/id6837830860) · [Android beta](#android-and-ios-apps)**

[![Release](https://img.shields.io/github/v/release/OrellBuehler/kept?style=flat-square&color=16806a)](https://github.com/OrellBuehler/kept/releases)
[![Quality](https://img.shields.io/github/actions/workflow/status/OrellBuehler/kept/quality.yml?branch=main&style=flat-square&label=quality)](https://github.com/OrellBuehler/kept/actions/workflows/quality.yml)
[![License](https://img.shields.io/badge/license-PolyForm%20Noncommercial-lightgrey?style=flat-square)](LICENSE)
[![Docker](https://img.shields.io/badge/docker-ghcr.io-2496ed?style=flat-square&logo=docker&logoColor=white)](https://github.com/OrellBuehler/kept/pkgs/container/kept)
[![iOS](https://img.shields.io/badge/iOS-App%20Store-000000?style=flat-square&logo=apple&logoColor=white)](https://apps.apple.com/app/id6837830860)
[![Android](https://img.shields.io/badge/Android-Play%20beta-3ddc84?style=flat-square&logo=android&logoColor=white)](#android-and-ios-apps)

<img src="docs/assets/showcase.png" alt="Kept on the iPhone: overview, budgets, forecast and investments" width="900">

</div>

---

## Get it

|                |                                                                                                                                                                                                                                                               |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 🖥️ **Server**  | One small container: `ghcr.io/orellbuehler/kept` — SQLite and local files by default, PostgreSQL and S3 when you want them. See [Run it](#run-it).                                                                                                            |
| 🍎 **iPhone**  | **[App Store](https://apps.apple.com/app/id6837830860)** — connect it to your server and sign in                                                                                                                                                              |
| 🤖 **Android** | **Google Play beta** — join the [kept-test group](https://groups.google.com/g/kept-test), then [become a tester](https://play.google.com/apps/testing/ch.orellbuehler.kept); the APK is also on the [releases](https://github.com/OrellBuehler/kept/releases) |

Free, no account with the developer, no ads, no analytics, no tracking. The apps talk only to the
server whose address you enter.

## What makes it different

**Your data stays home.** Kept runs on your own server, as one container with one volume. There
are no bank logins: you import the files you export from your e-banking yourself. Reminders on the
phone ask your server what is due and notify locally, so nothing passes through a push service.

**Bills, not just transactions.** Upload a PDF or take a photo and Kept reads the Swiss QR-bill, or the text when there is none.
Payments are matched to bills by structured reference automatically, by IBAN and amount as a
suggestion, or by hand — including part payments, overpayments and credit notes awaiting a refund.

**Any bank, no scraping.** ISO 20022 camt.053 and camt.054, SWIFT MT940, and any CSV or Excel
export through a column mapping you set up once per account. Overlapping files never duplicate
transactions, a payment you had already added by hand is recognised and updated instead of added
again, a gap in the balance history is pointed out, and every import can be undone.

**An assistant that only sees what you allow.** An [MCP server](docs/mcp.md) lets Claude or any
MCP client read your bills and payments and, if you allow it, match and categorise them. You choose
read or write, limit it to some accounts or categories, and can hide amounts, counterparties,
account numbers, descriptions or notes from it entirely. Every change it makes lands in the change
log and can be reverted.

**Native apps.** A Kotlin Multiplatform core with Jetpack Compose on Android and SwiftUI on the
iPhone, covering nearly everything the web app does.

## Features

|                          |                                                                                                                                                                                                                                                                                    |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Accounts**             | Grouped by institution: current, savings, credit card, investment, pension, cash, property, mortgage, loan. Manual balance snapshots for accounts you don't import. Archive closed ones.                                                                                           |
| **Shared accounts**      | Set "my share" (e.g. 50%) on an account you co-own; dashboard, net worth, budgets and reports can count it at your share. The co-owner needs no account.                                                                                                                           |
| **Payments**             | Every payment of every account in one list, with open bills and planned items coming up; filter, sort and total per currency. Receipts as photos or PDFs on a payment. One payment can be split across categories.                                                                 |
| **Bills**                | QR-bill and text extraction from PDFs and photos, automatic and suggested matching, part payments, credit notes, documents attached. Pay several bills with one payment file for your e-banking ([how](docs/payment-file.md)).                                                     |
| **Categories & budgets** | Your own categories (one level of subcategories), rules applied on import and re-runnable, monthly or yearly budgets per category and currency.                                                                                                                                    |
| **Forecast & recurring** | Where each balance is heading with recurring payments and planned items, low-balance warnings, subscriptions and standing orders detected from your payments.                                                                                                                      |
| **Savings goals**        | A target amount and date on an account, with the progress from its balance and what to put aside each month.                                                                                                                                                                       |
| **Investments**          | Securities, trades (buy, sell, split), prices entered by hand or fetched, positions and gains. Pillar 3a contributions, limits, portfolios and returns.                                                                                                                            |
| **Pension**              | What AHV, your pension fund and pillar 3a pay a month in retirement, from the yearly pension certificate, and the tax on a lump sum ([how](docs/pension.md)).                                                                                                                      |
| **Taxes**                | Tag payments and bills with a tax year, enter the tax office's statement, and see what you paid against what they counted. Deductions by category.                                                                                                                                 |
| **Health costs**         | Which bills of doctors and pharmacies your health insurer has refunded and what is still to come, and how much of the franchise and the co-payment is used this year, for everyone in the household.                                                                               |
| **Insights**             | Net worth over time per currency, this month's income and spending, year in review, accounts whose last import is getting old.                                                                                                                                                     |
| **Reports**              | PDF account statement, open bills, net worth and tax reconciliation; a year-end folder for the tax return; payments as CSV.                                                                                                                                                        |
| **Notifications**        | Bills due, budgets used up, low balances, stale imports, room in pillar 3a, subscriptions to cancel in time — by ntfy, signed webhook or (for administrators) email; on the phone as local reminders. Due dates in your calendar through a private link ([how](docs/calendar.md)). |
| **Integrations**         | Optional [Paperless-ngx](#paperless-ngx) sync, a token [REST API](docs/external-api.md) for companion apps, the [MCP server](docs/mcp.md), a watch-folder import.                                                                                                                  |
| **Security**             | Local users, an administrator who creates the others, every user sees only their own data, TOTP and passkeys, an audit log that says who did what and can undo it.                                                                                                                 |
| **Your data**            | SQLite or PostgreSQL, local files or S3, scheduled SQLite backups, installable as a web app that caches nothing personal on the device.                                                                                                                                            |

eBill invoices can't be received directly by a self-hosted app. Download the invoice PDF in your
e-banking and upload it as a bill — the QR data is read from it.

## How it fits together

```mermaid
flowchart LR
    subgraph Clients
        direction TB
        W["Web app<br/>Svelte 5"]
        I["iPhone<br/>SwiftUI"]
        A["Android<br/>Jetpack Compose"]
    end

    C["Claude / any MCP client"]
    X["Your companion apps"]

    K["Kept server<br/>Go"]
    DB[("SQLite or PostgreSQL")]
    FS[("Files on disk or S3")]
    P["Paperless-ngx (optional)"]
    N["ntfy · webhooks · email"]

    W --> K
    I -- "/api/app/v1" --> K
    A -- "/api/app/v1" --> K
    C -- "/api/mcp (OAuth)" --> K
    X -- "/api/external/v1 (token)" --> K
    K --> DB
    K --> FS
    K <--> P
    K --> N
```

Statement files come in through an upload with a preview or a watch folder; importers are pure
functions from a file format to transactions, named after the format, never after a bank.

## Talk to your finances

Kept's MCP server lives at `/api/mcp` (Streamable HTTP). A client signs in through OAuth and its
consent page, or uses an API token from **Settings → API tokens**:

```json
{
  "mcpServers": {
    "kept": {
      "type": "http",
      "url": "https://kept.example.org/api/mcp"
    }
  }
}
```

Then ask things like "which bills are still open this month?" or "file last week's grocery payments
under Groceries". The tools include `list_bills`, `list_transactions`, `list_match_suggestions`,
`allocate_payment`, `run_auto_match`, `update_transactions`, `get_budgets`, `get_forecast`,
`get_net_worth` and `list_upcoming_payments` — see [docs/mcp.md](docs/mcp.md) for all of them, the
permissions and how to connect each client.

## Tech stack

| Layer   | Choice                                                                                  |
| ------- | --------------------------------------------------------------------------------------- |
| Web     | SvelteKit 3 · Svelte 5 runes · Tailwind CSS 4 · shadcn-svelte                           |
| Server  | Go, one binary with the web app inside ([server/](server/README.md))                    |
| Data    | SQLite or PostgreSQL 17+ · schema and migrations from Drizzle ORM · migrations on start |
| Files   | Local disk or S3                                                                        |
| Mobile  | Kotlin Multiplatform core · Jetpack Compose · SwiftUI                                   |
| Quality | Go tests and Vitest on SQLite and PostgreSQL · CodeQL · Semgrep · Trivy · Gitleaks      |

## Run it

```bash
docker run -d --name kept -p 3000:3000 -v kept-data:/data \
  -e KEPT_SECRET_KEY="$(openssl rand -base64 32)" \
  -e ORIGIN=https://kept.example.org \
  ghcr.io/orellbuehler/kept:latest
```

Open the app and create the first user at `/setup` — it becomes the administrator. Until that
happens, anyone who can reach the server can claim it, so do this right after starting it.

The image holds the server and nothing else: no shell and no other programs. It needs about 50 MB of memory, and for
a moment up to 250 MB when it reads a PDF bill (400 MB for the first one after an update), so do not limit the
container to less than 512 MB. It runs with a read-only file system when it has a place for temporary files
(`--read-only --tmpfs /tmp`). To run Kept without Docker, as a single binary, see [server/README.md](server/README.md).

| Variable                               | Purpose                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| -------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `KEPT_SECRET_KEY`                      | Required. 32 random bytes, base64 (`openssl rand -base64 32`). Encrypts stored integration tokens; keep it with your backups — changing it locks them. Kept refuses to start without a valid key. Only `bun dev` and the tests fall back to a publicly known development key; for throwaway local use of a built server you can opt in with `KEPT_ALLOW_INSECURE_KEY=true`, never with real data.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `ORIGIN`                               | The public URL. Required behind a reverse proxy and when serving plain HTTP directly (the server otherwise assumes HTTPS), otherwise form posts are rejected. Passkeys are bound to its host name (see Two-factor). It is also the OAuth issuer of the MCP sign-in and the audience of its tokens ([docs/mcp.md](docs/mcp.md)).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `KEPT_MCP_ALLOWED_ORIGINS`             | Browser origins (comma-separated) that pass the MCP endpoint's `Origin` check besides `ORIGIN`. Optional. Requests without an `Origin` header (every non-browser client) are not affected; with one, it must be `ORIGIN` or listed here, so set `ORIGIN`. It does not make browser-based clients work: `/api/mcp` sends no CORS headers and they are not supported. See [docs/mcp.md](docs/mcp.md).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `ADDRESS_HEADER`, `XFF_DEPTH`          | Client address behind a proxy (e.g. `X-Forwarded-For`, `1`) so login rate limiting works per client. Behind a reverse proxy, set it: without it every client appears to come from the proxy address and share one failed-login budget (Kept logs a warning at startup, and again when it sees proxy headers). Login throttling is per username and client address and per address (IPv6 clients count as their /64 prefix; IPv4-mapped addresses as the IPv4 address). A username on its own is never locked, but it is throttled: after 10 failures from any addresses within 15 minutes, further attempts on it run one at a time, each after a growing backoff (up to 5 seconds); at most 3 may be waiting per username and 200 overall, and the excess is refused at once with the normal "too many attempts" message. The owner with the correct password therefore gets in after a bounded wait unless their own client is over budget. A client address that completed a full login (second factor included) as that user within the last 30 days skips this queue and backoff, but still counts against the per-username-and-address and per-address limits; clients that merely have no failures of their own get no such bypass. Residual risk: that memory is in process only (bounded, oldest evicted first) and is lost on restart, and the owner on a new address, or after a restart, waits in the queue like anyone else, so a sustained distributed attack can delay them (never lock them out). A value that is not a valid IP address (after removing brackets and port) is treated as one shared key, the same as a missing address. **Only set `ADDRESS_HEADER` when Kept runs behind a proxy that overwrites that header** (never appends to or forwards a client-supplied one); otherwise clients can pick their own rate-limit key. |
| `KEPT_COOKIE_SECURE=false`             | Only when serving over plain HTTP on a trusted network. Any other value keeps session cookies `Secure`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `PORT`, `HOST`, `BODY_SIZE_LIMIT`      | Where the server listens and the largest upload it takes. Default to `3000`, `0.0.0.0` and `25M`. `PROTOCOL_HEADER`, `HOST_HEADER`, `PORT_HEADER` (request headers a proxy sets, instead of `ORIGIN`), `SOCKET_PATH` (a Unix socket instead of a port), `CONNECTION_IDLE_TIMEOUT` (seconds) and `SHUTDOWN_TIMEOUT` (seconds to wait for requests in flight when stopping, default `30`; keep it below the container's stop grace period) are optional.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `DATABASE_URL`                         | Optional. A `postgres://` or `postgresql://` URL (with a host) selects PostgreSQL, see [Choosing a backend](#choosing-a-backend). Unset or empty: SQLite at `DATABASE_PATH`. Any other value stops Kept at startup instead of silently creating an empty SQLite file. Contains the password: keep it out of logs and bug reports. TLS is requested in the URL (`?sslmode=require`); without `sslmode` it is used when the database offers it.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `DATABASE_PATH`                        | SQLite only (ignored with `DATABASE_URL`). Defaults to `/data/kept.db` in the image, `./data/kept.db` otherwise. With local file storage and no `KEPT_STORAGE_DIR`, uploaded bills and pending imports live next to it.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `KEPT_DB_POOL_MAX`                     | PostgreSQL only. Connections in the pool, 1 to 500. Defaults to `10`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `KEPT_DB_STATEMENT_TIMEOUT_MS`         | PostgreSQL only. Longest a single statement may run, in milliseconds (digits only, at most 86400000). `0` disables the limit. Defaults to `30000`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `KEPT_DB_TRANSACTION_TIMEOUT_MS`       | PostgreSQL only. Longest a transaction may stay open, same format. `0` disables the limit. Defaults to `60000`. The server setting it needs exists from PostgreSQL 17; on an older server Kept stops at startup unless this is `0`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `KEPT_DB_APPLICATION_NAME`             | PostgreSQL only. Name shown in `pg_stat_activity`: 1 to 63 characters of `A-Za-z0-9_.:@/-`. Defaults to `kept`; the migration connection adds `-migrate`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `KEPT_DB_PREPARE`                      | PostgreSQL only. `false` turns off prepared statements, required behind PgBouncer in transaction pooling mode. `true` or `false`, defaults to `true`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `KEPT_STORAGE_DIR`                     | Optional, local file storage only. Where uploaded files are stored: bills in a `documents` subfolder and unconfirmed uploads in `pending-imports`. Defaults to the directory of `DATABASE_PATH`; required with PostgreSQL unless `KEPT_STORAGE=s3`. Setting it on an existing install does not move `documents/`: move the folder yourself first. Unconfirmed uploads in the old `pending-imports/` folder next to the database can be deleted.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `KEPT_STORAGE`                         | Optional. `fs` (default, local files) or `s3` (an S3-compatible bucket, configured with the `KEPT_S3_*` variables in [S3 storage](#s3-storage)).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `KEPT_S3_*`                            | `KEPT_S3_BUCKET`, `KEPT_S3_ACCESS_KEY_ID`, `KEPT_S3_SECRET_ACCESS_KEY`, `KEPT_S3_ENDPOINT`, `KEPT_S3_REGION`, `KEPT_S3_PREFIX` and `KEPT_S3_VIRTUAL_HOSTED_STYLE`, only read with `KEPT_STORAGE=s3`. Listed in [S3 storage](#s3-storage).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `KEPT_BACKUP_DIR`                      | Optional, SQLite only. Writes a daily database backup into this directory (e.g. `/data/backups`). Ignored with PostgreSQL (logged at startup).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `KEPT_BACKUP_KEEP`                     | SQLite only. How many scheduled backups to keep (1 to 3650); older ones are deleted. Defaults to `7`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `KEPT_INBOX_DIR`                       | Optional. Enables the watch-folder import, e.g. `/data/inbox` (see below).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `KEPT_INBOX_INTERVAL`                  | Seconds between inbox scans (5 to 86400). Defaults to `60`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `KEPT_SMTP_HOST`                       | Optional. SMTP server for the email notification channel, which only administrators can use; the channel is only offered when this and `KEPT_SMTP_FROM` are set.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `KEPT_SMTP_FROM`                       | Sender address for notification emails, e.g. `Kept <kept@example.org>`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `KEPT_SMTP_PORT`                       | 1 to 65535. Defaults to `587` (STARTTLS when offered).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `KEPT_SMTP_SECURE`                     | `true` for implicit TLS, `false` otherwise. Defaults to `true` on port 465, else `false`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `KEPT_ALLOW_PRIVATE_NETWORK`           | Optional. `true` lets every user point webhooks, ntfy and Paperless at private, loopback, link-local and metadata addresses (including names that resolve to them). By default only administrators may, so a member cannot make the server reach your internal network; members with a Paperless on the internal network need this, or an administrator to set it up.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `KEPT_NOTIFY_BLOCK_PRIVATE`            | Optional. `true` blocks those destinations for everyone, administrators included, and wins over `KEPT_ALLOW_PRIVATE_NETWORK`. Checked at save and at send time; the connection goes to the address that was checked, so a changing DNS answer cannot redirect it.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `KEPT_SMTP_USER`, `KEPT_SMTP_PASSWORD` | Optional SMTP login.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

### The previous server

Up to 0.9.0 the image ran a server written in TypeScript on Bun. The tags `latest`, `x.y` and `x.y.z` now hold its port to
Go, which works on the same data with the same settings: change the tag as for any update, and make a backup first.

The last version of the previous server is 0.10.0, and its image `0.10.0-bun` (also `latest-bun`) stays available. If something
does not work for you, stop the container, start that image on the same volume or database, and
[report it](https://github.com/OrellBuehler/kept/issues). It also works on the data of a later version, without what is new
since: it shows a yearly budget as a monthly one, for example. Never run both on the same data at the same time.

### Choosing a backend

Kept stores its data in two places: the **database** and **file storage** (uploaded bill PDFs and unconfirmed
imports). Each has two options, chosen independently.

|              | Default                                                   | Alternative                                         |
| ------------ | --------------------------------------------------------- | --------------------------------------------------- |
| Database     | SQLite, one file at `DATABASE_PATH`                       | PostgreSQL 17 or newer, selected by `DATABASE_URL`  |
| File storage | Local files in `KEPT_STORAGE_DIR` or next to the database | S3-compatible bucket, selected by `KEPT_STORAGE=s3` |

**SQLite with local files is the default and the recommended setup for a single household.** It needs nothing
besides the container and one volume, and Kept's built-in backups cover it. Choose PostgreSQL when you
already run a server you back up and monitor, want a managed database, or have a larger installation with
several people using it at once. Choose S3 when the container should keep no state of its own.

**PostgreSQL.** Create an empty database and a role that owns it, then point Kept at it:

```bash
docker run -d --name kept -p 3000:3000 \
  -e KEPT_SECRET_KEY="$(openssl rand -base64 32)" \
  -e ORIGIN=https://kept.example.org \
  -e DATABASE_URL=postgres://kept:PASSWORD@db.example.org:5432/kept \
  -e KEPT_STORAGE_DIR=/data/files -v kept-data:/data \
  ghcr.io/orellbuehler/kept:latest
```

- Kept applies its migrations on startup and keeps their history in a `drizzle` schema, so the role needs
  to create that schema (CREATE on the database) and tables in `public`; owning the database is enough.
  Concurrent starts take turns: a transaction-scoped advisory lock serialises them, and a start waits at most
  300 seconds for another instance's migrations before failing with a clear error.
- PostgreSQL 17 or newer is required. On an older server set `KEPT_DB_TRANSACTION_TIMEOUT_MS=0`
  (the setting is not known before 17); Kept stops at startup with that hint otherwise.
- With a URL, `DATABASE_PATH` is ignored and there is no data directory to default file storage to, so set
  `KEPT_STORAGE_DIR` or use S3.
- Behind PgBouncer in transaction pooling mode set `KEPT_DB_PREPARE=false`. PgBouncer also rejects the
  `statement_timeout` and `transaction_timeout` startup parameters Kept sends: either list them in its
  `ignore_startup_parameters`, or set `KEPT_DB_STATEMENT_TIMEOUT_MS=0` and `KEPT_DB_TRANSACTION_TIMEOUT_MS=0`.
- The pool, timeouts and application name are tuned with `KEPT_DB_POOL_MAX` (10), `KEPT_DB_STATEMENT_TIMEOUT_MS`
  (30000), `KEPT_DB_TRANSACTION_TIMEOUT_MS` (60000) and `KEPT_DB_APPLICATION_NAME` (`kept`), see the table
  above. A request waiting for a pooled connection gives up after `KEPT_DB_STATEMENT_TIMEOUT_MS` (30 seconds when
  that is `0`) and fails with a "database is busy" conflict. `KEPT_DB_TRANSACTION_TIMEOUT_MS=0` disables the
  transaction limit entirely. Invalid values stop Kept at startup with a message that names the variable, never its value.
- Names sort in the order of the server's collation, so lists ordered by name can differ from SQLite
  (which compares bytes): a database with `en_US.utf8` ignores case and punctuation and sorts accented
  letters next to their base letter, while the `C` collation sorts by byte value and puts every uppercase
  letter before every lowercase one. Choose the collation when you create the database; Kept does not
  depend on a particular one.

**Several instances.** More than one Kept container can share one PostgreSQL database (never SQLite, which is
one process on one file). Migrations take turns, and every scheduled job (Paperless sync, market data refresh,
watch-folder scan, notification check) takes a PostgreSQL advisory lock for each run, so a tick runs on only one
instance at a time; the others skip it. Some state is per process, though:

- **Use sticky sessions** at the load balancer. Sessions themselves live in the database, but the
  administrator's one-time download tokens are kept in memory by the instance that issued them, and the
  request that uses a token must reach the same instance (a token lives 60 seconds).
- **Rate limits apply per replica.** The login, second-factor, passkey, setup and administrator-action
  limiters and the Paperless webhook counters and failure memory are in memory, so with N instances an attacker gets N times the
  attempts, and a restart clears them. Put a rate limit in front of Kept as well if that matters to you.
  The per-account count of wrong second-factor codes is the exception: it is in the database and shared.
- The watch folder is scanned by one instance at a time, so every instance must see the same folder
  (a shared volume); a folder that only one instance can see is scanned only while that instance holds the lock.
- Daily backups copy the SQLite file and are not available with PostgreSQL; back the database up with
  `pg_dump` or a managed snapshot.
- On `SIGTERM` or `SIGINT` an instance stops its schedulers, then waits up to ten seconds (in total) for
  requests that are still being handled and for background work that is already running, closes its
  database connections and exits, so rolling deploys leave no lock behind (the server also releases a lock
  when a connection drops). Responses still streaming to a client are not waited for.
- Each running job holds one extra server connection for the length of its run to keep its lock. Behind
  PgBouncer in transaction mode that is one pinned server connection per running job (at most four per
  instance), and the connection is exempt from `idle_in_transaction_session_timeout`.

**S3.** See [S3 storage](#s3-storage) for the variables, the bucket and the permissions it needs. It works with
either database. [`examples/docker-compose.postgres-s3.yml`](examples/docker-compose.postgres-s3.yml) runs
Kept with PostgreSQL and an S3-compatible store.

**There are no migration tools between backends yet.** Switching from SQLite to PostgreSQL, or from local files
to S3, starts a new empty install; moving local files into a bucket is described under S3 storage. Decide
before you collect data you would have to re-import.

### S3 storage

By default uploaded files live on disk. Set `KEPT_STORAGE=s3` to keep them in an S3-compatible bucket
instead (AWS S3, MinIO, Garage, SeaweedFS, Cloudflare R2 and similar). The database stays where it is, and
the watch folder and scheduled backups are always local.

| Variable                                             | Meaning                                                                                                                                                    |
| ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `KEPT_S3_BUCKET`                                     | Required. The bucket must already exist.                                                                                                                   |
| `KEPT_S3_ACCESS_KEY_ID`, `KEPT_S3_SECRET_ACCESS_KEY` | Required. Kept ignores the ambient `AWS_*` and `S3_*` variables, so nothing is picked up by accident. Instance roles and session tokens are not supported. |
| `KEPT_S3_ENDPOINT`                                   | Service URL without the bucket, e.g. `http://seaweedfs:8333`. Leave unset for AWS S3.                                                                      |
| `KEPT_S3_REGION`                                     | Defaults to `us-east-1`. Set it to the bucket's region on AWS; most other services accept the default.                                                     |
| `KEPT_S3_PREFIX`                                     | Optional key prefix inside the bucket, e.g. `kept`, to share a bucket. Changing it hides existing files.                                                   |
| `KEPT_S3_VIRTUAL_HOSTED_STYLE`                       | `true` or `false`. Defaults to `false`.                                                                                                                    |

Invalid or missing values stop Kept at startup with a message that names the variable, never its value.
Kept does not contact the bucket at startup; a wrong endpoint or credentials show up as errors when a file
is first stored or opened (requests give up after 60 seconds, uploads get 10 more seconds per MiB, up to 15 minutes).

**Path-style or virtual-hosted.** Path-style puts the bucket in the URL path (`http://host:9000/bucket/key`)
and is the default because MinIO, Garage and SeaweedFS use it. AWS S3 and Cloudflare R2 use virtual-hosted
style (`https://bucket.host/key`): set `KEPT_S3_VIRTUAL_HOSTED_STYLE=true`. `KEPT_S3_ENDPOINT` is always the service endpoint without the bucket
(`https://s3.eu-west-1.amazonaws.com`); Kept always puts `bucket.` in front of its host, or infers the AWS
endpoint from the region when no endpoint is set.

**Permissions.** The credentials need only these actions, and only for the bucket and the prefix:
`s3:GetObject`, `s3:PutObject` and `s3:DeleteObject` on `arn:aws:s3:::BUCKET/PREFIX/*`, plus
`s3:AbortMultipartUpload` and `s3:ListMultipartUploadParts` on the same resource. The
last two are only needed by the [`-bun` image](#the-previous-server), which uploads files of more than 5 MiB in
parts. Also grant `s3:ListBucket` on `arn:aws:s3:::BUCKET`, which Kept uses to list unconfirmed uploads (the `pending-imports/` keys).

Recommended: give `s3:ListBucket` on the bucket **without a condition**. AWS decides between a 404 and a 403
for a missing key by checking `s3:ListBucket`, and that check carries no prefix context, so a prefix condition
can turn "file not found" into "access denied". You can restrict listing with a `StringLike` condition on
`s3:prefix` (`PREFIX/*`, not "equal"), but then a missing file surfaces as an error (`S3 get failed
(... [AccessDenied])`) instead of "no file". Kept never treats a 403 as "missing". Leave the bucket private;
files are only ever served through Kept's own access checks, never by public or presigned URLs.

**Existing files are not migrated.** Switching a running install from local files to S3 does not copy
`documents/`: bills uploaded before the switch will show no file until you copy the folder into the bucket
under the same keys (for example `aws s3 sync /data/documents s3://BUCKET/PREFIX/documents`; omit `PREFIX/` if unset) yourself.
Back up the bucket with your storage provider; Kept's backups cover the database only.

### Watch-folder import

Set `KEPT_INBOX_DIR` and Kept scans it on start and every `KEPT_INBOX_INTERVAL` seconds. Every
user has a folder named after their username (created on the first scan). The process needs
write access to the directory.

```
<inbox>/<username>/statement.xml        camt.053/.054, MT940 (.sta .mt940 .txt): account found by the IBAN
<inbox>/<username>/<account>/export.csv CSV or Excel: account named by the folder
<inbox>/<username>/processed/           imported (or already known) files
<inbox>/<username>/review/              files waiting for you on the Import page
<inbox>/<username>/failed/              rejected files, each with a `.reason.txt`
```

- The folder `<account>` is the account's name (case-insensitive) or its IBAN. CSV and Excel
  files also need the column mapping saved for that account (map one file by hand once); without
  it the file waits in `review/`. A camt or MT940 file placed in an account folder is imported
  into that account, and the usual IBAN check still applies.
- Files go through the same preview and confirm path as uploads: duplicates are skipped, payments
  you added by hand are updated, and the import shows up in history and can be undone. A file is
  imported automatically only when the account is unambiguous and the preview has no warnings (for
  example a balance gap). Otherwise it waits in `review/`; open the Import page and press **Review**
  to continue as a normal upload.
- A file is never imported twice into the same account: files are identified by SHA-256. A repeat is
  moved to `processed/`. A file that covers several accounts can be dropped into the folder of each
  of them. A file from `failed/` is retried when you drop it in again, and so is a file
  whose import you have undone or that is waiting in `review/` (it is imported if nothing holds it
  back any more, otherwise it waits for review again; the older copy moves to `processed/`).
- Files modified in the last 10 seconds, hidden files and other extensions (`.part`, `.pdf`) are
  left alone. Supported: `.xml`, `.csv`, `.txt`, `.xlsx`, up to 20 MB.
- The Import page shows the last scan and recent auto-imports, reviews and failures.

### Backup and restore

A Kept install has up to three things to back up, and what covers which depends on the backend (see
[Choosing a backend](#choosing-a-backend)):

| What              | SQLite                                  | PostgreSQL                                             |
| ----------------- | --------------------------------------- | ------------------------------------------------------ |
| Database          | Built-in download and `KEPT_BACKUP_DIR` | `pg_dump`, or your provider's snapshots                |
| Uploaded files    | The `/data` volume, or the bucket       | `KEPT_STORAGE_DIR` or the bucket, backed up on its own |
| `KEPT_SECRET_KEY` | Keep it with the backups                | Keep it with the backups                               |

Kept's own backups cover the SQLite database only. Whichever backend you use, restore the files that belong to
the same moment as the database (bills show their PDFs only if the files are there) and use the same
`KEPT_SECRET_KEY`, otherwise stored integration tokens can't be decrypted. Restore the database and the stored files together: files
with no matching database row are deleted by the cleanup after a 24 hour grace period.

**SQLite and local files.** The database holds everything (including institution logos) except uploaded bill
PDFs, which live next to it in `/data/documents`. Back up the whole `/data` volume, and keep `KEPT_SECRET_KEY`
with it.

Files Kept writes to storage are owner-only (mode `0600`, folders `0700`). Host-side tools that read the volume
(backup agents, rsync) must run as the same user id as Kept. Stored files are kept inside the storage folder by
checking the path, not by resolving symlinks, so do not create symlinks inside it.

- **Download:** the administrator can download a consistent copy of the database under
  **Backup** in the sidebar. It is taken with SQLite's `VACUUM INTO`, so it is safe while Kept is
  running.
- **Scheduled:** set `KEPT_BACKUP_DIR` to write `kept-backup-YYYYMMDD-HHMMSS.db` once a day
  (checked hourly, first run a minute after start) and keep the newest `KEPT_BACKUP_KEEP`. The
  directory should be on a different disk or synced elsewhere, otherwise it does not protect
  against losing the volume.

Restoring is done on the server, because the database file must not be replaced while Kept runs:

```bash
docker stop kept
# replace the database; remove the old WAL files so they are not applied to the restored file
docker run --rm -v kept-data:/data -v "$PWD":/backup alpine sh -c \
  'rm -f /data/kept.db-wal /data/kept.db-shm && cp /backup/kept-backup-20260101-030000.db /data/kept.db && chown 1001:1001 /data/kept.db'
docker start kept
```

Restore a backup taken by the same or an older version of Kept; pending migrations run on start. A backup from
a newer version than the running image is not supported. Restore the matching `documents` folder too if bills
must show their PDFs. Check that you can sign in before deleting the volume's previous contents.

**PostgreSQL.** The Backup page has no download (the endpoint answers 404) and `KEPT_BACKUP_DIR` is ignored
with a log line at startup. Back the database up with `pg_dump` or your provider's managed snapshots:

```bash
pg_dump --format=custom --file=kept.dump "$DATABASE_URL"
```

To restore, stop Kept, restore into an empty database (`pg_restore --no-owner --dbname=... kept.dump`, or
the provider's restore) and start Kept again. The same version rules apply as for SQLite: restore a dump of the
same or an older version.

**File storage.** With local files, `KEPT_STORAGE_DIR` is a plain directory to include in your file backups
(`documents/` for bills, `pending-imports/` for unconfirmed uploads, which can be lost). With S3, Kept never
copies the bucket: use versioning, replication or the provider's backup for it.

### A forgotten password

Another administrator can give a user a temporary password under **Users**. If the only
administrator is locked out, set a new one on the server:

```bash
docker exec -it kept /kept reset-password <username>
```

It asks for the new password twice (never pass it as an argument), signs that user out on every
device and records the reset. It works on the same database as Kept (`DATABASE_PATH` or
`DATABASE_URL`). API tokens, connected applications and two-factor authentication stay as they are.
In the [`-bun` image](#the-previous-server) the command is `bun build/reset-password.js <username>`.

### Two-factor authentication

Every user can turn on a second step under **Settings > Security**. Once either factor is set up,
a correct password alone no longer signs in: Kept asks for a second factor first, and the
half-finished login expires after 5 minutes and grants access to nothing.

- **Authenticator app (TOTP, RFC 6238):** scan the QR code or type the key, then confirm with a
  current code before it is switched on. The secret is stored encrypted with `KEPT_SECRET_KEY`.
  Each code works once (replays within the same 30 second step are refused). Disabling TOTP
  needs your password and a code.
- **Passkeys (WebAuthn):** register as many as you like, name, rename and delete them. A passkey
  can be used as the second step after the password, or on its own with **Sign in with a
  passkey** (passkeys always require user verification, so that counts as full authentication).
- **Recovery codes:** you get ten with the first factor you set up, authenticator app or passkey.
  Each works once, after the password, instead of the authenticator code or the passkey. They are
  shown once, stored hashed, and can be replaced; that needs your password and a code or a passkey.
  They stay as long as one factor is left; setting up the authenticator app makes a new set that
  replaces the old one. An account that already used only passkeys before Kept made codes for them
  has none: make a set under **Settings > Security**.
- **Rate limiting:** the second step is rate limited like the password step, and five wrong codes
  discard the pending login so the password has to be entered again. An account also accepts at
  most 10 wrong codes in 15 minutes, whatever addresses they come from; after that, codes are
  refused until the 15 minutes are over (passkeys keep working), and a completed sign-in starts
  the count afresh. This count is stored in the database.
- **Lost device:** an administrator can reset a user's two-factor under **Users**. This removes
  the authenticator, recovery codes and passkeys, signs the user out everywhere and records a
  `two_factor_reset` entry (who, whom, when; never any secrets) in the `auth_events` table and
  the server log. If the only administrator loses their second factor and has no recovery code
  left, delete that user's rows in `totp_credentials`, `recovery_codes` and `passkeys` directly
  in the database.
- **Administrator confirmation:** creating or deleting users, resetting two-factor and downloading
  a backup ask the acting administrator for their password. With an authenticator app, a current
  code (or a recovery code) is required as well. An administrator whose only second factor is a
  passkey must first confirm with it (or a recovery code) on **Settings > Security** (valid for
  five minutes) and then enter the password. Each action and its audit row are written in one
  transaction; failed confirmations, rate-limit hits (once per window) and backup links are
  audited too.

**Passkeys and `ORIGIN`:** a passkey is tied to the relying party ID, which Kept takes from the
host name of `ORIGIN` (for example `https://kept.example.org` gives `kept.example.org`), and the
browser must be on exactly that origin. Set `ORIGIN` to the URL you actually use, over HTTPS (or
`localhost` for development). If you change the host name later, existing passkeys stop working
until you re-register them; TOTP is unaffected. Without `ORIGIN`, the request URL is used, which
is only correct when Kept is not behind a proxy.

### Audit log

**Settings > Audit log** lists every change to your data and every sign-in, newest first:

- **Who:** you in a browser, the mobile app, an API token or connected app by its name (and the first
  characters of the token), an administrator, or Kept itself. Every entry also names the IP address and the
  browser or program it came from, and one click shows everything else from the same sign-in, token or address.
- **What:** the values before and after, and for most changes a button to undo it. Sign-ins (also failed ones, at
  most 20 an hour), passwords, two-factor, passkeys, API tokens, connected apps, calendar links, users and backups
  are in the same list.
- **Find:** search for a name, amount, IBAN, token or IP address, and filter by who, token, kind, action and dates.

Reading is not recorded: the log does not say which payments an API token looked at, only what it changed. Entries
from before 0.11.0 have no address, and sign-ins and keys are listed from 0.11.0 on. Behind a reverse proxy set
`ADDRESS_HEADER`, otherwise every entry has the address of the proxy. Every user sees only their own log. An
administrator's actions on an account are in both logs, without the administrator's address in the user's. Entries are
kept for good, addresses included.

### External API for companion apps

Apps you run yourself can read bills, transactions, categories, recurring payments and account
names, and attach links to bills and transactions, through a small token-authenticated API under
`/api/external/v1/`. Create a token in **Settings → API tokens**: it carries only the permissions
you tick (optionally limited to some categories), can expire, and can be revoked at any time. Set
`ORIGIN` to the public URL so the `url` fields in responses are correct. See
[docs/external-api.md](docs/external-api.md) for the endpoints, fields and examples.

### MCP server for AI assistants

Kept has an [MCP](https://modelcontextprotocol.io) server at `/api/mcp` so an assistant such as Claude
Code can look at your bills and payments and, if you allow it, match payments to bills or file them
under categories. It uses the same tokens as the external API (**Settings → API tokens**), or a client
can connect by signing in (OAuth) from its own consent page, with
separate read and write permissions and an optional restriction to some accounts or categories;
you can also hide whole groups of data from it (amounts, counterparties, account numbers,
descriptions, notes), on the MCP server and the external API alike.
Everything it changes is recorded in the audit log and can be reverted. See
[docs/mcp.md](docs/mcp.md).

### Android and iOS apps

Kept has native apps for Android and iOS that talk to your own server: enter its address on first
start, then sign in with your Kept account. They do what the web does and can remind you of bills
that are due, without a push service. Widgets show the next bills, what is left of the budget and the money
available now, and the camera reads the QR code of a bill. Without a connection you can still read the pages
you opened last and add a payment, which is sent later. On the iPhone you can add a payment, scan a bill and ask what is
due from Siri, Spotlight, the Shortcuts app and the Action button, and payments with Apple Pay can add themselves. The Android app is in beta on Google Play: join the
[kept-test group](https://groups.google.com/g/kept-test), then [become a tester](https://play.google.com/apps/testing/ch.orellbuehler.kept) with the same Google account.
The APK is also attached to the [releases](https://github.com/OrellBuehler/kept/releases). The
iPhone and iPad app is on the [App Store](https://apps.apple.com/app/id6837830860). See [mobile/README.md](mobile/README.md) for what they
cover, how to build them and how they are released, and [docs/app-api.md](docs/app-api.md) for the
API they use.

### Paperless-ngx

Paperless-ngx 2.16 or newer (2.18+ recommended). In Paperless create a dedicated user with view
and change permission on documents (plus view on tags, saved views, custom fields and tasks) and
an API token. Then in Kept open **Settings → Integrations**, enter the address and token, choose
the tag or saved view that holds your bills, and optionally map custom fields. Kept checks for new
documents every 30 minutes; for immediate imports add the Paperless workflow shown on that page
(trigger "Document Added", webhook action with the secret header). If Paperless runs with
`PAPERLESS_WEBHOOKS_ALLOW_INTERNAL_REQUESTS=false`, it can't call a Kept instance on a private
address — the periodic sync still works. Kept connects to whatever address you enter, including
private ones, so only give accounts to people you trust. Requests that must not reach private
networks (Paperless for members, ntfy, webhooks) are made directly and ignore `HTTP_PROXY` and
`HTTPS_PROXY`, because Kept resolves and checks the destination itself.

The periodic sync also notices documents that stopped being bills: the tag was removed, they left
the saved view, or they were deleted in Paperless. A bill with no payment linked is deleted (the
audit log can undo it) and the document is not imported again, even if it gets the tag back. A
bill with a payment is kept, with a note asking you to check it. Nothing is removed while Paperless
cannot be reached or after you change the bill source, until the documents are seen in the new source.

### Install as an app

Over HTTPS (or on `localhost`), browsers offer to install Kept from the address bar or menu. A
service worker caches only the build's static files (scripts, styles, fonts, icons) so the app
loads faster. Pages, API responses, bill documents, logos and everything else that needs your
session always come from the server and are never stored on the device, so there is nothing to
clear on logout. When the server can't be reached, an offline page is shown instead of the
browser's error page. After an update is deployed, a toast offers to reload into the new version.

Behind a reverse proxy or CDN, don't cache or rewrite `/sw.js` and `/workbox-*.js`: Kept sends
`Cache-Control: no-cache` for them, and a proxy that overrides that delays updates to the app.

## Development

Requires [Bun](https://bun.sh), [Go](https://go.dev) and [prek](https://github.com/j178/prek).

```bash
bun install
prek install
bun run verify       # format, lint, typecheck and tests of src/
bun run build:spa    # the web app, into the server

cd server
go test ./...        # the tests of the server
ORIGIN=http://localhost:3000 KEPT_SECRET_KEY="$(openssl rand -base64 32)" go run ./cmd/kept
```

The server is in `server/` ([server/README.md](server/README.md)), the web pages are in `src/`. Beside the pages, `src/`
still holds the previous server, as it was in 0.10.0: `bun dev` runs it with the pages, which is the quickest way to work on
one whose data has not changed since. Server changes go into `server/` only.

`bun run test:pg` needs `KEPT_TEST_DATABASE_URL`, the URL of a throwaway PostgreSQL server (each test file gets its
own database; without the variable the PostgreSQL tests are skipped). The S3 contract tests run when
`KEPT_TEST_S3_ENDPOINT`, `KEPT_TEST_S3_BUCKET`, `KEPT_TEST_S3_ACCESS_KEY_ID` and `KEPT_TEST_S3_SECRET_ACCESS_KEY`
point at a throwaway bucket. `bun run db:generate` writes the migrations for both databases, `bun run server:schema`
copies them to the server.

Test fixtures are synthetic; never commit real statements or bills.

### Example data for store reviews

`scripts/seed-demo/` fills a running server with a made-up household, so the phone apps show something on
every screen when a store reviewer signs in: three institutions, seven accounts (checking, savings, a prepaid card
with a top-up IBAN, an investment account, pillar 3a, a joint account shared 50% with a partner and an archived
one), eleven months of transactions (one in euros), bills in every state with PDFs (including a credit note
awaiting its refund and a part payment waiting to be matched), categories, rules, budgets (one over its limit),
deduction mappings, a forecast with a low-balance warning, recurring payments (one left to review), trades
including a sale, a balance snapshot, a pension certificate, pillar 3a values (also a closed portfolio) and tax years. It
works through the apps' own API (`/api/app/v1`): it signs in as the account whose data it fills (an ordinary member
is enough), creates records through the pages' form actions and imports generated camt.053 statements through
the upload, preview and confirm flow. Nothing touches the database, and everything in it is invented: the names
start with "Example" and the IBANs are the documented examples.

```bash
KEPT_SEED_USERNAME=reviewer KEPT_SEED_PASSWORD=… bun run seed:demo --url https://kept.example.org
```

Use an account of its own, without two-step sign-in. The script prints one line per step (counts only), ends its
session when it is done, also after an error, and checks that the token stopped working. It creates no API
tokens and changes neither the password nor the preferences. Records are found again by name, invoice number and
statement booking, so a second run adds nothing; a run some weeks later adds the newer periods. `--today
YYYY-MM-DD` pretends it is another day (otherwise the server's date is used).

## License

[PolyForm Noncommercial 1.0.0](LICENSE) — free for personal and other noncommercial use.
