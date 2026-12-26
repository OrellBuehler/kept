import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { allocate } from "$lib/server/bills/allocations";
import { setBillCancelled } from "$lib/server/bills/bills";
import { updatePreferences } from "$lib/server/preferences";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_SCOR,
} from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { calendarFeed } from "./feed";

useTestDB();

const feed = async (userId: string, showAmounts = false) =>
  (
    await calendarFeed({ userId, showAmounts, origin: "https://kept.test" })
  ).replaceAll("\r\n ", "");

const summaries = (ics: string) =>
  [...ics.matchAll(/^SUMMARY:(.*)\r$/gm)].map((m) => m[1]);

async function pay(userId: string, billId: string, amount: number) {
  const account = await seedAccount(userId, { name: `Account ${billId}` });
  const tx = await seedImportedTransaction(userId, account.id, {
    amount: minor(-amount),
  });
  await allocate(userId, billId, tx.id, minor(amount), "user");
}

describe("calendarFeed", () => {
  it("lists open and partly paid invoices with a due date", async () => {
    const u = await createTestUser();
    const open = await seedBill(u.id, {
      creditorName: "Open",
      dueDate: "2020-01-31",
    });
    const partly = await seedBill(u.id, {
      creditorName: "Partly",
      dueDate: "2027-03-01",
    });
    await pay(u.id, partly.id, 4000);
    const paid = await seedBill(u.id, {
      creditorName: "Paid",
      dueDate: "2027-02-01",
    });
    await pay(u.id, paid.id, 10000);
    const cancelled = await seedBill(u.id, {
      creditorName: "Cancelled",
      dueDate: "2027-02-01",
    });
    await setBillCancelled(u.id, cancelled.id, true);
    await seedBill(u.id, { creditorName: "No date" });
    await seedBill(u.id, {
      kind: "credit_note",
      creditorName: "Credit",
      dueDate: "2027-02-01",
    });

    const ics = await feed(u.id);
    expect(summaries(ics)).toEqual(["Pay Open", "Pay Partly"]);
    expect(ics).toContain(`UID:bill-${open.id}@kept`);
    // Overdue bills stay on their due date.
    expect(ics).toContain("DTSTART;VALUE=DATE:20200131");
    expect(ics).toContain(`URL:https://kept.test/bills/${open.id}`);
  });

  it("shows the remaining amount only when asked, in the owner's format", async () => {
    const u = await createTestUser();
    await updatePreferences(u.id, { locale: "de-CH" });
    const bill = await seedBill(u.id, {
      creditorName: null,
      amount: minor(128500),
      dueDate: "2027-01-10",
    });
    await pay(u.id, bill.id, 100000);

    const without = await feed(u.id);
    expect(summaries(without)).toEqual(["Pay a bill"]);
    expect(without).not.toMatch(/CHF|285\.00/);
    expect(summaries(await feed(u.id, true))).toEqual([
      `Pay a bill · ${new Intl.NumberFormat("de-CH", { style: "currency", currency: "CHF" }).format(285)}`,
    ]);
  });

  it("leaves the amount out of a bill that has none", async () => {
    const u = await createTestUser();
    await seedBill(u.id, { amount: null, dueDate: "2027-01-10" });
    expect(summaries(await feed(u.id, true))).toEqual(["Pay Example Supplier"]);
  });

  it("describes a bill by invoice number and link, never IBAN or reference", async () => {
    const u = await createTestUser();
    const bill = await seedBill(u.id, {
      dueDate: "2027-01-10",
      invoiceNumber: "INV-7",
      creditorIban: EXAMPLE_IBAN,
      reference: EXAMPLE_SCOR,
      referenceType: "SCOR",
      message: "private message",
      notes: "private note",
    });
    const ics = await feed(u.id, true);
    expect(ics).toContain(
      `DESCRIPTION:Invoice number: INV-7\\nOpen in Kept: https://kept.test/bills/${bill.id}`,
    );
    expect(ics).not.toContain(EXAMPLE_IBAN);
    expect(ics).not.toContain(EXAMPLE_SCOR);
    expect(ics).not.toContain("private");
  });

  it("is stable and never shows another user's bills", async () => {
    const a = await createTestUser();
    const b = await createTestUser();
    await seedBill(b.id, { creditorName: "Theirs", dueDate: "2027-01-10" });
    const ics = await feed(a.id);
    expect(ics).not.toContain("Theirs");
    expect(ics).not.toContain("BEGIN:VEVENT");
    expect(await feed(b.id)).toBe(await feed(b.id));
  });
});
