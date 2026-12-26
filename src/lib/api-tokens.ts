/** Shared (client-safe) constants of the token API and the MCP server. The database schema re-exports these. */
export const API_SCOPES = [
  "bills:read",
  "transactions:read",
  "recurring:read",
  "categories:read",
  "accounts:read",
  "links:write",
  "balances:read",
  "budgets:read",
  "forecast:read",
  "investments:read",
  "pillar3a:read",
  "taxes:read",
  "changes:read",
  "bills:write",
  "matches:write",
  "transactions:write",
  "categories:write",
  "changes:revert",
] as const;
export type ApiScope = (typeof API_SCOPES)[number];

export const API_SCOPE_LABELS: Record<ApiScope, string> = {
  "bills:read": "Read bills and their status",
  "transactions:read": "Read payments",
  "recurring:read": "Read recurring payments",
  "categories:read": "Read categories",
  "accounts:read": "Read account names and types",
  "links:write": "Add and remove web links on bills and payments",
  "balances:read": "Read account balances, savings goals and net worth",
  "budgets:read": "Read budgets and spending per category",
  "forecast:read": "Read the cash-flow forecast and planned items",
  "investments:read": "Read investment holdings and their value",
  "pillar3a:read": "Read pillar 3a accounts, contributions and limits",
  "taxes:read": "Read tax years, deductions and reconciliation",
  "changes:read": "Read the change log entries this token made",
  "bills:write": "Create, edit, cancel and delete bills",
  "matches:write":
    "Link payments to bills: link, unlink, dismiss suggestions, link automatically",
  "transactions:write": "Change the category and note of a payment",
  "categories:write": "Create, edit and delete categories and category rules",
  "changes:revert": "Undo changes this token made (also lets it read them)",
};

/** The permissions the token form groups together. */
export const API_SCOPE_GROUPS: readonly {
  title: string;
  scopes: readonly ApiScope[];
}[] = [
  {
    title: "Read",
    scopes: [
      "bills:read",
      "transactions:read",
      "recurring:read",
      "categories:read",
      "accounts:read",
      "balances:read",
      "budgets:read",
      "forecast:read",
      "investments:read",
      "pillar3a:read",
      "taxes:read",
      "changes:read",
    ],
  },
  {
    title: "Write",
    scopes: [
      "links:write",
      "bills:write",
      "matches:write",
      "transactions:write",
      "categories:write",
      "changes:revert",
    ],
  },
];

/** `changes:revert` needs to see the entries it reverts, so it brings `changes:read` along. */
export const IMPLIED_SCOPES: Partial<Record<ApiScope, readonly ApiScope[]>> = {
  "changes:revert": ["changes:read"],
};

export type RestrictionKind = "categories" | "accounts";

/**
 * Groups of fields a credential can be told never to receive. A hidden group
 * is left out of every response of the external API and the MCP server (the
 * response says which groups were left out, in `hidden`). Which field belongs
 * to which group is decided once, in `$lib/server/redaction`.
 */
export const HIDDEN_FIELDS = [
  "amounts",
  "counterparties",
  "account_numbers",
  "descriptions",
  "notes",
] as const;
export type HiddenField = (typeof HIDDEN_FIELDS)[number];

export const HIDDEN_FIELD_LABELS: Record<
  HiddenField,
  { title: string; explanation: string; noun: string }
> = {
  amounts: {
    title: "Amounts",
    noun: "amounts",
    explanation:
      "Every sum of money: payments, bills, balances, budgets, forecasts, investments and taxes.",
  },
  counterparties: {
    title: "Names of who paid or was paid",
    noun: "counterparty names",
    explanation: "Counterparties of payments and the creditors of bills.",
  },
  account_numbers: {
    title: "Account numbers and references",
    noun: "account numbers and references",
    explanation: "IBANs, payment references and invoice numbers.",
  },
  descriptions: {
    title: "Payment descriptions",
    noun: "payment descriptions",
    explanation: "The booking text of payments and the message of bills.",
  },
  notes: {
    title: "Your notes",
    noun: "notes",
    explanation: "The notes you wrote on payments and bills.",
  },
};

/** Something a scope can clash with: a restriction to some accounts or categories, or a hidden group. */
export type ConflictKind = RestrictionKind | HiddenField;

/**
 * Scopes whose data cannot honour a restriction: they aggregate across every
 * category or account (or write rules that apply to all of them), or they are
 * about a hidden group (a forecast is nothing without amounts) or write it. Such
 * a scope is refused together with that restriction when a token is created, and
 * ignored at request time if such a token exists anyway. `what` completes
 * "A token limited to <restriction> cannot ...".
 */
export const SCOPE_CONFLICTS: Partial<
  Record<ApiScope, { what: string } & Partial<Record<ConflictKind, string>>>
> = {
  "recurring:read": {
    what: "read recurring payments",
    categories: "they are detected across all categories",
    accounts: "they are detected across all accounts",
    amounts: "they list what each payment costs",
    counterparties: "a recurring payment is named after its counterparty",
    descriptions:
      "a recurring payment is named after the payment text when it has no counterparty",
  },
  "balances:read": {
    what: "read balances",
    categories: "balances are not split by category",
    amounts: "balances are amounts",
  },
  "budgets:read": {
    what: "read budgets",
    categories: "budgets roll subcategories up",
    accounts: "spending is summed across all accounts",
    amounts: "budgets and spending are amounts",
  },
  "forecast:read": {
    what: "read the forecast",
    categories: "it projects every bill and planned item",
    accounts: "it projects every bill and planned item",
    amounts: "a forecast is made of amounts",
  },
  "investments:read": {
    what: "read investments",
    categories: "holdings are not split by category",
    amounts: "holdings are shown by value",
  },
  "pillar3a:read": {
    what: "read pillar 3a",
    categories: "contribution limits count across all categories",
    accounts: "contribution limits count across all accounts",
    amounts: "contributions and limits are amounts",
  },
  "taxes:read": {
    what: "read taxes",
    categories: "tax years are computed across all categories",
    accounts: "tax years are computed across all accounts",
    amounts: "tax years are made of amounts",
  },
  "bills:write": {
    what: "create and edit bills",
    amounts: "a bill is written with its amount",
    counterparties: "a bill is written with its creditor",
    account_numbers:
      "a bill is written with its IBAN, reference and invoice number",
    descriptions: "a bill is written with its message",
    notes: "a bill is written with its notes",
  },
  "matches:write": {
    what: "link payments to bills",
    amounts: "linking a payment names the amount",
    account_numbers:
      "automatic linking compares references and IBANs, and which payments it links would reveal them",
  },
  "transactions:write": {
    what: "change the category and note of a payment",
    notes: "it overwrites your notes without being able to read them",
  },
  "categories:write": {
    what: "change categories and rules",
    categories: "the category tree and its rules apply to everything",
    accounts: "rules apply to payments of every account",
    amounts:
      "rules match on money in or out, and applying them would show which payments are incoming",
    counterparties:
      "rules match on counterparty text, and applying them would show which payments contain it",
    descriptions:
      "rules match on description text, and applying them would show which payments contain it",
    account_numbers:
      "rules match on a counterparty IBAN, and applying them would show which payments have it",
  },
};

export interface TokenRestrictions {
  categoryIds: readonly string[] | null;
  accountIds: readonly string[] | null;
  /** Groups the credential must never receive; left out means none. */
  hiddenFields?: readonly HiddenField[] | null;
}

/** Why each scope clashes with the restrictions, as sentences; empty when the combination is fine. */
export function scopeConflicts(
  scopes: readonly ApiScope[],
  restrictions: TokenRestrictions,
): { scope: ApiScope; message: string }[] {
  const out: { scope: ApiScope; message: string }[] = [];
  const active: [ConflictKind, boolean][] = [
    ["categories", restrictions.categoryIds !== null],
    ["accounts", restrictions.accountIds !== null],
    ...HIDDEN_FIELDS.map((field): [ConflictKind, boolean] => [
      field,
      restrictions.hiddenFields?.includes(field) === true,
    ]),
  ];
  for (const scope of scopes) {
    const conflict = SCOPE_CONFLICTS[scope];
    if (!conflict) continue;
    for (const [kind, on] of active) {
      const reason = conflict[kind];
      if (!on || !reason) continue;
      const who =
        kind === "categories" || kind === "accounts"
          ? `limited to ${kind}`
          : `that must not see ${HIDDEN_FIELD_LABELS[kind].noun}`;
      out.push({
        scope,
        message: `A token ${who} cannot ${conflict.what}: ${reason}.`,
      });
    }
  }
  return out;
}

export const API_TOKEN_PREFIX = "kept_";

export const EXTERNAL_LINK_ENTITY_TYPES = ["bill", "transaction"] as const;
export type ExternalLinkEntityType =
  (typeof EXTERNAL_LINK_ENTITY_TYPES)[number];

export const EXTERNAL_LINK_MAX_URL = 2048;
export const EXTERNAL_LINK_MAX_LABEL = 200;
export const EXTERNAL_LINK_MAX_SOURCE = 64;
