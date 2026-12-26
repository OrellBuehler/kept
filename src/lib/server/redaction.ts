import { HIDDEN_FIELDS, type HiddenField } from "$lib/api-tokens";
import type { Visibility } from "$lib/server/ledger/visibility";

/**
 * Hidden fields: what a credential that must not see a group of fields gets
 * instead. THE one place that says which field of which result belongs to which
 * group; both token surfaces (the MCP server and the external REST API) call
 * `redactResult` on every answer.
 *
 * The rule, everywhere: a hidden field is OMITTED from its object (the key is
 * not there, never `null` and never a made-up value), and every object answer
 * carries a top-level `hidden` listing the groups that were left out, so a
 * caller can tell withheld from absent. Lists are filtered element by element,
 * the `items` of a page keep their shape without the hidden keys.
 *
 * What is not a field is refused rather than redacted (see the checks below):
 * sorting or searching by a hidden column would give it away one comparison
 * at a time, and a total built from hidden amounts has no field to omit.
 *
 * Group by group (the `GROUPS` below is the machine-readable form):
 * - `amounts`: every sum of money (payments, bills, allocations, balances,
 *   budgets, forecasts, planned items, holdings, pillar 3a, taxes), and what is
 *   derived from one (a forecast's warning date, a budget's `over`).
 * - `counterparties`: names of who paid or was paid: a payment's counterparty,
 *   a bill's creditor, a tax office, a recurring payment's name, the label of a forecast item
 *   that comes from a bill, a tax payment's payee, a change-log summary that
 *   names one.
 * - `account_numbers`: IBANs, payment references and invoice numbers (also
 *   the invoice number a change-log summary falls back to).
 * - `descriptions`: a payment's booking text, a bill's message, the text a tax
 *   office line carries, a recurring payment's name when it comes from the text.
 * - `notes`: the owner's notes on payments and bills and the labels the owner
 *   gave planned items.
 */

/** A rule: leave `path` out when any of `groups` is hidden (and `when` holds for the object holding it). */
interface Rule {
  /** `a.b[].c`: `[]` walks every element of an array. */
  path: string;
  groups: readonly HiddenField[];
  /** Looks at the object that holds the last key; the rule applies when it returns true. */
  when?: (holder: Record<string, unknown>) => boolean;
}

const rule = (
  path: string,
  groups: HiddenField | readonly HiddenField[],
  when?: Rule["when"],
): Rule => ({
  path,
  groups: typeof groups === "string" ? [groups] : groups,
  when,
});

const all = (prefix: string, keys: readonly string[], group: HiddenField) =>
  keys.map((k) => rule(`${prefix}${k}`, group));

/** An unnamed bill's label is its invoice number, so a label from a bill is both. */
const fromBill = (h: Record<string, unknown>) => h.source === "bill";
const fromPlanned = (h: Record<string, unknown>) => h.source === "planned";
/** Entries whose summary names a creditor, an invoice number or a counterparty. */
const NAMED_ENTITIES = new Set([
  "bill",
  "allocation",
  "match_dismissal",
  "transaction",
]);
const namesSomeone = (h: Record<string, unknown>) =>
  typeof h.entityType === "string" && NAMED_ENTITIES.has(h.entityType);

/** The shape `billOut` gives a bill, under `prefix` ("" or "items[]."). */
const billRules = (p: string): Rule[] => [
  rule(`${p}creditorName`, "counterparties"),
  rule(`${p}invoiceNumber`, "account_numbers"),
  ...all(p, ["amount", "paidAmount", "remainingAmount"], "amounts"),
  rule(`${p}notes`, "notes"),
];

/** The shape `paymentOut` gives a payment. */
const paymentRules = (p: string): Rule[] => [
  rule(`${p}amount`, "amounts"),
  rule(`${p}counterpartyName`, "counterparties"),
  rule(`${p}description`, "descriptions"),
  rule(`${p}note`, "notes"),
  rule(`${p}splits[].amount`, "amounts"),
  rule(`${p}splits[].note`, "notes"),
];

const forecastLabel = (p: string): Rule[] => [
  rule(`${p}label`, ["counterparties", "account_numbers"], fromBill),
  rule(`${p}label`, "notes", fromPlanned),
];

/** What a tool's answer holds that belongs to a group. A tool without an entry is refused when anything is hidden. */
export const MCP_REDACTIONS: Record<string, readonly Rule[]> = {
  whoami: [],

  list_bills: billRules("items[]."),
  get_bill: [
    ...billRules(""),
    rule("allocations[].amount", "amounts"),
    rule("allocations[].counterpartyName", "counterparties"),
  ],
  create_bill: billRules(""),
  update_bill: billRules(""),
  set_bill_cancelled: billRules(""),
  delete_bill: [],

  list_match_suggestions: [
    rule("items[].amount", "amounts"),
    rule("items[].bill.creditorName", "counterparties"),
    rule("items[].bill.invoiceNumber", "account_numbers"),
    rule("items[].bill.amount", "amounts"),
    rule("items[].payment.amount", "amounts"),
    rule("items[].payment.counterpartyName", "counterparties"),
    rule("items[].payment.description", "descriptions"),
    // Which rule found a pair (a reference, an IBAN) says what the pair shares.
    rule("items[].rule", ["account_numbers", "amounts"]),
  ],
  list_payment_candidates: [
    ...paymentRules("items[]."),
    rule("items[].unallocated", "amounts"),
    rule("items[].suggestedAmount", "amounts"),
  ],
  allocate_payment: [],
  remove_allocation: [],
  dismiss_suggestion: [],
  run_auto_match: [],

  list_transactions: paymentRules("items[]."),
  get_transaction: paymentRules(""),
  update_transaction: paymentRules(""),
  update_transactions: [],

  list_accounts: [],
  get_balances: [
    ...all(
      "accounts[].",
      ["balance", "cashBalance", "holdingsValue"],
      "amounts",
    ),
    rule("totals[].balance", "amounts"),
  ],
  get_net_worth: [rule("series[].points[].amount", "amounts")],

  list_categories: [],
  list_category_rules: [
    rule("items[].counterpartyContains", "counterparties"),
    rule("items[].descriptionContains", "descriptions"),
    rule("items[].matchesIban", "account_numbers"),
  ],
  create_category: [],
  update_category: [],
  delete_category: [],
  create_category_rule: [],
  update_category_rule: [],
  delete_category_rule: [],
  apply_category_rules: [],

  get_budgets: [
    ...all("currencies[].", ["totalBudget", "totalSpent"], "amounts"),
    ...all(
      "currencies[].budgets[].",
      ["budget", "spent", "remaining", "over"],
      "amounts",
    ),
    rule("currencies[].unbudgeted[].spent", "amounts"),
  ],
  list_savings_goals: [
    ...all(
      "items[].",
      [
        "target",
        "saved",
        "remaining",
        "percent",
        "status",
        "monthsLeft",
        "monthly",
      ],
      "amounts",
    ),
    rule("items[].name", "notes"),
  ],
  list_recurring_payments: [
    rule("items[].name", ["counterparties", "descriptions"]),
    ...all(
      "items[].",
      ["amount", "monthlyCost", "annualCost", "lastAmount"],
      "amounts",
    ),
  ],
  get_forecast: [
    ...all(
      "accounts[].",
      ["startBalance", "endBalance", "lowest", "warningDate", "negativeDate"],
      "amounts",
    ),
    rule("items[].amount", "amounts"),
    ...forecastLabel("items[]."),
    ...all("unassigned[].", ["inflow", "outflow"], "amounts"),
  ],
  list_upcoming_payments: [
    rule("items[].amount", "amounts"),
    ...forecastLabel("items[]."),
  ],
  list_planned_items: [
    rule("items[].amount", "amounts"),
    rule("items[].label", "notes"),
  ],
  get_investments: [
    ...all("totals[].", ["value", "cost", "gain"], "amounts"),
    rule("securities[].price", "amounts"),
    ...all("securities[].positions[].", ["value", "cost", "gain"], "amounts"),
  ],
  get_pillar3a: [
    ...all(
      "years[].",
      ["limit", "ordinary", "buyIn", "gap", "overLimit"],
      "amounts",
    ),
    ...all(
      "portfolios[].",
      ["latestValue", "contributed", "gain", "reportedGain", "returnPercent"],
      "amounts",
    ),
    rule("totals", "amounts"),
  ],
  list_tax_years: [
    rule("items[].balance", "amounts"),
    rule("items[].authority", "counterparties"),
  ],
  get_tax_year: [
    rule("authority", "counterparties"),
    rule("assessedTotal", "amounts"),
    rule("balance", "amounts"),
    rule("rows[].difference", "amounts"),
    rule("rows[].payment.amount", "amounts"),
    rule("rows[].payment.counterparty", "counterparties"),
    rule("rows[].taxOffice.amount", "amounts"),
    rule("rows[].taxOffice.description", "descriptions"),
  ],

  list_changes: [
    rule(
      "items[].summary",
      ["counterparties", "account_numbers"],
      namesSomeone,
    ),
  ],
  revert_change: [],
  revert_changes: [],
};

/** The same for the external REST API, by `METHOD route`; amounts there are minor-unit integers. */
export const API_REDACTIONS: Record<string, readonly Rule[]> = {
  "GET /me": [],
  "GET /accounts": [],
  "GET /categories": [],
  "GET /bills": billRules("items[]."),
  "GET /bills/[id]": billRules(""),
  "GET /transactions": [
    rule("items[].amount", "amounts"),
    rule("items[].splits[].amount", "amounts"),
    rule("items[].counterpartyName", "counterparties"),
    rule("items[].description", "descriptions"),
  ],
  "GET /transactions/[id]": [
    rule("amount", "amounts"),
    rule("splits[].amount", "amounts"),
    rule("counterpartyName", "counterparties"),
    rule("description", "descriptions"),
  ],
  "GET /recurring-series": [
    rule("items[].name", ["counterparties", "descriptions"]),
    ...all(
      "items[].",
      ["amount", "monthlyCost", "annualCost", "lastAmount"],
      "amounts",
    ),
  ],
  "GET /payments/upcoming": [
    rule("items[].amount", "amounts"),
    ...forecastLabel("items[]."),
  ],
  // Links carry what the app that made them wrote, which may be anything: see REFUSED_WHEN_HIDDEN.
  "GET /bills/[id]/links": [],
  "POST /bills/[id]/links": [],
  "GET /transactions/[id]/links": [],
  "POST /transactions/[id]/links": [],
  "DELETE /links/[linkId]": [],
  "GET /[...rest]": [],
};

/** Operations refused as soon as anything is hidden: a link's label is free text an app wrote. */
export const REFUSED_WHEN_HIDDEN: ReadonlySet<string> = new Set([
  "GET /bills/[id]/links",
  "POST /bills/[id]/links",
  "GET /transactions/[id]/links",
  "POST /transactions/[id]/links",
  "DELETE /links/[linkId]",
]);

export class HiddenFieldError extends Error {
  override name = "HiddenFieldError";
}

/** Refuses an operation before it runs when the credential hides something and the operation has no rule or is never safe then. */
export function requireRule(
  table: Record<string, readonly Rule[]>,
  id: string,
  hidden: readonly HiddenField[],
): void {
  if (hidden.length === 0) return;
  if (!table[id]) {
    throw new HiddenFieldError(
      "This credential hides some fields and this operation has no rule for them, so it is not available.",
    );
  }
  if (REFUSED_WHEN_HIDDEN.has(id)) {
    throw new HiddenFieldError(
      "Links are not available to a credential that hides fields: their labels are free text.",
    );
  }
}

/** The groups a visibility hides; empty for none. */
export const hiddenOf = (v: Visibility | undefined): readonly HiddenField[] =>
  HIDDEN_FIELDS.filter((f) => v?.hiddenFields?.includes(f));

export const hides = (v: Visibility | undefined, group: HiddenField): boolean =>
  v?.hiddenFields?.includes(group) === true;

/** Refuses a request that could only be answered from a hidden group. */
export function refuseHidden(group: HiddenField, what: string): never {
  throw new HiddenFieldError(
    `${what}: this credential is set not to see ${group.replace("_", " ")}.`,
  );
}

/** Refuses a text search when every field it could look at is hidden. */
export function refuseSearch(): never {
  throw new HiddenFieldError(
    "Searching by text is not available: this credential must not see any of the fields the search would look at.",
  );
}

function omit(node: unknown, segments: readonly string[], rule: Rule): void {
  if (node === null || typeof node !== "object") return;
  if (Array.isArray(node)) {
    for (const element of node) omit(element, segments, rule);
    return;
  }
  const [head, ...rest] = segments;
  if (head === undefined) return;
  const holder = node as Record<string, unknown>;
  const isList = head.endsWith("[]");
  const key = isList ? head.slice(0, -2) : head;
  if (!(key in holder)) return;
  if (rest.length === 0 && !isList) {
    if (!rule.when || rule.when(holder)) delete holder[key];
    return;
  }
  omit(holder[key], rest, rule);
}

export interface Redacted {
  value: unknown;
  hidden: readonly HiddenField[];
}

/**
 * Leaves the hidden groups' fields out of an answer (a copy; the input is not
 * touched) and adds the top-level `hidden` list. With nothing hidden the
 * answer is returned as it is. An answer that has no entry in `table` is
 * refused: a new tool or endpoint cannot leak by being forgotten.
 */
export function redactResult(
  table: Record<string, readonly Rule[]>,
  id: string,
  value: unknown,
  hidden: readonly HiddenField[],
): unknown {
  if (hidden.length === 0) return value;
  const rules = table[id];
  if (!rules) {
    throw new HiddenFieldError(
      "This credential hides some fields and this operation has no rule for them, so it is not available.",
    );
  }
  const copy = structuredClone(value);
  for (const r of rules) {
    if (!r.groups.some((g) => hidden.includes(g))) continue;
    omit(copy, r.path.split("."), r);
  }
  if (copy !== null && typeof copy === "object" && !Array.isArray(copy)) {
    (copy as Record<string, unknown>).hidden = [...hidden];
  }
  return copy;
}

/** Every `[group, path]` the tables hide, for the docs and the tests. */
export function listedFields(
  table: Record<string, readonly Rule[]>,
): { id: string; path: string; groups: readonly HiddenField[] }[] {
  return Object.entries(table).flatMap(([id, rules]) =>
    rules.map((r) => ({ id, path: r.path, groups: r.groups })),
  );
}
