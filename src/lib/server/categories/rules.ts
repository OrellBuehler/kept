import { and, asc, eq, isNull, ne } from "drizzle-orm";
import type { AmountSign } from "$lib/category-types";
import { normalizeIban } from "$lib/iban";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import { ruleFields } from "$lib/server/audit/snapshots";
import { MAX_REVERTIBLE_IDS } from "$lib/server/audit/types";
import {
  categories,
  categoryRules,
  first,
  getDB,
  transactions,
  type DB,
  transaction,
} from "$lib/server/db";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { loadTransferExclusion } from "$lib/server/transfers/exclusion";
import { categoryTreeLock } from "./categories";
import type { RuleInput } from "./schemas";

export interface CategoryRule {
  id: string;
  categoryId: string;
  priority: number;
  counterpartyContains: string | null;
  descriptionContains: string | null;
  counterpartyIban: string | null;
  amountSign: AmountSign | null;
}

export interface RuleView extends CategoryRule {
  categoryName: string;
}

export interface RuleSubject {
  amount: number;
  counterpartyName: string | null;
  counterpartyIban: string | null;
  description: string | null;
}

const contains = (haystack: string | null, needle: string) =>
  haystack !== null && haystack.toLowerCase().includes(needle.toLowerCase());

/** All set conditions must match; text matching ignores case. */
export function ruleMatches(rule: CategoryRule, tx: RuleSubject): boolean {
  if (
    rule.counterpartyContains !== null &&
    !contains(tx.counterpartyName, rule.counterpartyContains)
  ) {
    return false;
  }
  if (
    rule.descriptionContains !== null &&
    !contains(tx.description, rule.descriptionContains)
  ) {
    return false;
  }
  if (rule.counterpartyIban !== null) {
    if (
      tx.counterpartyIban === null ||
      normalizeIban(tx.counterpartyIban) !==
        normalizeIban(rule.counterpartyIban)
    ) {
      return false;
    }
  }
  if (rule.amountSign === "income" && !(tx.amount > 0)) return false;
  if (rule.amountSign === "expense" && !(tx.amount < 0)) return false;
  return true;
}

/** First matching rule's category. `rules` must already be in priority order. */
export function categorize(
  rules: readonly CategoryRule[],
  tx: RuleSubject,
): string | null {
  for (const rule of rules) if (ruleMatches(rule, tx)) return rule.categoryId;
  return null;
}

const ruleColumns = {
  id: categoryRules.id,
  categoryId: categoryRules.categoryId,
  priority: categoryRules.priority,
  counterpartyContains: categoryRules.counterpartyContains,
  descriptionContains: categoryRules.descriptionContains,
  counterpartyIban: categoryRules.counterpartyIban,
  amountSign: categoryRules.amountSign,
};

/** The user's rules in the order they are applied. */
export async function loadRules(userId: string): Promise<CategoryRule[]> {
  return await getDB()
    .select(ruleColumns)
    .from(categoryRules)
    .where(eq(categoryRules.userId, userId))
    .orderBy(
      asc(categoryRules.priority),
      asc(categoryRules.createdAt),
      asc(categoryRules.seq),
      asc(categoryRules.id),
    );
}

export async function listRules(userId: string): Promise<RuleView[]> {
  const names = new Map(
    (
      await getDB()
        .select({ id: categories.id, name: categories.name })
        .from(categories)
        .where(eq(categories.userId, userId))
    ).map((c) => [c.id, c.name]),
  );
  return (await loadRules(userId)).map((r) => ({
    ...r,
    categoryName: names.get(r.categoryId) ?? "",
  }));
}

function normalized(input: RuleInput): RuleInput {
  return {
    ...input,
    counterpartyIban:
      input.counterpartyIban === null
        ? null
        : normalizeIban(input.counterpartyIban),
  };
}

async function getRule(userId: string, id: string): Promise<CategoryRule> {
  const row = await first(
    getDB()
      .select(ruleColumns)
      .from(categoryRules)
      .where(and(eq(categoryRules.userId, userId), eq(categoryRules.id, id)))
      .limit(1),
  );
  if (!row) throw notFound("Rule");
  return row;
}

/** The rule's label in the change log: the category it files into. */
async function categoryName(
  tx: Pick<DB, "select">,
  userId: string,
  categoryId: string,
): Promise<string | null> {
  const row = await first(
    tx
      .select({ name: categories.name })
      .from(categories)
      .where(and(eq(categories.userId, userId), eq(categories.id, categoryId)))
      .limit(1),
  );
  return row?.name ?? null;
}

/** Runs inside the transaction of createRule / updateRule. */
async function assertCategory(
  tx: Pick<DB, "select">,
  userId: string,
  categoryId: string,
) {
  const found = await first(
    tx
      .select({ id: categories.id })
      .from(categories)
      .where(and(eq(categories.userId, userId), eq(categories.id, categoryId)))
      .limit(1),
  );
  if (!found) {
    throw new LedgerError("invalid", "Choose a category.", "categoryId");
  }
}

export async function createRule(
  userId: string,
  input: RuleInput,
): Promise<CategoryRule> {
  return await transaction(
    async (tx) => {
      await assertCategory(tx, userId, input.categoryId);
      const created = (await first(
        tx
          .insert(categoryRules)
          .values({ userId, ...normalized(input) })
          .returning(ruleColumns),
      ))!;
      await recordChange({
        userId,
        action: "category_rule.create",
        entityId: created.id,
        summary: await categoryName(tx, userId, created.categoryId),
        after: ruleFields(created),
      });
      return created;
    },
    { lock: categoryTreeLock(userId) },
  );
}

/**
 * Validates and applies a rule update inside a transaction you hold. Does not
 * write the change log: an edit and the revert of one each write their own entry.
 */
export async function updateRuleInTx(
  tx: Pick<DB, "select" | "update">,
  userId: string,
  id: string,
  input: RuleInput,
): Promise<{ before: CategoryRule; after: CategoryRule }> {
  const before = await first(
    tx
      .select(ruleColumns)
      .from(categoryRules)
      .where(and(eq(categoryRules.userId, userId), eq(categoryRules.id, id)))
      .limit(1),
  );
  if (!before) throw notFound("Rule");
  await assertCategory(tx, userId, input.categoryId);
  const values = normalized(input);
  await tx
    .update(categoryRules)
    .set(values)
    .where(and(eq(categoryRules.userId, userId), eq(categoryRules.id, id)));
  return { before, after: { id, ...values } };
}

export async function updateRule(
  userId: string,
  id: string,
  input: RuleInput,
): Promise<CategoryRule> {
  await transaction(
    async (tx) => {
      const { before, after } = await updateRuleInTx(tx, userId, id, input);
      await recordUpdate(
        {
          userId,
          action: "category_rule.update",
          entityId: id,
          summary: await categoryName(tx, userId, after.categoryId),
        },
        ruleFields(before),
        ruleFields(after),
      );
    },
    { lock: categoryTreeLock(userId) },
  );
  return await getRule(userId, id);
}

export async function deleteRule(userId: string, id: string): Promise<void> {
  await transaction(
    async (tx) => {
      const before = await first(
        tx
          .select()
          .from(categoryRules)
          .where(
            and(eq(categoryRules.userId, userId), eq(categoryRules.id, id)),
          )
          .limit(1),
      );
      if (!before) throw notFound("Rule");
      await tx
        .delete(categoryRules)
        .where(and(eq(categoryRules.userId, userId), eq(categoryRules.id, id)));
      await recordChange({
        userId,
        action: "category_rule.delete",
        entityId: id,
        summary: await categoryName(tx, userId, before.categoryId),
        before: {
          ...ruleFields(before),
          seq: before.seq,
          createdAt: before.createdAt.getTime(),
        },
      });
    },
    { lock: categoryTreeLock(userId) },
  );
}

export interface ApplyResult {
  scanned: number;
  categorized: number;
}

const subjectColumns = {
  id: transactions.id,
  accountId: transactions.accountId,
  amount: transactions.amount,
  currency: transactions.currency,
  reference: transactions.reference,
  counterpartyName: transactions.counterpartyName,
  counterpartyIban: transactions.counterpartyIban,
  description: transactions.description,
  source: transactions.source,
};

/** What rules may file: mirrors (counter-transactions Kept created from a transfer) never are. */
async function uncategorizedRows(userId: string) {
  return await getDB()
    .select(subjectColumns)
    .from(transactions)
    .where(
      and(
        eq(transactions.userId, userId),
        isNull(transactions.categoryId),
        ne(transactions.source, "mirror"),
      ),
    );
}

/**
 * Files `rows` as `rules` say and records it as one change. Rows that got a
 * category meanwhile are left alone. Returns how many were filed.
 */
async function fileRows(
  tx: Pick<DB, "update">,
  userId: string,
  rules: readonly CategoryRule[],
  rows: readonly (RuleSubject & { id: string })[],
): Promise<number> {
  let categorized = 0;
  // Which transactions went into which category, for the change log.
  const byCategory: Record<string, string[]> = {};
  for (const row of rows) {
    const categoryId = categorize(rules, row);
    if (categoryId === null) continue;
    const updated = await tx
      .update(transactions)
      .set({ categoryId })
      .where(
        and(
          eq(transactions.userId, userId),
          eq(transactions.id, row.id),
          isNull(transactions.categoryId),
        ),
      )
      .returning({ id: transactions.id });
    if (updated.length > 0) (byCategory[categoryId] ??= []).push(row.id);
    categorized += updated.length;
  }
  if (categorized > 0) {
    await recordChange({
      userId,
      action: "category_rule.apply",
      entityId: "*",
      summary: `Categorized ${categorized} transaction${categorized === 1 ? "" : "s"}`,
      // Past the cap only the count is kept and the entry cannot be reverted.
      after:
        categorized > MAX_REVERTIBLE_IDS
          ? { categorized, tooLarge: true }
          : { categorized, byCategory },
    });
  }
  return categorized;
}

/**
 * Runs the user's rules over transactions that have no category. Rows that
 * already have one, whether set by hand or by an earlier run, are never
 * touched, so a manual choice always wins. Mirrors are never categorized by
 * rules.
 */
export async function applyRulesToUncategorized(
  userId: string,
): Promise<ApplyResult> {
  const rules = await loadRules(userId);
  const rows = await uncategorizedRows(userId);
  if (rules.length === 0) return { scanned: rows.length, categorized: 0 };
  return await transaction(async (tx) => ({
    scanned: rows.length,
    categorized: await fileRows(tx, userId, rules, rows),
  }));
}

// --- "Always use this category for this payee" ------------------------------

/** Shorter names would be found inside unrelated ones. */
const MIN_PAYEE_LENGTH = 3;

/** A payee name as it is compared: rules ignore case, and spaces around it say nothing. */
const fold = (name: string | null) => name?.trim().toLowerCase() ?? "";

/**
 * Whether a rule for `needle` would also catch a payee other than `payee`: rules
 * match by "contains", so "Ann" takes "Susanne" with it, on later imports too.
 */
async function catchesOtherPayees(
  userId: string,
  payee: string | null,
  needle: string,
): Promise<boolean> {
  const names = await getDB()
    .selectDistinct({ name: transactions.counterpartyName })
    .from(transactions)
    .where(
      and(eq(transactions.userId, userId), ne(transactions.source, "mirror")),
    );
  return names.some(
    ({ name }) =>
      fold(name) !== fold(payee) && contains(fold(name), needle.trim()),
  );
}

async function findPayment(userId: string, transactionId: string) {
  return await first(
    getDB()
      .select(subjectColumns)
      .from(transactions)
      .where(
        and(
          eq(transactions.userId, userId),
          eq(transactions.id, transactionId),
        ),
      )
      .limit(1),
  );
}

/**
 * The rule that files this payee's payments of the same direction; null when
 * the payment has no name to go by.
 */
function payeeRule(
  categoryId: string,
  payment: { amount: number; counterpartyName: string | null },
): (RuleInput & { counterpartyContains: string }) | null {
  const payee = payment.counterpartyName?.trim().slice(0, 100).trim() ?? "";
  if (payee.length < MIN_PAYEE_LENGTH) return null;
  return {
    categoryId,
    priority: 100,
    counterpartyContains: payee,
    descriptionContains: null,
    counterpartyIban: null,
    amountSign:
      payment.amount < 0 ? "expense" : payment.amount > 0 ? "income" : null,
  };
}

export interface RuleOffer {
  categoryId: string;
  payee: string;
}

/**
 * What to offer after the user picked a category for a payment; null when a
 * rule would not help or would file too much: no payee, a rule covers it
 * already, it only moves money between the user's own accounts, or another
 * payee's name contains this one.
 */
export async function offerPayeeRule(
  userId: string,
  transactionId: string,
  categoryId: string | null,
): Promise<RuleOffer | null> {
  if (categoryId === null) return null;
  const payment = await findPayment(userId, transactionId);
  if (!payment || payment.source === "mirror") return null;
  const rule = payeeRule(categoryId, payment);
  if (!rule || categorize(await loadRules(userId), payment) !== null) {
    return null;
  }
  if ((await loadTransferExclusion(userId)).isTransfer(payment)) return null;
  const { counterpartyContains: payee } = rule;
  if (await catchesOtherPayees(userId, payment.counterpartyName, payee)) {
    return null;
  }
  return { categoryId, payee };
}

/**
 * Creates the rule `offerPayeeRule` offered and files the payments to exactly
 * this payee that have no category and are no transfer between own accounts.
 * Both show up in the change log and can be undone.
 */
export async function createPayeeRule(
  userId: string,
  transactionId: string,
  categoryId: string,
): Promise<{ ruleId: string; categorized: number }> {
  const payment = await findPayment(userId, transactionId);
  if (!payment) throw notFound("Transaction");
  const input =
    payment.source === "mirror" ? null : payeeRule(categoryId, payment);
  if (!input) {
    throw new LedgerError(
      "invalid",
      "This payment has no payee to make a rule for.",
    );
  }
  const { counterpartyName } = payment;
  if (
    await catchesOtherPayees(
      userId,
      counterpartyName,
      input.counterpartyContains,
    )
  ) {
    throw new LedgerError(
      "conflict",
      "A rule for this name would also file other payees.",
    );
  }
  const exclusion = await loadTransferExclusion(userId);
  const rows = (await uncategorizedRows(userId)).filter(
    (r) =>
      fold(r.counterpartyName) === fold(counterpartyName) &&
      !exclusion.isTransfer(r),
  );
  return await transaction(
    async (tx) => {
      if (categorize(await loadRules(userId), payment) !== null) {
        throw new LedgerError("conflict", "A rule already covers this payee.");
      }
      const rule = await createRule(userId, input);
      const categorized = await fileRows(
        tx,
        userId,
        await loadRules(userId),
        rows.filter((r) => ruleMatches(rule, r)),
      );
      return { ruleId: rule.id, categorized };
    },
    { lock: categoryTreeLock(userId) },
  );
}
