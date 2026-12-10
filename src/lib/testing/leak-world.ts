import type { HiddenField } from "$lib/api-tokens";
import { minor } from "$lib/money";
import { allocate } from "$lib/server/bills/allocations";
import { todayLocal } from "$lib/server/bills/dates";
import {
  createBudget,
  createCategory,
  createRule,
  ruleInputSchema,
} from "$lib/server/categories";
import { addDays } from "$lib/server/dashboard/dates";
import { createPlannedItem } from "$lib/server/forecast";
import { syncRecurring } from "$lib/server/recurring";
import {
  addTaxCredit,
  setTransactionTaxYear,
  upsertTaxYear,
} from "$lib/server/tax";
import {
  taxCreditInputSchema,
  taxYearInputSchema,
} from "$lib/server/tax/schemas";
import { createTestUser } from "./auth";
import { seedBill } from "./bills";
import {
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_IBAN_THIRD,
  EXAMPLE_QRR,
} from "./fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "./ledger";

/**
 * Values that exist in the leak world, by the group that must hide them. They
 * are distinctive on purpose: a test that finds none of them in a serialized
 * answer has proof that nothing of that group got through.
 */
export const LEAK_VALUES: Record<HiddenField, string[]> = {
  amounts: [
    "73918.46",
    "48172.53",
    "62041.17",
    "39022.88",
    "84507.31",
    "33029.11",
    "55555.55",
    "51339.07",
    "13868.64",
    "7391846",
    "4817253",
    "6204117",
    "3902288",
    "8450731",
    "3302911",
    "5555555",
    "5133907",
    "1386864",
  ],
  counterparties: [
    "Zephyrwerk Quasar",
    "Oberon Tuchhandel",
    "Tuchhandel",
    "Vantablack Treuhand",
    "Mondscheinwerk",
    "Zinnoberkasse",
    "Steueramt Zinnoberstadt",
  ],
  account_numbers: [
    EXAMPLE_IBAN_OTHER,
    EXAMPLE_IBAN_THIRD,
    EXAMPLE_QRR,
    "RE-7731-ZQ",
    "Ref-ZQ-90817",
  ],
  descriptions: [
    "Quartalsabrechnung Heliotrop",
    "Gutschrift Orchideenfeld",
    "Mitteilung Jupiterlicht",
    "Abo Nebelhorn",
    "Veranlagung Sonnenfinsternis",
    "Heliotrop",
  ],
  notes: ["Notiz Kolibri", "Bemerkung Nachtigall", "Ferienkasse Umbra"],
};

/** Another user's data too: it must never show up, with or without hidden fields. */
export async function buildLeakWorld() {
  const user = await createTestUser();
  const other = await createTestUser();
  const today = todayLocal();
  const soon = addDays(today, 10);

  const checking = await seedAccount(user.id, { name: "Checking" });
  const savings = await seedAccount(user.id, {
    name: "Savings",
    type: "savings",
  });
  const food = await createCategory(user.id, {
    name: "Food",
    kind: "expense",
    parentId: null,
    color: null,
    icon: null,
  });
  const extra = await createCategory(user.id, {
    name: "Extra",
    kind: "expense",
    parentId: null,
    color: null,
    icon: null,
  });

  const pay = (over: Parameters<typeof seedImportedTransaction>[2]) =>
    seedImportedTransaction(user.id, checking.id, over);

  const t1 = await pay({
    bookingDate: "2026-03-10",
    amount: minor(-4817253),
    counterpartyName: "Zephyrwerk Quasar AG",
    description: "Quartalsabrechnung Heliotrop 7731",
    note: "Notiz Kolibri privat",
    reference: "Ref-ZQ-90817",
    categoryId: food.id,
  });
  const t2 = await pay({
    bookingDate: "2026-03-11",
    amount: minor(7391846),
    counterpartyName: "Oberon Tuchhandel",
    description: "Gutschrift Orchideenfeld",
  });
  const t3 = await pay({
    bookingDate: "2026-03-12",
    amount: minor(-1000),
    counterpartyName: "Vantablack Treuhand",
    description: "Zahlung",
    reference: EXAMPLE_QRR,
  });
  const tax = await pay({
    bookingDate: "2025-06-01",
    amount: minor(-5133907),
    counterpartyName: "Steueramt Zinnoberstadt",
    description: "Akonto",
  });
  for (const [i, month] of ["01", "02", "03", "04"].entries()) {
    await pay({
      bookingDate: `2026-${month}-05`,
      amount: minor(-3302911),
      counterpartyName: "Mondscheinwerk GmbH",
      description: "Abo Nebelhorn 5521",
      externalId: `recurring-${i}`,
    });
  }
  await syncRecurring(user.id);

  const bill = await seedBill(user.id, {
    creditorName: "Vantablack Treuhand",
    creditorIban: EXAMPLE_IBAN_OTHER,
    reference: EXAMPLE_QRR,
    referenceType: "QRR",
    amount: minor(6204117),
    message: "Mitteilung Jupiterlicht 8842",
    invoiceNumber: "RE-7731-ZQ",
    notes: "Bemerkung Nachtigall",
    issueDate: "2026-03-01",
    dueDate: soon,
  });
  const spare = await seedBill(user.id, {
    creditorName: "Zinnoberkasse",
    amount: minor(2500),
    dueDate: addDays(today, 20),
  });
  const allocation = await allocate(
    user.id,
    bill.id,
    t1.id,
    minor(4817253),
    "user",
  );

  await createPlannedItem(user.id, {
    accountId: checking.id,
    date: addDays(today, 5),
    direction: "expense",
    amount: "39022.88",
    currency: null,
    label: "Ferienkasse Umbra",
  });
  await createBudget(user.id, {
    categoryId: food.id,
    currency: "CHF",
    amount: minor(8450731),
  });
  const rule = await createRule(
    user.id,
    ruleInputSchema.parse({
      categoryId: extra.id,
      priority: "",
      counterpartyContains: "Tuchhandel",
      descriptionContains: "Heliotrop",
      counterpartyIban: EXAMPLE_IBAN_THIRD,
      amountSign: "",
    }),
  );
  await upsertTaxYear(
    user.id,
    taxYearInputSchema.parse({
      year: "2025",
      authority: "Steueramt Zinnoberstadt",
      currency: "CHF",
      assessedTotal: "55555.55",
      notes: "",
    }),
  );
  await setTransactionTaxYear(user.id, tax.id, 2025);
  await addTaxCredit(
    user.id,
    2025,
    taxCreditInputSchema("CHF").parse({
      bookingDate: "2025-06-02",
      amount: "51339.07",
      reference: "",
      description: "Veranlagung Sonnenfinsternis",
    }),
  );

  const otherAccount = await seedAccount(other.id, { name: "Other checking" });
  await seedImportedTransaction(other.id, otherAccount.id, {
    bookingDate: "2026-03-10",
    amount: minor(-9999),
    counterpartyName: "Foreign Shop",
  });

  return {
    user,
    other,
    checking,
    savings,
    food,
    extra,
    t1,
    t2,
    t3,
    tax,
    bill,
    spare,
    allocation,
    rule,
    today,
  };
}

export type LeakWorld = Awaited<ReturnType<typeof buildLeakWorld>>;
