# Changelog

## Unreleased

### Added

- **Audit log** (Settings, before: Change log): who did what, down to the API token or connected app, with the
  IP address and the browser or program. Sign-ins, failed sign-ins, API tokens, connected apps, passkeys, passwords,
  calendar links, users and backups are in it too. Search it for a name, amount, token or address and filter it by
  who, token, kind, action and dates.
- **Apps**: add a payment without a connection to your server. It waits on the phone, encrypted, under "Not in Kept
  yet" and is sent as soon as the server can be reached. Until then you can change or remove it.
- **Cancellation deadlines**: enter the last day to cancel for a subscription under Recurring, Edit. Kept reminds you
  14 days before and once more on the day before, on the dashboard, in the apps and through your notification
  channels. Change the number of days under Settings, Notifications.
- **Yearly budgets**: a budget can be for the year instead of the month, for insurance, travel or other bills that do
  not come every month. It shows what was spent since January. When a subcategory has a yearly budget, the monthly
  budget of its parent leaves it out, so one annual bill no longer uses up the month. On the web and in the apps, in
  the reminders about budgets and in the MCP tool `get_budgets`. An app that is not updated yet keeps working and shows
  the monthly budgets.
- **Health costs** (Year-end): which bills of doctors and pharmacies your health insurer has refunded, what is still
  to come, and how much of the franchise and the co-payment is used in the year of the treatment. Add everyone in the
  household with their own franchise, start from a bill (its menu, Health cost), mark it as sent and enter the
  insurer's statement; the payment of the refund fills in the amounts.
- **Pension**: the tax on a lump sum and on pillar 3a when they are paid out, for your canton
  ([how](docs/pension.md)).
- **Pension**: fill in your pension certificate from its PDF.
- **Apps**: the tax on a lump sum and on pillar 3a, and a pension certificate filled in from its PDF, a photo or
  a scan. The server must be this release or newer.
- **Android**: widgets for the next bills, what is left of the budget and the money available now, on
  the home screen.
- **Android**: scan the QR code of a Swiss QR-bill with the camera and the new bill is filled in at
  once, without a photo or upload. It needs a server of 0.10.0 or newer.
- **Android**: a photo of a bill without a QR code is read on the phone, so that amount, due date,
  IBAN and invoice number are filled in. The text recognition is part of the app, which makes the download
  about 14 MB larger; nothing is sent to Google.
- **Apps**: Settings shows the version of the app and of the connected server, and says which of the two is outdated.

### Changed

- **Docker**: the previous server gets no new image. `0.10.0-bun` and `latest-bun` stay available and work on the data of
  this version, so you can still go back. They do not know what is new since, and show a yearly budget as a monthly one.

## 0.10.0

### Added

- **Savings goals**: set a target on an account, see how far you are and how much to put aside each
  month. Goals on the same account share its balance.
- **Payments**: split a payment across several categories, for example groceries and household from one
  supermarket visit. Budgets, reports and tax deductions count each part.
- **Apps**: pages you opened before stay readable when the server cannot be reached. They are kept
  encrypted on the phone and say from when they are.
- **Apps**: copy button for the message of a bill on the iPhone.
- **Apps**: the first bill that is still to pay offers to turn on reminders.
- **Apps**: add a payment right from Payments, with a short form.
- **Recovery codes for passkeys**: an account that only has passkeys gets ten recovery codes with its
  first one, to sign in on the web and in the apps when the passkey is lost. Turning the
  authenticator app off keeps the codes as long as a passkey is left. If you already use only
  passkeys, make your codes under Settings → Security.
- **iPhone**: widgets for the next bills, what is left of the budget and the money available now, on
  the Home and Lock Screen. Amounts are hidden while the phone is locked.
- **iPad**: the app fills the screen, with lists and details side by side.
- **Payments**: attach receipts and warranties to a payment, as photos or PDFs. The year-end folder
  contains the ones of tax payments and deductions.
- **Web on the phone**: a bar at the bottom with Dashboard, Payments, Bills, Accounts and More.
- **Search**: payments, bills and accounts in one place, by name, reference, IBAN or amount. Press
  Ctrl+K, or ⌘K on a Mac.
- **Bills**: pay open bills with one file. Choose the bills under Bills, Pay bills, download the payment
  file (pain.001) and upload it in your e-banking ([how](docs/payment-file.md)). Bills now keep the
  creditor's address.
- **Payments**: add a payment by hand from the payments page. Filter by this month, last month or
  this year, and by amount without a minus sign.
- **Bills**: add a bill from a photo in the browser, too.
- **Bills**: due dates of open bills in your calendar. Create a private link under Settings, Calendar
  and subscribe to it on the iPhone, in Google Calendar or on the computer ([how](docs/calendar.md)).
- **Apps**: savings goals, under More.
- **Apps**: pay open bills with one file. Choose the bills under Bills, Pay bills, and share or save the
  payment file for your e-banking.
- **Apps**: due dates in your calendar, under Settings, Calendar. On the iPhone one tap adds them to the
  Calendar app.
- **Apps**: split a payment across several categories, and attach receipts to it, from a photo, a scan or
  a file.
- **Apps**: share a bank statement (camt XML, MT940, CSV or Excel) from your files, mail or bank app
  into Kept. The import opens with the file already read, ready to review.
- **iPhone**: scan the QR code of a Swiss QR-bill with the camera and the new bill is filled in at
  once, without a photo or upload. It needs a server of this release.
- **iPhone**: "Add a payment", "Scan a bill" and "What is due?" work from Siri, Spotlight, the
  Shortcuts app and the Action button.
- **Bills**: hand a bill to your banking app without typing. On the phone, share its PDF with the
  app; on the web, show its QR code and scan it from the screen.
- **Apps**: a bill's reminder has buttons to copy the IBAN and to be reminded again tomorrow, and
  the iPhone's app icon shows how many bills are overdue. Copying the IBAN needs the updated server.
- **Apps**: on the iPhone a Focus filter hides amounts while a Focus such as Work is on, and amounts
  are always hidden in the app switcher. On Android 13 and newer the recent apps show no picture of
  Kept.
- **iPhone**: find shops, creditors and bills in the iPhone's search and open their payments or the
  bill. Off until you switch it on in the app's settings. Only names, bill numbers and dates are
  stored on the phone, no amounts.
- **iPhone**: a photo or scan of a bill without a QR code fills the form too. The text is recognised on
  the phone and kept in the PDF, so it can be searched. With Apple Intelligence (iOS 26) more of the
  empty fields are filled in, also on the phone.
- **Bills**: a payment term such as "30 Tage netto" gives the due date, counted from the invoice date.
- **iPhone**: payments with Apple Pay in a shop can add themselves, through an automation in the
  Shortcuts app; the app's settings say how to set it up. Without a connection to your server they
  wait on the phone, encrypted, and are sent later. The import of the statement recognises them. It
  needs the updated server.

### Changed

- **Payments**: money moved between your own accounts no longer counts in the totals. It is shown
  below them.
- **Import**: choose the file first. Kept finds the account from the IBAN or the saved columns, and
  offers the right account when you picked another one.
- **Apps**: Payments is a tab of its own, next to Overview, Bills and Accounts. Budgets moved to More,
  which is grouped into planning, wealth and year-end.
- **Apps**: "payment" and "Uncategorized" everywhere, as on the web.
- **Apps**: payments are grouped by day, and the list loads more while you scroll.
- **Apps**: the overview starts with what needs attention, including overdue bills with their amount,
  then net worth, this month and the next bills. An empty account gets first steps.
- **Apps**: the Bills tab opens on what is still to pay. A bill says where it stands and offers the
  next step first; details, document and dismissed suggestions are folded away.
- **Apps**: upcoming payments fold into one line, all filters and the sort are in one sheet with
  presets for the dates and plain amounts, and the totals leave out transfers between your accounts.
- **Apps**: importing a statement starts with the file. The preview leads with what is new and pairs
  payments you already added by hand.
- **Apps**: accounts, budgets, recurring payments and the forecast show the answer first (balance, what
  is left, what goes out per month, whether the money lasts), with the details below or folded.
- **Apps**: Taxes, Investments and Pillar 3a show the answer first and fold the details, like the web.
- **Bills**: "Find the payment" lists the likely payments first and marks the same amount or creditor.
- **Docker**: the image now runs a new server, written in Go. It is 17 MB to download instead of 125 MB, and needs
  about 30 MB of memory at rest instead of about 80 MB. Your data, settings, sign-ins, API tokens and apps stay as they are:
  update as usual, with a backup first. What is different:
  - The password of a locked-out administrator is reset with `docker exec -it kept /kept reset-password <username>`.
  - The image has no shell, `wget` or `bun`. Remove a health check of your own that calls one of them; the image has its
    own.
  - Do not limit its memory to less than 512 MB: reading a PDF bill takes up to 250 MB for a moment, the first one after an
    update 400 MB. With a read-only file system, give it a `/tmp`.
  - The previous server stays available as `latest-bun`, or `-bun` behind any version. It works on the same data, so
    you can go back to the one of the same version.

### Fixed

- **API**: deleting a link with `DELETE /api/external/v1/links/{linkId}` works without extra headers. It was
  refused with 403.
- Green amounts, account logos and the menu's group titles are easier to read.
- **Import**: a payment you had already added by hand is no longer imported a second time. The preview
  lists what it recognised, and you can keep both when they are different payments. The payment keeps
  its category, note and bill, gets the bank's date and text, and undoing the import brings back what
  you typed.
- **Apps**: a reminder about a budget opens Budgets, one about an old statement opens Import.
- **Backup**: a download manager that first asks about a backup link no longer uses the link up.
- **Two-factor sign-in**: entering an authenticator or recovery code on the web ended in an error
  page, so did "Back to log in". Since 0.3.0 only a passkey, or the apps' own form, got past the
  second step.

## 0.9.0

### Added

- **Pension**: a page that estimates what you will have a month in retirement from AHV, your pension
  fund and pillar 3a, next to what you spend today. Enter a few numbers from your pension certificate,
  then try an earlier age, a lump sum or a buy-in. How it is worked out: [docs/pension.md](docs/pension.md).
- **Change log**: a balance added or deleted by hand can be undone.
- **Forecast**: confirmed recurring payments count, with both ends of a transfer to your own
  savings. A bill or planned payment for the same thing is counted once.
- **Notifications**: an account runs low within 30 days, and in December what still fits into
  pillar 3a. Both are off until you switch them on, also as reminders on the phone.
- **Categories**: after you pick a category for a payment, "Always use it for this payee" files the
  others without a category and the ones to come.
- **Categories**: select several payments and file them at once, undone as one change. A payment
  entered by hand takes a category or follows your rules.
- **Categories**: a starting set in one click while you have none.
- **Payments**: rows in budgets, on the dashboard and in the year review open the payments behind them.
- **Payments**: export what the filters show as CSV.
- **Reports**: a year-end folder (ZIP) for the tax return: tax and deduction reports, balances on
  31 December, pillar 3a contributions and the documents of tagged bills.
- **Accounts**: property, mortgages and loans count in net worth, never in the money to spend.
- **Users**: an administrator can give another user a temporary password. A command on the server
  helps the only administrator who is locked out (README).
- **Change log**: transfers linked by hand, CSV mappings, logos, notification settings and the
  Paperless connection are recorded too.
- **Apps**: share a PDF or a picture from your mail into Kept to add the bill. The additions above
  work in the apps as well.
- **Bills**: a PDF with several payment slips (one full amount and instalments, for example) lets you
  pick the slip a bill is for and add a bill for each of the others without typing. Before, all but
  one were ignored without a word.
- **Bills**: copy buttons for amount, IBAN, reference and message on a bill that is still to pay, and
  what could not be read reliably from the PDF stays visible until it is paid.
- **Change log**: investments and pillar 3a are recorded too, and most of these changes can be undone.
- **Taxes**: a line of the tax office's statement can be edited, and the date is kept while you enter
  several lines.
- **Payments**: the search finds references and IBANs, with or without spaces.
- **Apps**: hide or show amounts with the eye button on the overview.
- **Apps**: tapping a payment opens it, with its category, tax year and transfer.
- **Apps**: choosing between the payment slips of a PDF, editing a line of the tax office's statement
  and past planned payments work as on the web.

### Changed

- **Web app**: a calmer design. A shorter menu with groups, settings by topic, and pages that answer
  the main question first: what needs attention on the dashboard, whether a bill is paid and what to
  do next, which account runs low on the forecast. Details are one click away.
- **Year in review, monthly totals**: payments of archived accounts count in the period they were
  booked in, as they already did in net worth and budgets.
- **Budget alerts** count your share of shared accounts, like the budgets page.
- **Payments**: "Uncategorized" leaves out transfers between your own accounts, like the count on the
  dashboard.
- **Forecast**: a planned payment stops counting once its date has passed and the data of its account
  reaches that date. It stays listed as past until you delete it.

### Fixed

- **Pillar 3a**: the limits for 2027 (CHF 7'373 with a pension fund, CHF 36'864 without). A buy-in
  that leaves part of a chosen gap open warns that the rest cannot be paid later.
- **Taxes**: without the tax office's statement, the PDF report, the assistant connection and the apps
  said the whole amount was still due although your payments covered it. They now go by your payments
  and say so.
- **Recurring payments**: a series is still followed after a price rise of more than 25%, and the rise
  is shown. A 13th salary or a bonus does not change the usual amount. Payments on archived accounts
  are no longer overdue.
- **Budgets and spending by category** leave out transfers to your own accounts that are not linked.
- **Notifications**: no "last imported" notice for accounts that were never imported.
- **Watch folder**: a file that covers several accounts can be dropped into the folder of each of them.
- **Change log**: edited amounts of budgets, planned payments, recurring payments and tax years show
  their currency.
- **Bills**: a PDF shared by several bills stays while the delete of one of them, made through the API
  or an assistant, can still be undone.
- **Apps**: "Blur amounts" now hides them on every screen and in notifications; some sums still showed.
- **Apps**: one reminder per bill and day instead of two when both a background check and a scheduled
  reminder were due.
- **Apps**: a suggested payment says why it needs a look, as on the web, instead of "Several matches".

## 0.8.2

### Fixed

- **Two-factor sign-in**: an account accepts at most 10 wrong authenticator or recovery codes in
  15 minutes, whatever addresses they come from. Further codes are refused until the window ends
  (passkeys keep working), and a completed sign-in resets the count. The count is stored in the
  database, so it survives restarts and is shared between replicas (new migration).
- **Watch folder**: a file whose import was undone, or whose import went with its account, is
  imported again when dropped into the folder instead of being moved to `processed/` untouched.
- **Watch folder**: a file dropped in again while an earlier copy waits in `review/` (for example
  after a review was cancelled) is processed again: imported when nothing holds it back any more,
  otherwise held for review once more. The older copy moves to `processed/`.

## 0.8.1

### Fixed

- **Security**: updates cross-spawn, which the MCP server's SDK depends on, to 7.1.2. It fixes
  one critical and two high advisories (GHSA-ghv9-86vm-4v8m, GHSA-m6qr-m48x-3xhh,
  GHSA-w3gc-668g-rf8f).

### Changed

- **Example data**: the demo seed (`scripts/seed-demo`) also fills in a joint account, an archived
  account, a credit note, a part payment, tax deductions, a budget that goes over, a sell trade, a
  foreign-currency booking and a closed 3a account, so every page has something to show.
- **Sample files**: the project site has a page with a sample QR-bill (PDF and image), a camt.053
  statement and a CSV export to try the bill and import features with.

## 0.8.0

### Added

- **Payments**: a new page lists every payment of every account, credit cards included, newest
  first, with what is coming up (open bills and planned items) above it. Filter by account,
  category, date, amount, direction or text, sort by date, amount, counterparty or account, and
  see money in and out per currency for what the filters match. In the web app, both mobile apps
  (under More), the REST API (`sort` and `order` on `/transactions`, `GET /payments/upcoming`) and
  the MCP server (`list_transactions` sorting, `list_upcoming_payments`).
- **API tokens and MCP connections**: choose what an AI assistant or script must never see. Tick
  groups (amounts, counterparties, account numbers, descriptions, notes) when creating a token, on
  the consent page, or later in settings. Hidden fields are left out of every answer on the MCP
  server and the REST API, an answer says which groups were left out, searches and sorts that would
  reveal them are refused, and permissions that cannot work without a group are refused with it.
  Existing tokens and connections are unchanged.
- **Paperless-ngx**: the periodic sync notices documents that are no longer bills (tag removed,
  left the saved view, or deleted in Paperless). A bill with no payment is deleted, recorded in
  the change log, and not imported again even if the tag returns. A bill with a payment is kept
  and gets a note to check it. Nothing is removed when Paperless fails to answer, and after you
  change the bill source nothing is removed until the documents show up in the new source.

### Fixed

- **Forms**: saving a form on a page with filters or a page number in the address (such as
  "Link as transfer" on the second page of transactions) no longer drops them and blanks the
  panel.

## 0.7.3

### Changed

- **Bills**: payments that may have paid a bill are shown as one card per payment, labelled as a
  payment from your account, with the bills it fits listed beneath it and a link button for each.
  The reason for the match is written out, and two bills with the same creditor and amount are
  pointed out as a probable duplicate. Web only.
- **CSV import**: the column mapping page asks three things in order: which column is what,
  whether an amount without a minus is money received or money spent, and shows the preview.
  File layout, date and number formats, the other columns and the raw file are under
  "More settings", which opens by itself when rows cannot be read.
- **Releases**: the Docker image and both apps are published under the version in `package.json`;
  a release whose tag names another version publishes nothing.

### Fixed

- **CSV import**: a credit card statement that lists purchases without a minus was read as money
  received. For a credit card account the first mapping now reads such amounts as money spent,
  and it picks the currency and merchant columns by name. An account with a saved mapping keeps
  it: choose "Money spent" there once.

## 0.7.2

### Fixed

- **Android app**: the title of every screen was drawn underneath the status bar.

## 0.7.1

### Added

- **Android and iOS apps**: the top-up IBAN (account form, account page, accounts list), "No new
  transactions" (account menu and next to the warning on the dashboard), the website link of
  institutions and accounts, and the reported gain and return of pillar 3a portfolios (update
  values, portfolio rows, value history, and the latest return of each portfolio on the pillar 3a
  screen).

## 0.7.0

### Added

- **MCP server** at `/api/mcp` (`docs/mcp.md`): an assistant that speaks the Model Context
  Protocol can read your data and, if you allow it, create and edit bills, match payments, set
  the category and note of a payment and manage categories and rules. It never changes the
  amount, date or existence of a bank transaction. Connect with an API token or by signing in
  (OAuth): the client opens a consent page where you choose the permissions.
- **Finer permissions for API tokens and connected apps**: separate read permissions for
  balances, budgets, forecast, investments, pillar 3a, taxes and the change log, write permissions
  for bills, matches, payments and categories, and a restriction to chosen accounts next to the
  one to categories. They apply to the external API as well.
- **Change log** (Settings → Change log): every change with who made it (you on the web, the app,
  an API token, an assistant, or Kept itself) and the values before and after. Changes to bills,
  matches, payment categories and notes, categories and rules can be reverted one by one, or all
  changes of one connection at once. A revert is refused when the data has changed since.
- **Connected apps** on the API tokens page: rename or revoke what you connected by signing in.
- **Top-up IBAN** for accounts without an IBAN of their own (e-money and card accounts): the
  IBAN you send money to when you top the account up, shown as such and not as the account's
  IBAN. A payment to it from another of your accounts is recognised as a transfer and linked to
  the credit on that account, or creates it when the account is filled from transfers. Web only
  for now; the apps keep the value when they edit an account.
- **"No new transactions"** on an account (account menu, and next to the warning on the
  dashboard): confirms that the account is up to date although there was nothing to import, for
  banks that issue no statement for a period without transactions. It quiets the "last import"
  warnings and the notification like an import does. Web only for now.
- **Sign in to the apps through the browser**: the apps open your server's login page in the
  system browser, where passkeys and password managers work as on the web, and you confirm there
  that the app may sign in. The password form stays.
- **Reported gain and return of pillar 3a portfolios**: the update values dialog takes the gain
  (CHF) and return (%) the provider reports next to the value. The account page shows them, the
  pillar 3a page charts each portfolio's return over time, and the MCP tool `get_pillar3a`
  returns them.
- **Website link** on institutions and accounts: an icon on the accounts list and the account
  page opens the account's portal, or the institution's when the account has none.
- **Why a bill suggestion is ambiguous**: a suggestion marked "Several matches" says whether the
  payment is also suggested for other bills, the bill has other suggested payments, or the payment
  went to a different account than the bill names ("Different account"). On the bills page the
  badge narrows the list to the competing matches.

### Changed

- A bill deleted through the API or by an assistant keeps its uploaded document for 30 days, so
  reverting the delete brings the document back.

### Fixed

- The CSV mapping step lays out row by row, so the preview of a wide file is no longer cut off.
- The forecast and net worth charts no longer draw their fill past the bottom of the chart when
  the axis does not start at zero.

- Bill matching: a payment of twice the open amount was suggested twice and never confirmed
  automatically; a bill stayed "paid" in an integration after its payment was deleted; payments
  up to five days before the matching window were not considered.

## 0.6.0

### Upgrading from 0.5.0

- **Set `ORIGIN` when Kept is reached over plain HTTP without a reverse proxy.** The server now
  assumes HTTPS unless `ORIGIN` says otherwise, and rejects logins and form posts from any other
  origin. Behind a reverse proxy `ORIGIN` was already required.
- **An empty `ORIGIN` is now an error** and stops the server at startup. Unset it or give a full
  `http://` or `https://` URL.
- `IDLE_TIMEOUT` is now `CONNECTION_IDLE_TIMEOUT`.
- On SIGTERM the server now waits for requests in flight (up to `SHUTDOWN_TIMEOUT`, 30 seconds by
  default) before it closes the database. Give the container at least that long to stop, or lower
  `SHUTDOWN_TIMEOUT`.

### Added

- **Apps for Android and iOS** (`mobile/`): native apps with the features of the web, for a server
  you host yourself. You enter the address of your server, then sign in with your Kept username
  and password (plus an authenticator or recovery code with two-step verification). The apps can
  remind you of bills that are due, budgets that are used up and accounts without a recent
  import; there is no push service, the app asks your server in the background. The Android APK
  is attached to the release once signing is set up; iOS is in TestFlight testing.
- **App API** under `/api/app/v1` for the apps (`docs/app-api.md`): sign-in with a bearer session,
  the data and actions of the pages the apps show, and `GET /reminders`. Nothing to configure;
  signing out or changing the password on the web ends the app's session.
- **Copy a CSV mapping from another account**: the column-mapping page offers the mappings saved
  for your other accounts. Applying one fills the form (with this account's currency as the
  default) and the preview checks it against the file before it is saved for this account.

### Changed

- Kept runs on SvelteKit 3 and the official `@sveltejs/adapter-bun`, which replaces the
  unmaintained `svelte-adapter-bun`.

## 0.5.0

### Upgrading from 0.4.0

- **Reverse proxies and CDNs must not cache `/sw.js` or `/workbox-*.js`.** Kept sends
  `Cache-Control: no-cache` for them; a proxy that caches them anyway keeps browsers on an old
  version after an upgrade.

### Added

- Installable app (PWA): a service worker precaches the static, content-hashed assets so the app
  loads faster, shows an offline page when the server cannot be reached, and offers to reload
  when a new version is available. Pages, data, documents and API responses are never cached in
  the browser.
- **camt.054 import** (debit/credit notifications, `.001.02`/`.04`/`.08` and later). A booking
  gets the same id as in camt.053, so a notification and a later statement never duplicate it.
  Notifications carry no balances; none are invented.
- **SWIFT MT940 import** (`.sta`, `.mt940`, `.txt`): multi-statement files, `:60F:`/`:60M:` and
  `:62F:`/`:62M:` balances, `:61:` with or without entry date and funds code, reversals (RC/RD),
  structured `:86:` (`?20`-`?29`, `?31`-`?33`, SEPA keywords such as EREF+/SVWZ+/IBAN+) and free
  text. Latin-1/windows-1252 files are decoded like CSV. The watch folder picks both formats up.

### Changed

- When a file holds several statements of one account whose closing balances share a date (also
  camt.053), the closing balance of the one later in the file is used. Pages of a multi-page MT940
  statement are merged by account number when they have no IBAN, and identical bookings on both
  sides of a page break are both imported.

## 0.4.0

### Upgrading from 0.3.0

- **Back up `kept.db` first.** Migrations 0017–0031 run automatically on the first start, in one
  transaction (a failure leaves the database as it was). Two of them rewrite existing rows.
- **Finish or cancel open imports before upgrading.** Uploads waiting for confirmation now live in
  the database and blob store; previews started on 0.3.0 are not carried over.
- **Tax payments may move to a different deduction year.** Outflows mapped to a deduction that
  have no matching line on the tax statement are reclassified. The tax year page lists the moved
  payments and lets you undo or dismiss the change.
- **Email notifications are limited to administrators.** Users have no verified address yet, so
  a member's existing email channel now fails with "limited to administrators". Use ntfy or a
  webhook instead.
- **Members can no longer reach private network addresses** (webhooks, ntfy, Paperless) unless
  you set `KEPT_ALLOW_PRIVATE_NETWORK=true`. Administrators still can.
  `KEPT_NOTIFY_BLOCK_PRIVATE=true` blocks them for everyone.
- **`KEPT_SECRET_KEY` is required by every built server**, not only with `NODE_ENV=production`.
  The Docker image already required it; `bun run start` without it now refuses to start. Use
  `KEPT_ALLOW_INSECURE_KEY=true` only for throwaway local runs.
- **Stored tokens that cannot be decrypted** (for example after changing the key) are now flagged
  as needing re-entry in settings instead of failing on use.
- **Admin actions ask for your password** (and second factor, when enabled) and are recorded in
  an audit log.
- SQLite migrations moved from `drizzle/` to `drizzle/sqlite/`. Only relevant if you run Kept
  from source with your own paths; already applied migrations are recognised.

### Added

- Investments: securities, trades, holdings valuation, stock splits, and daily prices and FX
  rates from Yahoo Finance.
- Pillar 3a: portfolios, values and contributions, yearly limits and buy-in rules, overview page
  and tax summary.
- Transfers between own accounts, linked on import and manual entry, with mirrored transactions.
- Liquidity: notice periods, liquid cash and invested totals.
- PostgreSQL (17+) as an alternative to SQLite, via `DATABASE_URL`, and S3-compatible blob
  storage via `KEPT_STORAGE=s3`.
- Several instances can share one PostgreSQL database: scheduled jobs and cleanups run on one
  instance, and every instance shuts down gracefully.
- Security headers and a content security policy; app error pages.
- External API for companion apps: scoped, revocable tokens (Settings → API tokens) with read
  access to bills, transactions, categories, recurring payments and accounts, and links back to
  bills and transactions. See `docs/external-api.md`.
- Warning about lost edits before undoing an import.

### Fixed

- Bills: editing a payment can no longer over-allocate it, and removed allocations are not
  re-added by automatic matching.
- Pillar 3a: late payments capped per year, refunds subtracted, portfolios not counted twice.
- Imports: confirm re-checks the preview under the ledger lock; inbox imports match bills again;
  expired uploads are cleaned up reliably.
- Outgoing requests: private-address checks cannot be bypassed through DNS, and saved tokens are
  not sent to a changed host.
- Login throttling per username and per client (IPv6 by /64), without hard-locking a username.
- Many concurrency fixes around bills, transfers, categories and notification settings.

### New environment variables

`DATABASE_URL`, `KEPT_DB_POOL_MAX`, `KEPT_DB_PREPARE`, `KEPT_DB_STATEMENT_TIMEOUT_MS`,
`KEPT_DB_TRANSACTION_TIMEOUT_MS`, `KEPT_DB_APPLICATION_NAME`, `KEPT_STORAGE`, `KEPT_STORAGE_DIR`,
`KEPT_S3_*`, `KEPT_ALLOW_PRIVATE_NETWORK`, `KEPT_ALLOW_INSECURE_KEY`.
See the README for details.
