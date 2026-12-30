/**
 * How the audit log is shown: one sentence per action, a label per field, and
 * the formatting of before / after values. Client-safe (no server imports);
 * `changes.test.ts` fails when an action has no label.
 */
import { ACCOUNT_TYPE_LABELS } from "$lib/account-types";
import { API_SCOPE_LABELS, HIDDEN_FIELD_LABELS } from "$lib/api-tokens";
import { HEALTH_COVERAGE_LABELS, HEALTH_PAYER_LABELS } from "$lib/health-types";
import {
  SECURITY_KIND_LABELS,
  TRADE_SIDE_LABELS,
} from "$lib/investment-labels";
import { formatShare, type Minor } from "$lib/money";
import { PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
import {
  PILLAR_3A_DEDUCTION_LABELS,
  PORTFOLIO_CLOSE_REASON_LABELS,
} from "$lib/pillar-3a-types";
import type { Fixed8 } from "$lib/quantity";
import { DEDUCTION_LABELS } from "$lib/tax-deductions";

export const ACTION_LABELS: Record<string, string> = {
  "bill.create": "Created a bill",
  "bill.update": "Edited a bill",
  "bill.cancel": "Cancelled a bill",
  "bill.uncancel": "Restored a cancelled bill",
  "bill.delete": "Deleted a bill",
  "allocation.create": "Linked a payment to a bill",
  "allocation.auto_match": "Linked a payment to a bill automatically",
  "allocation.delete": "Unlinked a payment from a bill",
  "match_dismissal.create": "Dismissed a suggested link",
  "match_dismissal.delete": "Restored a dismissed suggestion",
  "transaction.create": "Added a payment",
  "transaction.update": "Edited a payment",
  "transaction.delete": "Deleted a payment",
  "transaction.categorize": "Set the category of several payments",
  "receipt.create": "Added a receipt",
  "receipt.delete": "Removed a receipt",
  "transaction.split": "Split a payment",
  "category.create": "Created a category",
  "category.update": "Edited a category",
  "category.delete": "Deleted a category",
  "category_rule.create": "Created a category rule",
  "category_rule.update": "Edited a category rule",
  "category_rule.delete": "Deleted a category rule",
  "category_rule.apply": "Applied category rules to payments",
  "account.create": "Created an account",
  "account.update": "Edited an account",
  "account.archive": "Archived an account",
  "account.unarchive": "Unarchived an account",
  "account.check": "Confirmed an account has no new transactions",
  "account.delete": "Deleted an account",
  "institution.create": "Created a bank or provider",
  "institution.update": "Edited a bank or provider",
  "institution.delete": "Deleted a bank or provider",
  "snapshot.create": "Recorded a balance",
  "snapshot.delete": "Deleted a recorded balance",
  "budget.create": "Created a budget",
  "budget.update": "Edited a budget",
  "budget.delete": "Deleted a budget",
  "planned_item.create": "Added a planned item",
  "planned_item.update": "Edited a planned item",
  "planned_item.delete": "Deleted a planned item",
  "forecast_setting.update": "Changed a forecast setting",
  "savings_goal.create": "Added a savings goal",
  "savings_goal.update": "Edited a savings goal",
  "savings_goal.delete": "Deleted a savings goal",
  "recurring_series.update": "Edited a recurring payment",
  "tax_year.create": "Added a tax year",
  "tax_year.update": "Edited a tax year",
  "tax_year.delete": "Deleted a tax year",
  "tax_credit.create": "Added a tax office credit",
  "tax_credit.update": "Edited a tax office credit",
  "tax_credit.delete": "Deleted a tax office credit",
  "deduction_mapping.update": "Changed a tax deduction mapping",
  "preference.update": "Changed preferences",
  "import.confirm": "Confirmed an import",
  "import.undo": "Undid an import",
  "external_link.create": "Added a link",
  "external_link.update": "Edited a link",
  "external_link.delete": "Removed a link",
  "security.create": "Added a security",
  "security.update": "Edited a security",
  "security.delete": "Deleted a security",
  "trade.create": "Added a trade",
  "trade.update": "Edited a trade",
  "trade.delete": "Deleted a trade",
  "security_price.create": "Entered a price",
  "security_price.update": "Changed a price",
  "security_price.delete": "Deleted a price",
  "market_data_setting.update": "Changed the market data setting",
  "portfolio.create": "Added a portfolio",
  "portfolio.update": "Edited a portfolio",
  "portfolio.close": "Closed a portfolio",
  "portfolio.reopen": "Reopened a portfolio",
  "portfolio.delete": "Deleted a portfolio",
  "portfolio_value.create": "Entered a portfolio value",
  "portfolio_value.update": "Changed a portfolio value",
  "portfolio_value.delete": "Deleted a portfolio value",
  "pillar3a_contribution.create": "Added a 3a contribution",
  "pillar3a_contribution.annotate": "Set the details of a 3a payment",
  "pillar3a_contribution.update": "Edited a 3a contribution",
  "pillar3a_contribution.delete": "Deleted a 3a contribution",
  "pillar3a_year.update": "Changed a 3a year setting",
  "pension_certificate.create": "Added a pension certificate",
  "pension_certificate.update": "Edited a pension certificate",
  "pension_certificate.delete": "Deleted a pension certificate",
  "pension_profile.update": "Changed the pension details",
  "health_person.create": "Added a person to the health costs",
  "health_person.update": "Edited a person of the health costs",
  "health_person.delete": "Deleted a person of the health costs",
  "health_cost.create": "Added a health cost",
  "health_cost.update": "Edited a health cost",
  "health_cost.delete": "Deleted a health cost",
  "notification_setting.update": "Changed notification settings",
  "notification_channel.create": "Set up a notification channel",
  "notification_channel.update": "Changed a notification channel",
  "notification_channel.delete": "Removed a notification channel",
  "transfer.create": "Linked two payments as a transfer",
  "transfer.delete": "Unlinked a transfer",
  "csv_profile.create": "Saved a CSV column mapping",
  "csv_profile.update": "Changed a CSV column mapping",
  "csv_profile.delete": "Removed a CSV column mapping",
  "integration.create": "Connected an integration",
  "integration.update": "Changed an integration",
  "integration.delete": "Disconnected an integration",
  "payment_file.create": "Created a payment file",
  "payment_file.delete": "Discarded a payment file",
  "session.create": "Signed in",
  "session.refuse": "Failed sign-in",
  "session.delete": "Signed out",
  "password.update": "Changed the password",
  "password.reset": "Reset the password",
  "two_factor.enable": "Turned on the authenticator app",
  "two_factor.disable": "Turned off the authenticator app",
  "two_factor.renew_codes": "Made new recovery codes",
  "two_factor.use_code": "Used a recovery code",
  "two_factor.reset": "Removed all second factors",
  "passkey.create": "Added a passkey",
  "passkey.update": "Renamed a passkey",
  "passkey.delete": "Removed a passkey",
  "api_token.create": "Created an API token",
  "api_token.update": "Changed an API token",
  "api_token.revoke": "Revoked an API token",
  "mcp_connection.allow": "Allowed an app to connect",
  "mcp_connection.create": "Connected an app",
  "mcp_connection.update": "Changed a connected app",
  "mcp_connection.revoke": "Disconnected an app",
  "calendar_link.create": "Created a calendar link",
  "calendar_link.update": "Changed a calendar link",
  "calendar_link.delete": "Removed a calendar link",
  "user.create": "Created a user",
  "user.delete": "Deleted a user",
  "user.reset_two_factor": "Removed a user's second factors",
  "user.reset_password": "Reset a user's password",
  "backup.create_link": "Asked for a backup download",
  "backup.download": "Downloaded a backup",
  "admin_check.fail": "Failed to confirm an administrator action",
  "admin_check.limit": "Failed too often to confirm an administrator action",
};

/** Falls back to the raw action so a new one is readable (and the test fails) rather than blank. */
export function actionLabel(action: string): string {
  return ACTION_LABELS[action] ?? action;
}

/** Entity types for the filter, singular for a row and plural for the menu. */
export const ENTITY_LABELS: Record<string, { one: string; many: string }> = {
  bill: { one: "Bill", many: "Bills" },
  allocation: { one: "Bill payment", many: "Bill payments" },
  match_dismissal: {
    one: "Dismissed suggestion",
    many: "Dismissed suggestions",
  },
  transaction: { one: "Payment", many: "Payments" },
  receipt: { one: "Receipt", many: "Receipts" },
  category: { one: "Category", many: "Categories" },
  category_rule: { one: "Category rule", many: "Category rules" },
  account: { one: "Account", many: "Accounts" },
  institution: { one: "Bank or provider", many: "Banks and providers" },
  snapshot: { one: "Balance", many: "Balances" },
  budget: { one: "Budget", many: "Budgets" },
  planned_item: { one: "Planned item", many: "Planned items" },
  forecast_setting: { one: "Forecast setting", many: "Forecast settings" },
  savings_goal: { one: "Savings goal", many: "Savings goals" },
  recurring_series: { one: "Recurring payment", many: "Recurring payments" },
  tax_year: { one: "Tax year", many: "Tax years" },
  tax_credit: { one: "Tax office credit", many: "Tax office credits" },
  deduction_mapping: { one: "Deduction mapping", many: "Deduction mappings" },
  preference: { one: "Preferences", many: "Preferences" },
  import: { one: "Import", many: "Imports" },
  external_link: { one: "Link", many: "Links" },
  security: { one: "Security", many: "Securities" },
  trade: { one: "Trade", many: "Trades" },
  security_price: { one: "Price", many: "Prices" },
  market_data_setting: {
    one: "Market data setting",
    many: "Market data settings",
  },
  portfolio: { one: "Portfolio", many: "Portfolios" },
  portfolio_value: { one: "Portfolio value", many: "Portfolio values" },
  pillar3a_contribution: {
    one: "3a contribution",
    many: "3a contributions",
  },
  pillar3a_year: { one: "3a year setting", many: "3a year settings" },
  pension_certificate: {
    one: "Pension certificate",
    many: "Pension certificates",
  },
  pension_profile: { one: "Pension details", many: "Pension details" },
  health_person: { one: "Insured person", many: "Insured people" },
  health_cost: { one: "Health cost", many: "Health costs" },
  notification_setting: {
    one: "Notification setting",
    many: "Notification settings",
  },
  notification_channel: {
    one: "Notification channel",
    many: "Notification channels",
  },
  transfer: { one: "Transfer", many: "Transfers" },
  csv_profile: { one: "CSV column mapping", many: "CSV column mappings" },
  integration: { one: "Integration", many: "Integrations" },
  payment_file: { one: "Payment file", many: "Payment files" },
  session: { one: "Sign-in", many: "Sign-ins" },
  password: { one: "Password", many: "Password" },
  two_factor: { one: "Two-step verification", many: "Two-step verification" },
  passkey: { one: "Passkey", many: "Passkeys" },
  api_token: { one: "API token", many: "API tokens" },
  mcp_connection: { one: "Connected app", many: "Connected apps" },
  calendar_link: { one: "Calendar link", many: "Calendar links" },
  user: { one: "User", many: "Users" },
  backup: { one: "Backup", many: "Backups" },
  admin_check: {
    one: "Administrator confirmation",
    many: "Administrator confirmations",
  },
};

/** The entity types about signing in, keys and users; the rest is financial data. */
export const SECURITY_TYPES: ReadonlySet<string> = new Set([
  "session",
  "password",
  "two_factor",
  "passkey",
  "api_token",
  "mcp_connection",
  "calendar_link",
  "user",
  "backup",
  "admin_check",
]);

/** What was done, for the filter. */
export const OP_LABELS = {
  create: "Added",
  update: "Edited",
  delete: "Removed",
  other: "Other",
} as const;

export function entityLabel(type: string): string {
  return ENTITY_LABELS[type]?.one ?? humanize(type);
}

export const ACTOR_KIND_LABELS = {
  web: "You (web)",
  app: "App",
  api: "API token",
  mcp: "Assistant (MCP)",
  admin: "Administrator",
  system: "System",
} as const;

/** The actor menu: `all`, then one entry per kind. */
export const ACTOR_FILTER_LABELS = {
  web: "Me (web)",
  mcp: "Assistant (MCP)",
  api: "API tokens",
  app: "Mobile app",
  admin: "Administrator",
  system: "System",
} as const;

export interface ActorLike {
  kind: string;
  label: string | null;
}

/** "You (web)", "Assistant (MCP): Claude Code" and so on. */
export function actorText(actor: ActorLike): string {
  const base =
    (ACTOR_KIND_LABELS as Record<string, string>)[actor.kind] ?? actor.kind;
  return actor.label ? `${base}: ${actor.label}` : base;
}

/** Who made an entry. A failed sign-in was not necessarily the owner. */
export function whoText(entry: { action: string; actor: ActorLike }): string {
  if (entry.action !== "session.refuse") return actorText(entry.actor);
  return entry.actor.kind === "app" ? "Someone (app)" : "Someone (web)";
}

/** `camelCase` or `snake_case` as a sentence start: "creditorName" -> "Creditor name". */
export function humanize(key: string): string {
  const words = key
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/_/g, " ")
    .toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export const FIELD_LABELS: Record<string, string> = {
  billDueEnabled: "Bill due soon",
  billDueDays: "Days before the due date",
  billOverdueEnabled: "Bill overdue",
  budgetEnabled: "Budget reached",
  budgetPercent: "Budget share in percent",
  staleImportEnabled: "No recent import",
  staleImportDays: "Days without an import",
  lowBalanceEnabled: "Account runs low",
  pillar3aEnabled: "Pillar 3a reminder",
  cancelByEnabled: "Cancellation deadline",
  cancelByDays: "Days before the last day to cancel",
  sendsMessages: "Send messages",
  kind: "Kind",
  creditorName: "From",
  creditorIban: "IBAN to pay to",
  creditorStreet: "Street",
  creditorHouseNumber: "House number",
  creditorPostalCode: "Postal code",
  creditorTown: "Town",
  creditorCountry: "Country",
  messageId: "File number",
  executionDate: "Payment date",
  debtorName: "Your name in the file",
  count: "Number of payments",
  items: "Bills",
  amount: "Amount",
  currency: "Currency",
  issueDate: "Issue date",
  dueDate: "Due date",
  reference: "Payment reference",
  referenceType: "Reference type",
  message: "Message",
  invoiceNumber: "Invoice number",
  cancelled: "Cancelled",
  documentId: "Attached document",
  fileItems: "Payment files",
  expectedAccountId: "Expected account",
  notes: "Notes",
  note: "Note",
  taxYear: "Tax year",
  deductionYear: "Deduction year",
  deductionExcluded: "Excluded from deductions",
  externalSource: "External source",
  externalRef: "External reference",
  externalUrl: "External link",
  extraction: "Extracted data",
  createdAt: "Created",
  billId: "Bill",
  transactionId: "Payment",
  origin: "Linked",
  name: "Name",
  parentId: "Parent category",
  color: "Colour",
  icon: "Icon",
  categoryId: "Category",
  accountId: "Account",
  priority: "Priority",
  counterpartyContains: "Payee or payer contains",
  descriptionContains: "Description contains",
  counterpartyIban: "Their IBAN",
  amountSign: "Direction",
  type: "Type",
  iban: "IBAN",
  institutionId: "Bank or provider",
  contractNumber: "Contract number",
  websiteUrl: "Website",
  depositIban: "Deposit or top-up IBAN",
  openingBalance: "Opening balance",
  openingDate: "Opening date",
  noticeMonths: "Notice period (months)",
  freeWithdrawal: "Free withdrawal",
  freeWithdrawalPeriod: "Free withdrawal period",
  fillFromTransfers: "Fill from transfers",
  tradesMoveCash: "Trades move cash",
  archived: "Archived",
  sortOrder: "Sort order",
  shareBps: "Ownership share",
  sharedWith: "Shared with",
  transactionCount: "Payments in it",
  date: "Date",
  label: "Label",
  bookingDate: "Booking date",
  valueDate: "Value date",
  description: "Description",
  counterpartyName: "Payee or payer",
  threshold: "Low balance warning",
  target: "Target amount",
  targetDate: "Target date",
  defaultPayment: "Default account for bills",
  status: "Status",
  cadence: "Cadence",
  cancelBy: "Cancel by",
  authority: "Tax office",
  assessedTotal: "Assessed total",
  year: "Year",
  deductionType: "Deduction type",
  source: "Source",
  url: "Link",
  linkedType: "Linked to",
  linkedId: "Linked record",
  locale: "Language and format",
  blurAmounts: "Blur amounts",
  defaultCurrency: "Default currency",
  ibanDisplay: "IBAN display",
  pageSize: "Payments per page",
  investmentCashLiquid: "Count investment cash as available",
  childIds: "Subcategories",
  parts: "Parts",
  splitIds: "Parts of split payments",
  transactionIds: "Payments",
  deductionMappings: "Tax deduction mappings",
  categorized: "Payments categorized",
  tooLarge: "Too large to restore",
  securityId: "Security",
  securityCurrency: "Price currency",
  side: "Side",
  quantity: "Quantity",
  splitNew: "New shares",
  splitOld: "Old shares",
  price: "Price",
  prices: "Prices entered by hand",
  fees: "Fees",
  isin: "ISIN",
  symbol: "Symbol",
  enabled: "Market data",
  portfolioId: "Portfolio",
  number: "Number",
  strategy: "Strategy",
  depositReference: "Payment reference",
  openedOn: "Opened on",
  closedOn: "Closed on",
  closeReason: "Reason for closing",
  gain: "Gain",
  gainBps: "Return",
  gapYears: "Gap years",
  deduction: "Deduction",
  earnedIncome: "Earned income",
  asOf: "As of",
  savings: "Savings",
  projected: "Projected at 65",
  interestBps: "Projection interest",
  yearlyPension: "Yearly pension at 65",
  maxBuyIn: "Maximum buy-in",
  homeWithdrawal: "Withdrawn for a home",
  early: "Retiring earlier",
  birthMonth: "Birth month",
  ahvSource: "AHV pension",
  ahvMonthly: "AHV a month",
  ahvIncome: "Average yearly income",
  ahvMissingYears: "Missing contribution years",
  monthlySpending: "Monthly spending",
  personId: "Person",
  birthYear: "Year of birth",
  franchises: "Franchise",
  treatmentDate: "Treated on",
  provider: "Treated by",
  coverage: "Insurance",
  payer: "Who pays the bill",
  submittedOn: "Sent to the insurer",
  franchisePart: "Franchise",
  coPayment: "Co-payment",
  notCovered: "Not covered",
  refundTransactionId: "Refund",
  refunded: "Refunded outside of Kept",
  canton: "Canton",
  married: "Married",
  outTransactionId: "Money out",
  inTransactionId: "Money in",
  fromAccountId: "From account",
  toAccountId: "To account",
  method: "How",
  logoVersion: "Logo",
  profile: "Columns",
  syncEnabled: "Sync",
  allowInsecureTls: "Accept an untrusted certificate",
  billSource: "Bill source",
  fieldMapping: "Custom field mapping",
  addressChanged: "Address changed",
  tokenChanged: "Access token changed",
  webhookSecretRotated: "New webhook secret",
  documentsReset: "Document links reset",
  signInMethod: "With",
  refused: "What was wrong",
  prefix: "Starts with",
  scopes: "Permissions",
  categoryIds: "Only these categories",
  accountIds: "Only these accounts",
  hiddenFields: "Hidden from it",
  expiresAt: "Expires",
  reason: "Reason",
  role: "Role",
  outcome: "Outcome",
  showAmounts: "Shows amounts",
};

export function fieldLabel(key: string): string {
  return FIELD_LABELS[key] ?? humanize(key);
}

/** Bookkeeping that means nothing to the person reading the log. */
const INTERNAL_FIELDS: ReadonlySet<string> = new Set([
  "seq",
  "byCategory",
  "ofAmount",
]);

/** Kept on both sides of an edit, changed or not, for reading its other values. */
const CONTEXT_FIELDS: ReadonlySet<string> = new Set([
  "accountId",
  "currency",
  "securityCurrency",
]);

/** Fields holding minor units; the currency comes from the same record. */
export const MONEY_FIELDS: ReadonlySet<string> = new Set([
  "amount",
  "target",
  "openingBalance",
  "freeWithdrawal",
  "threshold",
  "assessedTotal",
  "fees",
  "gain",
  "earnedIncome",
  "savings",
  "projected",
  "yearlyPension",
  "maxBuyIn",
  "homeWithdrawal",
  "ahvMonthly",
  "ahvIncome",
  "monthlySpending",
  "franchisePart",
  "coPayment",
  "notCovered",
]);

/** Fields holding numbers scaled by 1e8 (see quantity.ts). */
const FIXED_FIELDS: ReadonlySet<string> = new Set(["quantity", "price"]);

const IBAN_FIELDS: ReadonlySet<string> = new Set([
  "iban",
  "creditorIban",
  "depositIban",
  "counterpartyIban",
]);

/** Text values that are one of a fixed set: shown as a word, not as `snake_case`. */
const ENUM_FIELDS: ReadonlySet<string> = new Set([
  "kind",
  "type",
  "status",
  "origin",
  "cadence",
  "amountSign",
  "referenceType",
  "source",
  "linkedType",
  "deductionType",
  "freeWithdrawalPeriod",
  "side",
  "closeReason",
  "deduction",
  "method",
]);

/** Stored values that stay unclear when only capitalised. */
const VALUE_LABELS: Record<string, Record<string, string>> = {
  origin: { auto: "Automatically", user: "By hand" },
  referenceType: {
    QRR: "QR reference",
    SCOR: "Creditor reference",
    NON: "None",
  },
  amountSign: { income: "Money in", expense: "Money out" },
  kind: { expense: "Spending", buy_in: "Buy-in", ...SECURITY_KIND_LABELS },
  side: TRADE_SIDE_LABELS,
  closeReason: PORTFOLIO_CLOSE_REASON_LABELS,
  deduction: PILLAR_3A_DEDUCTION_LABELS,
  ahvSource: { amount: "Typed in", estimate: "Estimated", none: "None" },
  method: {
    paired: "Automatically",
    mirrored: "Copied payment",
    manual: "By hand",
  },
  type: ACCOUNT_TYPE_LABELS,
  coverage: HEALTH_COVERAGE_LABELS,
  payer: HEALTH_PAYER_LABELS,
  deductionType: DEDUCTION_LABELS,
  source: { manual: "By hand", mirror: "Copied from a transfer" },
  linkedType: { transaction: "Payment" },
  signInMethod: {
    password: "Password",
    code: "Password and code",
    passkey: "Passkey",
    browser: "Approved in the browser",
    setup: "First start",
  },
  refused: {
    password: "Password",
    code: "Code, after the right password",
    passkey: "Passkey, after the right password",
  },
  scopes: API_SCOPE_LABELS,
  hiddenFields: Object.fromEntries(
    Object.entries(HIDDEN_FIELD_LABELS).map(([k, v]) => [k, v.title]),
  ),
  reason: {
    client: "The app signed out",
    reused: "A key it had used up came back, which can mean it was copied",
    password: "Wrong password",
    code: "Wrong code",
  },
  role: { admin: "Administrator", member: "Member" },
  outcome: { started: "Started", failed: "Failed" },
  ibanDisplay: {
    full: "In full",
    masked: "Start and last 4 characters",
    hidden: "Never",
  },
  locale: {
    "en-GB": "English (UK)",
    "de-CH": "Deutsch (Schweiz)",
    "de-DE": "Deutsch (Deutschland)",
    "fr-CH": "Français (Suisse)",
    "en-US": "English (US)",
  },
};

export interface ChangeReferencesLike {
  categories: Record<string, string>;
  accounts: Record<string, { name: string; currency: string }>;
  bills: Record<string, { name: string | null; currency: string }>;
  institutions: Record<string, string>;
  transactions: Record<
    string,
    { name: string | null; bookingDate: string; currency: string }
  >;
  securities: Record<string, string>;
  portfolios: Record<string, string>;
  /** Missing in an answer of an older server. */
  people?: Record<string, string>;
}

export interface Formatters {
  amount(value: Minor, currency: string): string;
  quantity(value: Fixed8): string;
  date(iso: string): string;
  dateTime(ms: number): string;
  /** The display form of an IBAN, or null when the user hides them. */
  iban(iban: string): string | null;
}

export interface FormatContext extends Formatters {
  refs: ChangeReferencesLike;
}

export const EMPTY = "–";

const ISO_DATE = /^\d{4}-\d{2}-\d{2}$/;
const MAX_TEXT = 240;

function clip(text: string): string {
  return text.length > MAX_TEXT ? `${text.slice(0, MAX_TEXT - 1)}…` : text;
}

function isTruncated(value: unknown): value is { count: number } {
  return (
    typeof value === "object" &&
    value !== null &&
    (value as { truncated?: unknown }).truncated === true &&
    typeof (value as { count?: unknown }).count === "number"
  );
}

/** What a reference field points at, by name; "(deleted)" when the record is gone. */
function reference(
  field: string,
  id: string,
  { refs, date }: FormatContext,
): string | null {
  switch (field) {
    case "categoryId":
    case "parentId":
      return refs.categories[id] ?? "Deleted category";
    case "accountId":
    case "expectedAccountId":
    case "fromAccountId":
    case "toAccountId":
      return refs.accounts[id]?.name ?? "Deleted account";
    case "institutionId":
      return refs.institutions[id] ?? "Deleted bank or provider";
    case "securityId":
      return refs.securities[id] ?? "Deleted security";
    case "portfolioId":
      return refs.portfolios[id] ?? "Deleted portfolio";
    case "personId":
      return refs.people?.[id] ?? "Deleted person";
    case "billId": {
      const bill = refs.bills[id];
      return bill ? (bill.name ?? "Unnamed bill") : "Deleted bill";
    }
    case "transactionId":
    case "outTransactionId":
    case "inTransactionId":
    case "refundTransactionId": {
      const tx = refs.transactions[id];
      if (!tx) return "Deleted payment";
      const booked = date(tx.bookingDate);
      return tx.name ? `${tx.name}, ${booked}` : booked;
    }
    default:
      return null;
  }
}

/** Entities whose amounts are always francs. */
const CHF_ENTITIES: ReadonlySet<string> = new Set([
  "portfolio_value",
  "pillar3a_contribution",
  "pillar3a_year",
  "pension_certificate",
  "pension_profile",
  "health_person",
  "health_cost",
]);

/**
 * The currency an amount in `snapshot` is in: its own `currency`, else the
 * currency of the account, bill or payment it points at, else of the entity.
 */
export function currencyOf(
  snapshots: readonly (Record<string, unknown> | null)[],
  entity: { type: string; id: string },
  refs: ChangeReferencesLike,
): string | null {
  for (const s of snapshots) {
    if (typeof s?.currency === "string") return s.currency;
  }
  for (const s of snapshots) {
    if (!s) continue;
    for (const key of ["accountId", "expectedAccountId"]) {
      const v = s[key];
      if (typeof v === "string" && refs.accounts[v]) {
        return refs.accounts[v].currency;
      }
    }
    if (typeof s.billId === "string" && refs.bills[s.billId]) {
      return refs.bills[s.billId]!.currency;
    }
    if (
      typeof s.transactionId === "string" &&
      refs.transactions[s.transactionId]
    ) {
      return refs.transactions[s.transactionId]!.currency;
    }
  }
  if (entity.type === "account")
    return refs.accounts[entity.id]?.currency ?? null;
  if (entity.type === "bill") return refs.bills[entity.id]?.currency ?? null;
  if (entity.type === "transaction") {
    return refs.transactions[entity.id]?.currency ?? null;
  }
  if (CHF_ENTITIES.has(entity.type)) return PILLAR_3A_CURRENCY;
  return null;
}

/**
 * One before / after value as text. Amounts go through `amount` (minor units
 * and a currency, never a float); when the currency cannot be told the number
 * is shown as it is stored. Unknown shapes fall back to plain text or JSON.
 */
export function formatChangeValue(
  field: string,
  value: unknown,
  ctx: FormatContext,
  currency: string | null,
): string {
  if (value === null || value === undefined || value === "") return EMPTY;
  // Stored settings that say nothing when written out.
  if (field === "logoVersion") return "Image";
  if (field === "profile") return "Column settings";
  if (field === "fieldMapping") return "Custom fields";
  if (field === "billSource") {
    const source = value as { kind?: unknown; label?: unknown };
    const kind = source.kind === "tag" ? "Tag" : "Saved view";
    return clip(`${kind} ${String(source.label ?? "")}`.trim());
  }
  if (isTruncated(value)) {
    return `${value.count} ${value.count === 1 ? "item" : "items"}`;
  }
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (typeof value === "number") {
    if (MONEY_FIELDS.has(field) && Number.isInteger(value)) {
      return currency
        ? ctx.amount(value as Minor, currency)
        : `${value} (minor units)`;
    }
    if (["shareBps", "gainBps", "interestBps"].includes(field)) {
      return formatShare(value);
    }
    if (FIXED_FIELDS.has(field) && Number.isSafeInteger(value)) {
      return ctx.quantity(value as Fixed8);
    }
    if (field.endsWith("At") && Number.isFinite(value)) {
      return ctx.dateTime(value);
    }
    return String(value);
  }
  if (typeof value === "string") {
    const ref = reference(field, value, ctx);
    if (ref !== null) return ref;
    if (IBAN_FIELDS.has(field)) return ctx.iban(value) ?? "Hidden";
    if (ISO_DATE.test(value)) return ctx.date(value);
    const label = VALUE_LABELS[field]?.[value];
    if (label) return label;
    if (field === "documentId") return "Attached";
    if (field === "icon") return humanize(value.replace(/-/g, "_"));
    if (ENUM_FIELDS.has(field)) return humanize(value);
    return clip(value);
  }
  if (Array.isArray(value)) {
    if (value.length === 0) return EMPTY;
    if (field === "parts") {
      return clip(
        (
          value as {
            categoryId: string | null;
            amount: number;
            note?: string | null;
          }[]
        )
          .map((p) => {
            const name =
              p.categoryId === null
                ? "No category"
                : reference("categoryId", p.categoryId, ctx);
            const amount = formatChangeValue(
              "amount",
              Math.abs(p.amount),
              ctx,
              currency,
            );
            return `${name} ${amount}${p.note ? ` (${p.note})` : ""}`;
          })
          .join("; "),
      );
    }
    // The bills of a payment file, each with what it was paid with.
    if (field === "items") {
      return clip(
        (value as { billId: string; amount: number; currency: string }[])
          .map(
            (i) =>
              `${reference("billId", i.billId, ctx)} ${ctx.amount(i.amount as Minor, i.currency)}`,
          )
          .join("; "),
      );
    }
    if (field === "franchises") {
      return clip(
        (value as { year: number; amount: number }[])
          .map(
            (f) =>
              `${formatChangeValue("amount", f.amount, ctx, currency)} from ${f.year}`,
          )
          .join("; "),
      );
    }
    // The early values of a pension certificate: age, savings and pension.
    if (field === "early") {
      const money = (v: unknown) =>
        formatChangeValue("amount", v, ctx, currency);
      return clip(
        (value as { age: number; capital: number; yearlyPension: unknown }[])
          .map((e) => {
            const pension =
              e.yearlyPension === null
                ? ""
                : `, ${money(e.yearlyPension)} a year`;
            return `At ${e.age}: ${money(e.capital)}${pension}`;
          })
          .join("; "),
      );
    }
    if (
      !field.endsWith("Ids") &&
      value.every((v) => typeof v !== "object" || v === null)
    ) {
      return clip(
        value.map((v) => formatChangeValue(field, v, ctx, currency)).join(", "),
      );
    }
    return `${value.length} ${value.length === 1 ? "item" : "items"}`;
  }
  if (field === "extraction") return "Read from the document";
  return clip(JSON.stringify(value));
}

/** The server's one-line summary of an entry, with its date and wording adjusted. */
export function formatSummary(
  summary: string,
  { date }: Pick<Formatters, "date">,
): string {
  const payment = /^Payment of (\d{4}-\d{2}-\d{2})$/.exec(summary);
  if (payment) return `Payment of ${date(payment[1]!)}`;
  const dated = /^(.*), (\d{4}-\d{2}-\d{2})$/s.exec(summary);
  if (dated) return `${dated[1]}, ${date(dated[2]!)}`;
  const filed = /^Categorized (\d+) transactions?$/.exec(summary);
  if (filed) {
    const n = Number(filed[1]);
    return `${n} ${n === 1 ? "payment" : "payments"} categorized`;
  }
  const cleared = /^Uncategorized (\d+) transactions?$/.exec(summary);
  if (cleared) {
    const n = Number(cleared[1]);
    return `${n} ${n === 1 ? "payment" : "payments"} left without a category`;
  }
  return summary;
}

export interface DiffRow {
  field: string;
  label: string;
  before: string | null;
  after: string | null;
}

interface DiffEntry {
  entityType: string;
  entityId: string;
  before: Record<string, unknown> | null;
  after: Record<string, unknown> | null;
}

/**
 * The fields of an entry, one row each: updates show before and after,
 * creates only after, deletes only before. Unknown fields are kept.
 */
export function diffRows(entry: DiffEntry, ctx: FormatContext): DiffRow[] {
  const currency = currencyOf(
    [entry.after, entry.before],
    { type: entry.entityType, id: entry.entityId },
    ctx.refs,
  );
  const whole = entry.before === null || entry.after === null;
  const keys = [
    ...new Set([
      ...Object.keys(entry.after ?? {}),
      ...Object.keys(entry.before ?? {}),
    ]),
  ].filter(
    (field) =>
      !INTERNAL_FIELDS.has(field) &&
      (whole ||
        !CONTEXT_FIELDS.has(field) ||
        entry.before![field] !== entry.after![field]),
  );
  const rows = keys.map((field) => ({
    field,
    label: fieldLabel(field),
    before: entry.before
      ? formatChangeValue(field, entry.before[field], ctx, currency)
      : null,
    after: entry.after
      ? formatChangeValue(field, entry.after[field], ctx, currency)
      : null,
  }));
  // A create or delete lists the whole record; fields that were never set are noise.
  return whole ? rows.filter((r) => (r.before ?? r.after) !== EMPTY) : rows;
}

/** What a revert of this entry does, for the confirmation text. */
export function revertEffect(action: string, entityLabelText: string): string {
  const what = entityLabelText.toLowerCase();
  if (action === "payment_file.create") {
    return "Kept will forget that these bills were in a payment file. A file you already uploaded to your bank is not affected.";
  }
  if (action === "category_rule.apply" || action === "transaction.categorize") {
    return "The payments this filed will go back to how they were.";
  }
  if (action === "pension_certificate.create") {
    return "The certificate will be deleted again. A balance it recorded stays on the account.";
  }
  if (action === "pension_certificate.update") {
    return "The certificate gets its earlier values back. If the balance on the account was changed with it, undo that entry too.";
  }
  if (action === "pillar3a_contribution.annotate") {
    return "The details set on this payment will be removed. The payment stays.";
  }
  if (action === "transaction.split") {
    return "The parts of the payment will be set back to how they were.";
  }
  if (action.endsWith(".create") || action === "allocation.auto_match") {
    return `The ${what} that was created will be deleted again.`;
  }
  if (action.endsWith(".delete")) {
    return `The ${what} that was deleted will be restored.`;
  }
  return `The fields this changed on the ${what} will be set back to their earlier values.`;
}
