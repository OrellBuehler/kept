import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { listChanges } from "$lib/server/audit/list";
import { revertChange } from "$lib/server/audit/revert";
import { getTransaction } from "$lib/server/ledger/transactions";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { EXAMPLE_IBAN_OTHER } from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { createCategory } from "./categories";
import {
  createPayeeRule,
  createRule,
  listRules,
  offerPayeeRule,
} from "./rules";

useTestDB();

const category = (userId: string, name: string) =>
  createCategory(userId, {
    name,
    kind: "expense",
    parentId: null,
    color: null,
    icon: null,
  });

async function world() {
  const u = await createTestUser();
  const account = await seedAccount(u.id);
  const food = await category(u.id, "Food");
  const tx = (over: Parameters<typeof seedImportedTransaction>[2] = {}) =>
    seedImportedTransaction(u.id, account.id, {
      counterpartyName: "Example Grocer",
      ...over,
    });
  return { u, account, food, tx };
}

const categoryOf = async (userId: string, id: string) =>
  (await getTransaction(userId, id)).categoryId;

describe("offering a rule for a payee", () => {
  it("offers the payee when no rule covers the payment", async () => {
    const { u, food, tx } = await world();
    const row = await tx({ counterpartyName: "  Example Grocer " });
    expect(await offerPayeeRule(u.id, row.id, food.id)).toEqual({
      categoryId: food.id,
      payee: "Example Grocer",
    });
  });

  it("stays quiet without a category, a usable payee, or when a rule covers it", async () => {
    const { u, food, tx } = await world();
    const row = await tx();
    expect(await offerPayeeRule(u.id, row.id, null)).toBeNull();
    for (const counterpartyName of [null, "  ", "AG"]) {
      const nameless = await tx({ counterpartyName });
      expect(await offerPayeeRule(u.id, nameless.id, food.id)).toBeNull();
    }
    await createRule(u.id, {
      categoryId: food.id,
      priority: 100,
      counterpartyContains: "grocer",
      descriptionContains: null,
      counterpartyIban: null,
      amountSign: null,
    });
    expect(await offerPayeeRule(u.id, row.id, food.id)).toBeNull();
  });

  it("stays quiet for money moved between own accounts and for another user's payment", async () => {
    const { u, food, tx } = await world();
    await seedAccount(u.id, { name: "Buffer", iban: EXAMPLE_IBAN_OTHER });
    const own = await tx({ counterpartyIban: EXAMPLE_IBAN_OTHER });
    expect(await offerPayeeRule(u.id, own.id, food.id)).toBeNull();
    const other = await createTestUser();
    const row = await tx();
    expect(await offerPayeeRule(other.id, row.id, food.id)).toBeNull();
  });
});

describe("accepting the offer", () => {
  it("creates the rule and files the payee's payments without a category, undone as one", async () => {
    const { u, food, tx } = await world();
    const other = await category(u.id, "Other");
    const picked = await tx({ categoryId: food.id });
    const open = await tx();
    const sameDirection = await tx({ counterpartyName: "  EXAMPLE GROCER " });
    const refund = await tx({ amount: minor(500) });
    const filed = await tx({ categoryId: other.id });
    const unrelated = await tx({ counterpartyName: "Example Utilities" });

    const result = await createPayeeRule(u.id, picked.id, food.id);
    expect(result.categorized).toBe(2);
    expect(await listRules(u.id)).toMatchObject([
      {
        categoryId: food.id,
        counterpartyContains: "Example Grocer",
        amountSign: "expense",
      },
    ]);
    expect(await categoryOf(u.id, open.id)).toBe(food.id);
    expect(await categoryOf(u.id, sameDirection.id)).toBe(food.id);
    expect(await categoryOf(u.id, refund.id)).toBeNull();
    expect(await categoryOf(u.id, filed.id)).toBe(other.id);
    expect(await categoryOf(u.id, unrelated.id)).toBeNull();

    const [apply, created] = (await listChanges(u.id, { limit: 2 })).items;
    expect(created!.action).toBe("category_rule.create");
    expect(apply).toMatchObject({
      action: "category_rule.apply",
      after: { categorized: 2 },
    });
    await revertChange(u.id, apply!.id);
    expect(await categoryOf(u.id, open.id)).toBeNull();
    expect(await categoryOf(u.id, picked.id)).toBe(food.id);
  });

  it("never files another payee who has this name inside theirs", async () => {
    const { u, food, tx } = await world();
    const picked = await tx({ counterpartyName: "Ann", categoryId: food.id });
    const others = [
      await tx({ counterpartyName: "Susanne Example" }),
      await tx({ counterpartyName: "Annual Insurance Example" }),
    ];
    expect(await offerPayeeRule(u.id, picked.id, food.id)).toBeNull();
    await expect(createPayeeRule(u.id, picked.id, food.id)).rejects.toThrow(
      /other payees/i,
    );
    expect(await listRules(u.id)).toEqual([]);
    for (const other of others) {
      expect(await categoryOf(u.id, other.id)).toBeNull();
    }
  });

  it("leaves the payee's transfers between own accounts without a category", async () => {
    const { u, food, tx } = await world();
    await seedAccount(u.id, { name: "Buffer", iban: EXAMPLE_IBAN_OTHER });
    const picked = await tx({ categoryId: food.id });
    const same = await tx();
    const moved = await tx({ counterpartyIban: EXAMPLE_IBAN_OTHER });
    const result = await createPayeeRule(u.id, picked.id, food.id);
    expect(result.categorized).toBe(1);
    expect(await categoryOf(u.id, same.id)).toBe(food.id);
    expect(await categoryOf(u.id, moved.id)).toBeNull();
  });

  it("refuses a second rule, a foreign category and a foreign payment", async () => {
    const { u, food, tx } = await world();
    const row = await tx();
    const other = await createTestUser();
    const theirs = await category(other.id, "Theirs");
    await expect(createPayeeRule(u.id, row.id, theirs.id)).rejects.toThrow(
      /choose a category/i,
    );
    await expect(createPayeeRule(other.id, row.id, theirs.id)).rejects.toThrow(
      /not found/i,
    );
    await createPayeeRule(u.id, row.id, food.id);
    await expect(createPayeeRule(u.id, row.id, food.id)).rejects.toThrow(
      /already covers/i,
    );
    expect(await listRules(u.id)).toHaveLength(1);
  });
});
