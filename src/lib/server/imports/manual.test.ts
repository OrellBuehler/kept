import { useTestStore } from "$lib/testing/store";
import { and, eq } from "drizzle-orm";
import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import {
  billAllocations,
  changeLog,
  getDB,
  transactions,
  transfers,
} from "$lib/server/db";
import { allocate } from "$lib/server/bills/allocations";
import { createCategory } from "$lib/server/categories/categories";
import {
  createManualTransaction,
  currentBalance,
  deleteTransaction,
  updateTransaction,
} from "$lib/server/ledger";
import type { TransactionInput } from "$lib/server/ledger/schemas";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
} from "$lib/testing/fixtures/bill-identifiers";
import { buildCamt, type CamtEntry } from "$lib/testing/fixtures/camt053/build";
import { SIMPLE_CSV_PROFILE, uploadBytes } from "$lib/testing/imports";
import { seedAccount } from "$lib/testing/ledger";
import { confirmImport } from "./confirm";
import { getImportImpact, hasImportImpact, undoImport } from "./history";
import { buildPreview } from "./preview";
import { saveCsvProfile } from "./profiles";

useTestDB();
useTestStore();

async function setup() {
  const user = await createTestUser();
  const account = await seedAccount(user.id, { iban: EXAMPLE_IBAN });
  await saveCsvProfile(user.id, account.id, "CSV", SIMPLE_CSV_PROFILE);
  return { user, account };
}

const typed = (over: Partial<TransactionInput> = {}): TransactionInput => ({
  bookingDate: "2024-03-10",
  valueDate: null,
  amount: minor(-1990),
  counterpartyName: "Example Shop",
  counterpartyIban: null,
  description: null,
  reference: null,
  note: null,
  ...over,
});

const csv = (...lines: string[]) =>
  new TextEncoder().encode(
    ["Date,Counterparty,Description,Amount,Currency", ...lines, ""].join("\n"),
  );
const SHOP = "2024-03-12,EXAMPLE SHOP 4321 BASEL,Card purchase,-19.90,CHF";

const upload = (userId: string, accountId: string, ...lines: string[]) =>
  uploadBytes(userId, accountId, csv(...lines), "statement.csv");

const camt = (
  userId: string,
  accountId: string,
  entries: CamtEntry[],
  over: Partial<Parameters<typeof buildCamt>[0]> = {},
) =>
  uploadBytes(
    userId,
    accountId,
    buildCamt({ iban: EXAMPLE_IBAN, entries, ...over }),
  );

const rowsOf = async (accountId: string) =>
  await getDB()
    .select()
    .from(transactions)
    .where(eq(transactions.accountId, accountId));

describe("a payment added by hand is in the statement", () => {
  it("is shown with its row in the preview", async () => {
    const { user, account } = await setup();
    const mine = await createManualTransaction(user.id, account.id, typed());
    const preview = await buildPreview(
      user.id,
      await upload(
        user.id,
        account.id,
        SHOP,
        "2024-03-13,Sample Kiosk,,-4.50,CHF",
      ),
    );
    expect(preview.rows.map((r) => [r.status, r.manualId])).toEqual([
      ["replaces_manual", mine.id],
      ["new", null],
    ]);
    expect(preview.counts).toEqual({
      new: 2,
      replacesMirror: 0,
      replacesManual: 1,
      duplicate: 0,
      total: 2,
    });
    expect(preview.manualMatches).toEqual([
      {
        index: 1,
        tx: preview.rows[0]!.tx,
        manual: {
          id: mine.id,
          bookingDate: "2024-03-10",
          amount: -1990,
          currency: "CHF",
          counterpartyName: "Example Shop",
          description: null,
        },
      },
    ]);
  });

  it("becomes the imported payment instead of a second one", async () => {
    const { user, account } = await setup();
    const mine = await createManualTransaction(user.id, account.id, typed());
    const result = await confirmImport(
      user.id,
      await upload(user.id, account.id, SHOP),
    );
    expect(result).toMatchObject({
      newCount: 1,
      duplicateCount: 0,
      replacedManual: 1,
    });
    expect(await rowsOf(account.id)).toEqual([
      expect.objectContaining({
        id: mine.id,
        source: "import",
        importId: result.importId,
        bookingDate: "2024-03-12",
        amount: -1990,
        counterpartyName: "EXAMPLE SHOP 4321 BASEL",
        description: "Card purchase",
        note: null,
      }),
    ]);
    expect(await currentBalance(user.id, account.id, "2024-12-31")).toBe(-1990);
  });

  it("is a duplicate when the file is imported again", async () => {
    const { user, account } = await setup();
    await createManualTransaction(user.id, account.id, typed());
    await confirmImport(user.id, await upload(user.id, account.id, SHOP));
    const again = await confirmImport(
      user.id,
      await upload(user.id, account.id, SHOP),
    );
    expect(again).toMatchObject({ newCount: 0, duplicateCount: 1 });
    expect(await rowsOf(account.id)).toHaveLength(1);
  });

  it("stays one payment when the phone sends it again after the import", async () => {
    const { user, account } = await setup();
    const requestId = crypto.randomUUID();
    const send = () =>
      createManualTransaction(user.id, account.id, typed(), null, requestId);
    const mine = await send();
    await confirmImport(user.id, await upload(user.id, account.id, SHOP));
    expect((await send()).id).toBe(mine.id);
    expect(await rowsOf(account.id)).toHaveLength(1);
  });

  it("is not added when the phone first gets through after the import", async () => {
    const { user, account } = await setup();
    await confirmImport(
      user.id,
      await upload(
        user.id,
        account.id,
        "2024-03-09,EXAMPLE SHOP 4321 BASEL,Card purchase,-19.90,CHF",
        SHOP,
      ),
    );
    const rows = await rowsOf(account.id);
    const send = (over: Partial<TransactionInput> = {}) =>
      createManualTransaction(
        user.id,
        account.id,
        typed(over),
        null,
        crypto.randomUUID(),
      );
    const booked = rows.find((r) => r.bookingDate === "2024-03-12")!;
    expect((await send()).id).toBe(booked.id);
    expect(await rowsOf(account.id)).toEqual(rows);

    // Booked before this payment was made, and another amount.
    await send({ bookingDate: "2024-03-13" });
    await send({ amount: minor(-1995) });
    expect(await rowsOf(account.id)).toHaveLength(4);
  });

  it("keeps its bill, category, note and tax year", async () => {
    const { user, account } = await setup();
    const category = await createCategory(user.id, {
      name: "Home",
      kind: "expense",
      parentId: null,
      color: null,
      icon: null,
    });
    const mine = await createManualTransaction(
      user.id,
      account.id,
      typed({ note: "for the kitchen" }),
      category.id,
    );
    await getDB()
      .update(transactions)
      .set({ taxYear: 2023, deductionYear: 2023 })
      .where(eq(transactions.id, mine.id));
    const bill = await seedBill(user.id, { amount: minor(1990) });
    await allocate(user.id, bill.id, mine.id, minor(1990), "user");
    await confirmImport(user.id, await upload(user.id, account.id, SHOP));
    expect(await rowsOf(account.id)).toEqual([
      expect.objectContaining({
        id: mine.id,
        source: "import",
        note: "for the kitchen",
        categoryId: category.id,
        taxYear: 2023,
        deductionYear: 2023,
      }),
    ]);
    expect(await getDB().select().from(billAllocations)).toEqual([
      expect.objectContaining({
        billId: bill.id,
        transactionId: mine.id,
        amount: 1990,
      }),
    ]);
  });

  it.each([
    [{ counterpartyName: "Lunch" }, "Lunch"],
    [
      { counterpartyName: "Example Shop", description: "Birthday cake" },
      "Birthday cake",
    ],
    [{ counterpartyName: "Lunch", note: "with a friend" }, "with a friend"],
    [{ counterpartyName: "Example Shop", description: "card" }, null],
  ])("keeps what the bank's text does not say: %o", async (over, note) => {
    const { user, account } = await setup();
    await createManualTransaction(user.id, account.id, typed(over));
    await confirmImport(user.id, await upload(user.id, account.id, SHOP));
    expect(await rowsOf(account.id)).toEqual([
      expect.objectContaining({ source: "import", note }),
    ]);
  });

  it("keeps typed fields that the file leaves empty", async () => {
    const { user, account } = await setup();
    await createManualTransaction(
      user.id,
      account.id,
      typed({ counterpartyIban: EXAMPLE_IBAN_OTHER, reference: "Order 17" }),
    );
    await confirmImport(
      user.id,
      await camt(user.id, account.id, [
        { date: "2024-03-11", amount: "19.90", sign: "DBIT", ref: "R1" },
      ]),
    );
    expect(await rowsOf(account.id)).toEqual([
      expect.objectContaining({
        source: "import",
        externalId: "acsr:R1",
        counterpartyName: "Example Shop",
        counterpartyIban: EXAMPLE_IBAN_OTHER,
        description: "Example booking",
        reference: "Order 17",
      }),
    ]);
  });

  it("does not count towards the balance twice in the preview", async () => {
    const { user, account } = await setup();
    await createManualTransaction(user.id, account.id, typed());
    const preview = await buildPreview(
      user.id,
      await camt(
        user.id,
        account.id,
        [{ date: "2024-03-11", amount: "19.90", sign: "DBIT", ref: "R1" }],
        {
          opening: { amount: "100.00", date: "2024-03-01" },
          closing: { amount: "80.10", date: "2024-03-31" },
        },
      ),
    );
    expect(preview.counts.replacesManual).toBe(1);
    expect(preview.balanceWarnings).toEqual([]);
  });

  it("keeps both when the user says they are different payments", async () => {
    const { user, account } = await setup();
    const mine = await createManualTransaction(user.id, account.id, typed());
    const other = await createManualTransaction(
      user.id,
      account.id,
      typed({ bookingDate: "2024-03-08" }),
    );
    const result = await confirmImport(
      user.id,
      await upload(user.id, account.id, SHOP),
      { separate: new Set([mine.id]) },
    );
    expect(result).toMatchObject({ newCount: 1, replacedManual: 0 });
    const rows = await rowsOf(account.id);
    expect(rows).toHaveLength(3);
    // Nor does the row move on to a payment the user was not asked about.
    for (const id of [mine.id, other.id]) {
      expect(rows.find((r) => r.id === id)).toMatchObject({ source: "manual" });
    }
  });

  it("leaves other accounts, other users and imported payments alone", async () => {
    const { user, account } = await setup();
    const second = await seedAccount(user.id, { name: "Second" });
    await createManualTransaction(user.id, second.id, typed());
    const stranger = await createTestUser();
    const theirs = await seedAccount(stranger.id);
    await createManualTransaction(stranger.id, theirs.id, typed());
    await confirmImport(user.id, await upload(user.id, account.id, SHOP));
    const later = await buildPreview(
      user.id,
      await upload(
        user.id,
        account.id,
        "2024-03-13,EXAMPLE SHOP 4321 BASEL,Card purchase,-19.90,CHF",
      ),
    );
    expect(later.rows.map((r) => r.status)).toEqual(["new"]);
    expect((await rowsOf(second.id)).map((r) => r.source)).toEqual(["manual"]);
    expect((await rowsOf(theirs.id)).map((r) => r.source)).toEqual(["manual"]);
  });

  it("records how many payments it matched", async () => {
    const { user, account } = await setup();
    await createManualTransaction(user.id, account.id, typed());
    const done = await confirmImport(
      user.id,
      await upload(user.id, account.id, SHOP),
    );
    await undoImport(user.id, done.importId);
    const entry = async (action: "import.confirm" | "import.undo") =>
      (
        await getDB()
          .select({ before: changeLog.before, after: changeLog.after })
          .from(changeLog)
          .where(
            and(
              eq(changeLog.action, action),
              eq(changeLog.entityId, done.importId),
            ),
          )
      )[0]!;
    expect((await entry("import.confirm")).after).toMatchObject({
      newCount: 1,
      replacedManual: 1,
    });
    expect((await entry("import.undo")).before).toMatchObject({
      removedTransactions: 0,
      restoredManual: 1,
    });
  });
});

describe("undoing the import", () => {
  it("brings the payment back as it was typed, with what was changed since", async () => {
    const { user, account } = await setup();
    const mine = await createManualTransaction(
      user.id,
      account.id,
      typed({ counterpartyName: "Lunch", valueDate: "2024-03-09" }),
    );
    const [before] = await rowsOf(account.id);
    const bill = await seedBill(user.id, { amount: minor(1990) });
    const done = await confirmImport(
      user.id,
      await upload(
        user.id,
        account.id,
        SHOP,
        "2024-03-13,Sample Kiosk,,-4.50,CHF",
      ),
    );
    await allocate(user.id, bill.id, mine.id, minor(1990), "user");

    const impact = await getImportImpact(user.id, done.importId);
    expect(impact).toMatchObject({
      transactions: 1,
      billAllocations: 0,
      restored: 1,
    });
    expect(hasImportImpact(impact)).toBe(false);

    expect(await undoImport(user.id, done.importId)).toMatchObject({
      removedTransactions: 1,
      restoredManual: 1,
    });
    expect(await rowsOf(account.id)).toEqual([
      { ...before, updatedAt: expect.any(Date) },
    ]);
    expect(await getDB().select().from(billAllocations)).toHaveLength(1);

    const again = await confirmImport(
      user.id,
      await upload(user.id, account.id, SHOP),
    );
    expect(again).toMatchObject({ newCount: 1, replacedManual: 1 });
  });

  it("keeps a note written after the import", async () => {
    const { user, account } = await setup();
    const mine = await createManualTransaction(
      user.id,
      account.id,
      typed({ note: "typed" }),
    );
    const done = await confirmImport(
      user.id,
      await upload(user.id, account.id, SHOP),
    );
    await updateTransaction(user.id, mine.id, { note: "later" });
    await undoImport(user.id, done.importId);
    expect(await rowsOf(account.id)).toEqual([
      expect.objectContaining({ source: "manual", note: "later" }),
    ]);
  });
});

describe("transfers of a payment added by hand", () => {
  it("keeps the link, and the mirror follows the bank's date", async () => {
    const { user, account } = await setup();
    const savings = await seedAccount(user.id, {
      name: "Savings",
      type: "savings",
      iban: EXAMPLE_IBAN_OTHER,
      openingDate: "2024-01-01",
      fillFromTransfers: true,
    });
    const mine = await createManualTransaction(
      user.id,
      account.id,
      typed({
        amount: minor(-10000),
        counterpartyIban: EXAMPLE_IBAN_OTHER,
      }),
    );
    const [mirror] = await rowsOf(savings.id);
    const done = await confirmImport(
      user.id,
      await camt(user.id, account.id, [
        {
          date: "2024-03-12",
          amount: "100.00",
          sign: "DBIT",
          ref: "R1",
          counterpartyIban: EXAMPLE_IBAN_OTHER,
        },
      ]),
    );
    expect(done).toMatchObject({ newCount: 1, replacedManual: 1 });
    expect(await rowsOf(savings.id)).toEqual([
      expect.objectContaining({ id: mirror!.id, bookingDate: "2024-03-12" }),
    ]);
    const links = await getDB().select().from(transfers);
    expect(links).toEqual([
      expect.objectContaining({
        outTransactionId: mine.id,
        inTransactionId: mirror!.id,
        status: "linked",
      }),
    ]);

    await undoImport(user.id, done.importId);
    expect(await rowsOf(savings.id)).toEqual([
      expect.objectContaining({ id: mirror!.id, bookingDate: "2024-03-10" }),
    ]);
  });
});

describe("a transfer between two real payments", () => {
  it("stays when the bank's date is further from the other side than the typed one", async () => {
    const { user, account } = await setup();
    const savings = await seedAccount(user.id, {
      name: "Savings",
      type: "savings",
      iban: EXAMPLE_IBAN_OTHER,
    });
    await confirmImport(
      user.id,
      await uploadBytes(
        user.id,
        savings.id,
        buildCamt({
          iban: EXAMPLE_IBAN_OTHER,
          entries: [
            { date: "2024-03-06", amount: "100.00", sign: "CRDT", ref: "S1" },
          ],
        }),
      ),
    );
    await createManualTransaction(
      user.id,
      account.id,
      typed({ amount: minor(-10000), counterpartyIban: EXAMPLE_IBAN_OTHER }),
    );
    const before = await getDB().select().from(transfers);
    expect(before).toEqual([
      expect.objectContaining({ status: "linked", method: "paired" }),
    ]);
    const done = await confirmImport(
      user.id,
      await camt(user.id, account.id, [
        {
          date: "2024-03-14",
          amount: "100.00",
          sign: "DBIT",
          ref: "R1",
          counterpartyIban: EXAMPLE_IBAN_OTHER,
        },
      ]),
    );
    expect(done.replacedManual).toBe(1);
    expect((await getDB().select().from(transfers)).map((t) => t.id)).toEqual([
      before[0]!.id,
    ]);
    await undoImport(user.id, done.importId);
    expect((await getDB().select().from(transfers)).map((t) => t.id)).toEqual([
      before[0]!.id,
    ]);
  });
});

describe("after an import took the payment over", () => {
  it("it can no longer be deleted by hand", async () => {
    const { user, account } = await setup();
    const mine = await createManualTransaction(user.id, account.id, typed());
    await confirmImport(user.id, await upload(user.id, account.id, SHOP));
    await expect(deleteTransaction(user.id, mine.id)).rejects.toThrow(
      /Delete the import instead/,
    );
    expect(await rowsOf(account.id)).toHaveLength(1);
  });
});
