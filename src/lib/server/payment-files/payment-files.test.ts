import { eq } from "drizzle-orm";
import { describe, expect, it, vi } from "vitest";
import { minor } from "$lib/money";
import { listChanges, revertChange, runAsActor } from "$lib/server/audit";
import { createBill, deleteBill, getBill } from "$lib/server/bills/bills";
import { storeDocument } from "$lib/server/bills/documents";
import { allocateFromInput } from "$lib/server/bills/allocations";
import * as suggestions from "$lib/server/bills/suggestions";
import { paymentFileItems, paymentFiles } from "$lib/server/db";
import { createInstitution } from "$lib/server/ledger/institutions";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { useTestDB } from "$lib/testing/db";
import { billInput, seedBill } from "$lib/testing/bills";
import { createTestUser } from "$lib/testing/auth";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_IBAN_THIRD,
  EXAMPLE_QRR,
} from "$lib/testing/fixtures/bill-identifiers";
import { buildPayload } from "$lib/testing/fixtures/bills/payloads";
import { buildBillPdf } from "$lib/testing/fixtures/bills/pdf";
import { useTestStore } from "$lib/testing/store";
import { fillAddressesFromDocuments } from "./addresses";
import {
  createPaymentFile,
  discardPaymentFile,
  payableBills,
  payingAccounts,
  recentPaymentFiles,
} from "./payment-files";
import { paymentFileSchema, type PaymentFileInput } from "./schemas";

const ctx = useTestDB();
useTestStore();

const NOW = new Date(2026, 11, 25, 10, 0, 0);
const TODAY = "2026-12-25";

const address = {
  creditorStreet: "Sample Street",
  creditorHouseNumber: "7",
  creditorPostalCode: "8000",
  creditorTown: "Sampletown",
  creditorCountry: "CH",
};

async function world() {
  const user = await createTestUser();
  const account = await seedAccount(user.id, {
    name: "Everyday",
    type: "current",
    currency: "CHF",
    iban: EXAMPLE_IBAN_THIRD,
  });
  const bill = await seedBill(user.id, {
    creditorIban: EXAMPLE_IBAN,
    dueDate: "2027-01-09",
    invoiceNumber: "INV-1",
    ...address,
  });
  return { userId: user.id, account, bill };
}

const input = (
  accountId: string,
  billIds: string[],
  over: Partial<PaymentFileInput> = {},
): PaymentFileInput => ({
  accountId,
  billIds,
  repeatBillIds: [],
  debtorName: "Sam Sample",
  when: "due",
  date: null,
  ...over,
});

describe("payableBills", () => {
  it("lists unpaid invoices with what blocks them", async () => {
    const { userId, bill } = await world();
    const bare = await seedBill(userId, {
      creditorName: "No Details",
      amount: null,
      dueDate: "2026-12-01",
    });
    const qr = await seedBill(userId, {
      creditorIban: EXAMPLE_IBAN_OTHER,
      currency: "CHF",
      ...address,
    });
    const usd = await seedBill(userId, {
      creditorIban: EXAMPLE_IBAN,
      currency: "USD",
      ...address,
    });
    await seedBill(userId, { kind: "credit_note" });

    const { bills, paidCheckFailed } = await payableBills(userId, TODAY);
    expect(paidCheckFailed).toBe(false);
    expect(bills.map((b) => b.id).slice(0, 2)).toEqual([bare.id, bill.id]);
    expect(bills).toHaveLength(4);
    const codes = (id: string) =>
      bills.find((b) => b.id === id)!.problems.map((p) => p.code);
    expect(codes(bill.id)).toEqual([]);
    expect(codes(bare.id)).toEqual(["no_iban", "no_amount", "no_address"]);
    expect(codes(qr.id)).toEqual(["reference"]);
    expect(codes(usd.id)).toEqual(["unsupported"]);
    expect(bills[0]!.overdue).toBe(true);
  });

  it("flags a bill whose payment is probably made already", async () => {
    const { userId, account, bill } = await world();
    await seedImportedTransaction(userId, account.id, {
      amount: minor(-10000),
      bookingDate: "2026-12-20",
      counterpartyIban: EXAMPLE_IBAN,
      counterpartyName: "Example Supplier",
    });
    const { bills } = await payableBills(userId, TODAY);
    expect(bills.find((b) => b.id === bill.id)!.maybePaid).toBe(true);
  });

  it("flags two equal bills when one payment fits both", async () => {
    const { userId, account, bill } = await world();
    const next = await seedBill(userId, {
      creditorIban: EXAMPLE_IBAN,
      dueDate: "2027-01-10",
      ...address,
    });
    await seedImportedTransaction(userId, account.id, {
      amount: minor(-10000),
      bookingDate: "2026-12-20",
      counterpartyIban: EXAMPLE_IBAN,
      counterpartyName: "Example Supplier",
    });
    const { bills } = await payableBills(userId, TODAY);
    expect(bills.filter((b) => b.maybePaid).map((b) => b.id)).toEqual([
      bill.id,
      next.id,
    ]);
  });

  it("still lists the bills when that check fails", async () => {
    const { userId } = await world();
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const check = vi
      .spyOn(suggestions, "previewMatching")
      .mockRejectedValue(new Error("boom"));
    const result = await payableBills(userId, TODAY);
    expect(result.paidCheckFailed).toBe(true);
    expect(result.bills).toHaveLength(1);
    check.mockRestore();
    warn.mockRestore();
  });

  it("shows nothing of another user", async () => {
    await world();
    const other = await createTestUser();
    expect((await payableBills(other.id, TODAY)).bills).toEqual([]);
    expect(await recentPaymentFiles(other.id)).toEqual([]);
  });
});

describe("payingAccounts", () => {
  it("offers own accounts with an ordinary Swiss IBAN", async () => {
    const { userId, account } = await world();
    await seedAccount(userId, {
      name: "No IBAN",
      type: "cash",
      currency: "CHF",
    });
    await seedAccount(userId, {
      name: "QR",
      type: "current",
      currency: "CHF",
      iban: EXAMPLE_IBAN_OTHER,
    });
    const found = await payingAccounts(userId);
    expect(found.accounts.map((a) => a.id)).toEqual([account.id]);
    expect(found.defaultAccountId).toBe(account.id);

    const other = await createTestUser();
    expect(await payingAccounts(other.id)).toEqual({
      accounts: [],
      defaultAccountId: null,
    });
  });
});

describe("createPaymentFile", () => {
  it("creates a file, marks the bill and records the change", async () => {
    const { userId, account, bill } = await world();
    const created = await createPaymentFile(
      userId,
      input(account.id, [bill.id]),
      NOW,
    );
    expect(created.fileName).toBe("kept-payments-2026-12-25.xml");
    expect(created.count).toBe(1);
    // Due on a Saturday.
    expect(created.xml).toContain("<Dt>2027-01-11</Dt>");
    expect(created.xml).toContain("<Ustrd>INV-1</Ustrd>");

    const [listed] = (await payableBills(userId, TODAY)).bills;
    expect(listed!.lastFile).toMatchObject({ executionDate: "2027-01-11" });
    expect(await recentPaymentFiles(userId)).toMatchObject([
      { id: created.id, accountName: "Everyday", count: 1 },
    ]);
    const [change] = (await listChanges(userId)).items;
    expect(change).toMatchObject({
      action: "payment_file.create",
      summary: "Everyday",
    });
    expect(change!.after!.items).toHaveLength(1);
  });

  it("uses the BIC of the account's bank", async () => {
    const { userId, bill } = await world();
    const bank = await createInstitution(userId, {
      name: "Example Bank",
      bic: "EXAMCHZZ",
      color: null,
    });
    const account = await seedAccount(userId, {
      name: "Second",
      type: "current",
      currency: "CHF",
      iban: EXAMPLE_IBAN,
      institutionId: bank.id,
    });
    const { xml } = await createPaymentFile(
      userId,
      input(account.id, [bill.id], { when: "date", date: "2027-01-05" }),
      NOW,
    );
    expect(xml).toContain("<BICFI>EXAMCHZZ</BICFI>");
    expect(xml).toContain("<Dt>2027-01-05</Dt>");
  });

  it("pays what is left and overdue bills today or the Monday after", async () => {
    const { userId, account } = await world();
    const bill = await seedBill(userId, {
      creditorIban: EXAMPLE_IBAN_OTHER,
      reference: EXAMPLE_QRR,
      referenceType: "QRR",
      amount: minor(10000),
      dueDate: "2026-12-01",
      ...address,
    });
    const paid = await seedImportedTransaction(userId, account.id, {
      amount: minor(-2500),
      bookingDate: "2026-12-02",
    });
    await allocateFromInput(userId, bill.id, paid.id, "25.00", "user");

    const { xml } = await createPaymentFile(
      userId,
      input(account.id, [bill.id]),
      NOW,
    );
    expect(xml).toContain('<InstdAmt Ccy="CHF">75.00</InstdAmt>');
    expect(xml).toContain("<Dt>2026-12-25</Dt>");
    expect(xml).not.toContain("<Ustrd>");
  });

  it("names the first bill with a problem and writes nothing", async () => {
    const { userId, account, bill } = await world();
    const bad = await seedBill(userId, { creditorName: "No Details" });
    await expect(
      createPaymentFile(userId, input(account.id, [bill.id, bad.id]), NOW),
    ).rejects.toThrow("No Details: Add the IBAN to pay to.");
    expect(await ctx.db.select().from(paymentFiles)).toEqual([]);
  });

  it("refuses dates in the past or too far ahead", async () => {
    const { userId, account, bill } = await world();
    for (const date of ["2026-12-24", "2027-12-26"]) {
      await expect(
        createPaymentFile(
          userId,
          input(account.id, [bill.id], { when: "date", date }),
          NOW,
        ),
      ).rejects.toMatchObject({ field: "date" });
    }
    const far = await seedBill(userId, {
      creditorIban: EXAMPLE_IBAN,
      dueDate: "2028-06-01",
      ...address,
    });
    await expect(
      createPaymentFile(userId, input(account.id, [far.id]), NOW),
    ).rejects.toThrow("more than a year");
  });

  it("pays a bill of an earlier file only when that was confirmed", async () => {
    const { userId, account, bill } = await world();
    await createPaymentFile(userId, input(account.id, [bill.id]), NOW);
    await expect(
      createPaymentFile(userId, input(account.id, [bill.id]), NOW),
    ).rejects.toMatchObject({
      code: "conflict",
      message: expect.stringContaining("already in a payment file"),
    });
    expect(await recentPaymentFiles(userId)).toHaveLength(1);
    await createPaymentFile(
      userId,
      input(account.id, [bill.id], { repeatBillIds: [bill.id] }),
      NOW,
    );
    expect(await recentPaymentFiles(userId)).toHaveLength(2);
  });

  it("does not use another user's account or bill", async () => {
    const { userId, account, bill } = await world();
    const stranger = (await createTestUser()).id;
    await expect(
      createPaymentFile(stranger, input(account.id, [bill.id]), NOW),
    ).rejects.toMatchObject({ code: "not_found" });
    const theirs = await createBill(
      (await createTestUser()).id,
      billInput({ creditorIban: EXAMPLE_IBAN, ...address }),
    );
    await expect(
      createPaymentFile(userId, input(account.id, [theirs.id]), NOW),
    ).rejects.toMatchObject({ code: "not_found" });
  });
});

describe("discarding", () => {
  it("removes the marker, only for the owner, and can be undone", async () => {
    const { userId, account, bill } = await world();
    const actor = { kind: "web" as const, userId };
    const { id } = await createPaymentFile(
      userId,
      input(account.id, [bill.id]),
      NOW,
    );
    const stranger = await createTestUser();
    await expect(discardPaymentFile(stranger.id, id)).rejects.toMatchObject({
      code: "not_found",
    });
    await runAsActor(actor, () => discardPaymentFile(userId, id));
    expect(await ctx.db.select().from(paymentFileItems)).toEqual([]);

    const [deleted] = (await listChanges(userId)).items;
    expect(deleted!.action).toBe("payment_file.delete");
    await revertChange(userId, deleted!.id);
    expect(await ctx.db.select().from(paymentFileItems)).toHaveLength(1);
  });

  it("can undo the creation from the change log", async () => {
    const { userId, account, bill } = await world();
    await createPaymentFile(userId, input(account.id, [bill.id]), NOW);
    const [created] = (await listChanges(userId)).items;
    await revertChange(userId, created!.id);
    expect(
      await ctx.db
        .select()
        .from(paymentFiles)
        .where(eq(paymentFiles.userId, userId)),
    ).toEqual([]);
  });

  it("forgets the items of a deleted bill until it is restored", async () => {
    const { userId, account, bill } = await world();
    await createPaymentFile(userId, input(account.id, [bill.id]), NOW);
    const before = (await payableBills(userId, TODAY)).bills[0]!.lastFile;
    await deleteBill(userId, bill.id);
    expect(await ctx.db.select().from(paymentFileItems)).toEqual([]);
    await revertChange(userId, (await listChanges(userId)).items[0]!.id);
    expect((await payableBills(userId, TODAY)).bills[0]!.lastFile).toEqual(
      before,
    );
  });

  it("restores a bill whose file was discarded meanwhile", async () => {
    const { userId, account, bill } = await world();
    const { id } = await createPaymentFile(
      userId,
      input(account.id, [bill.id]),
      NOW,
    );
    await deleteBill(userId, bill.id);
    const [deleted] = (await listChanges(userId)).items;
    await discardPaymentFile(userId, id);
    await revertChange(userId, deleted!.id);
    expect((await payableBills(userId, TODAY)).bills[0]!.lastFile).toBeNull();
  });
});

describe("paymentFileSchema", () => {
  const form = {
    accountId: "a",
    billIds: ["x", "x", "y"],
    debtorName: " Sam ",
    when: "due",
    date: "",
  };
  it("refuses a name that no bank could read", () => {
    const parse = (debtorName: string) =>
      paymentFileSchema.safeParse({
        accountId: "a",
        billIds: ["b"],
        debtorName,
        when: "due",
        date: "",
      });
    expect(parse("\u0421\u044d\u043c").error?.issues[0]?.message).toMatch(
      /Latin letters/,
    );
    expect(parse("").error?.issues.map((i) => i.message)).toEqual([
      "Enter your name.",
    ]);
    expect(parse("Zoë Müller").success).toBe(true);
  });

  it("deduplicates the bills", () => {
    expect(paymentFileSchema.parse(form)).toMatchObject({
      billIds: ["x", "y"],
      debtorName: "Sam",
      date: null,
    });
  });
  it.each([
    { billIds: [] },
    { billIds: Array.from({ length: 201 }, (_, i) => `b${i}`) },
    { debtorName: "  " },
    { debtorName: "x".repeat(71) },
    { when: "date" },
  ])("rejects %j", (over) => {
    expect(paymentFileSchema.safeParse({ ...form, ...over }).success).toBe(
      false,
    );
  });
});

describe("fillAddressesFromDocuments", () => {
  async function withPdf(userId: string) {
    const bytes = await buildBillPdf({ qrPayload: buildPayload() });
    return (await storeDocument(userId, bytes, "bill.pdf", "application/pdf"))
      .id;
  }

  it("reads the address from the stored PDF when the IBAN is the same", async () => {
    const { userId } = await world();
    const documentId = await withPdf(userId);
    const bill = await createBill(
      userId,
      billInput({
        creditorIban: EXAMPLE_IBAN_OTHER,
        reference: EXAMPLE_QRR,
        referenceType: "QRR",
      }),
      { documentId },
    );
    const other = await createBill(
      userId,
      billInput({ creditorIban: EXAMPLE_IBAN }),
      { documentId },
    );
    const none = await seedBill(userId);

    const stranger = await createTestUser();
    expect(await fillAddressesFromDocuments(stranger.id, [bill.id])).toEqual({
      filled: 0,
      notFound: 1,
    });

    expect(
      await fillAddressesFromDocuments(userId, [bill.id, other.id, none.id]),
    ).toEqual({ filled: 1, notFound: 2 });
    const filled = await getBill(userId, bill.id);
    expect(filled.creditorTown).not.toBeNull();
    expect(filled.creditorCountry).toBe("CH");
    expect((await getBill(userId, other.id)).creditorTown).toBeNull();
    const [change] = (await listChanges(userId)).items;
    expect(change).toMatchObject({ action: "bill.update", entityId: bill.id });
    await revertChange(userId, change!.id);
    expect((await getBill(userId, bill.id)).creditorTown).toBeNull();
  });
});
