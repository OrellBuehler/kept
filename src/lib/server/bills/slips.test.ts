import { describe, expect, it } from "vitest";
import { slipsWarning } from "$lib/bill-slips";
import { minor } from "$lib/money";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { useTestStore } from "$lib/testing/store";
import { buildBillPdf } from "$lib/testing/fixtures/bills/pdf";
import {
  QRR,
  QR_IBAN,
  buildPayload,
} from "$lib/testing/fixtures/bills/payloads";
import { createBill, deleteBill } from "./bills";
import { storeDocument } from "./documents";
import { draftForDocument } from "./extraction";
import { billsBySlip, matchingSlip, type SlipValues } from "./slips";

const values = (over: Partial<SlipValues> = {}): SlipValues => ({
  creditorIban: QR_IBAN,
  reference: QRR,
  amount: minor(100000),
  currency: "CHF",
  message: null,
  ...over,
});

describe("billsBySlip", () => {
  const rates = [1, 2, 3].map((n) => values({ message: `Instalment ${n}` }));

  it("gives a bill to the slip with its message, else to the first like it", () => {
    expect(
      billsBySlip(rates, [{ id: "b", ...values({ message: "Instalment 2" }) }]),
    ).toEqual([null, "b", null]);
    expect(
      billsBySlip(rates, [
        { id: "a", ...values({ message: "typed by hand" }) },
        { id: "b", ...values({ message: "Instalment 1" }) },
      ]),
    ).toEqual(["b", "a", null]);
  });

  it("gives no bill to a slip when several fit, or the reference, account or currency differ", () => {
    const others = [
      values({ amount: minor(1) }),
      values({ reference: null }),
      values({ creditorIban: null }),
      values({ currency: "EUR" }),
    ].map((v, i) => ({ id: String(i), ...v }));
    expect(billsBySlip(rates, others)).toEqual([null, null, null]);
  });
});

describe("billsBySlip after an edit", () => {
  const rates = [1, 2, 3].map((n) => values({ message: `Instalment ${n}` }));
  const open = [
    values({ amount: minor(300000), reference: "A" }),
    values({ amount: null, reference: "B" }),
  ];
  const bill = (id: string, over: Partial<SlipValues>) => ({
    id,
    ...values(over),
  });

  it("finds the one slip with the reference, such as an amount typed by hand", () => {
    const typed = bill("b", { amount: minor(5000), reference: "B" });
    expect(billsBySlip(open, [typed])).toEqual([null, "b"]);
  });

  it("finds the one slip with the message when the reference fits several", () => {
    const edited = bill("b", {
      amount: minor(99900),
      message: "Instalment 2",
    });
    expect(billsBySlip(rates, [edited])).toEqual([null, "b", null]);
  });

  it("does not guess between two bills, and leaves a taken slip alone", () => {
    const one = bill("one", { amount: minor(1), reference: "B" });
    const two = bill("two", { amount: minor(2), reference: "B" });
    expect(billsBySlip(open, [one, two])).toEqual([null, null]);
    const exact = bill("exact", { amount: null, reference: "B" });
    expect(billsBySlip(open, [one, exact])).toEqual([null, "exact"]);
  });
});

describe("matchingSlip", () => {
  const slips = [
    values({ amount: minor(300000), reference: "A" }),
    values({ reference: "B", message: "Instalment 1" }),
    values({ reference: "B", message: "Instalment 2" }),
  ];

  it("prefers the same message, then a reference only one slip has", () => {
    expect(matchingSlip(slips, slips[2]!)).toBe(2);
    expect(matchingSlip(slips, values({ reference: "B" }))).toBe(1);
    expect(matchingSlip(slips, values({ reference: "A" }))).toBe(0);
    expect(matchingSlip(slips, values({ reference: "Z" }))).toBeNull();
  });
});

const slip = (amount: string, message: string) =>
  buildPayload({ amount, message, billInformation: "" });

/** A full amount and two instalments; the last instalment is prefilled. */
const slipsPdf = () =>
  buildBillPdf({
    qrPayload: slip("2000.00", "Full amount"),
    slipPages: [
      [slip("1000.00", "Instalment 1")],
      [slip("1000.00", "Instalment 2")],
    ],
  });

describe("draftForDocument with several slips", () => {
  useTestDB();
  useTestStore();

  const setup = async () => {
    const user = await createTestUser();
    const doc = await storeDocument(
      user.id,
      await slipsPdf(),
      "tax.pdf",
      "application/pdf",
    );
    return { user, doc };
  };

  const billFor = (
    userId: string,
    documentId: string,
    message: string,
    amount = 100000,
  ) =>
    createBill(
      userId,
      {
        kind: "invoice",
        creditorName: "Example Energy Ltd",
        creditorIban: QR_IBAN,
        amount: minor(amount),
        currency: "CHF",
        issueDate: null,
        dueDate: null,
        reference: QRR,
        referenceType: "QRR",
        message,
        invoiceNumber: null,
        expectedAccountId: null,
        notes: null,
        taxYear: null,
      },
      { documentId },
    );

  it("lists the slips and fills in the chosen one", async () => {
    const { user, doc } = await setup();
    const first = await draftForDocument(user.id, doc.id);
    expect(first.draft).toMatchObject({
      amount: "1000.00",
      message: "Instalment 2",
    });
    expect(first.slips).toEqual(
      [
        [1, 200000, false],
        [2, 100000, false],
        [3, 100000, true],
      ].map(([number, amount, selected]) => ({
        number,
        page: number,
        amount,
        currency: "CHF",
        creditorName: "Example Energy Ltd",
        reference: QRR,
        message:
          number === 1 ? "Full amount" : `Instalment ${Number(number) - 1}`,
        selected,
        billId: null,
      })),
    );
    expect(first.extraction.warnings).toEqual([slipsWarning(3)]);

    const full = await draftForDocument(user.id, doc.id, { slip: 1 });
    expect(full.draft).toMatchObject({
      amount: "2000.00",
      message: "Full amount",
    });
    expect(full.slips.map((s) => s.selected)).toEqual([true, false, false]);
    const outOfRange = await draftForDocument(user.id, doc.id, { slip: 9 });
    expect(outOfRange.draft?.message).toBe("Instalment 2");
  });

  it("knows the slip of a bill whose amount was changed", async () => {
    const { user, doc } = await setup();
    const bill = await billFor(user.id, doc.id, "Instalment 2", 99900);
    const next = await draftForDocument(user.id, doc.id);
    expect(next.slips.map((s) => s.billId)).toEqual([null, null, bill.id]);
    expect(next.draft?.message).toBe("Full amount");
  });

  it("moves on to a slip without a bill", async () => {
    const { user, doc } = await setup();
    const bill = await billFor(user.id, doc.id, "Instalment 2");
    const next = await draftForDocument(user.id, doc.id);
    expect(next.draft?.message).toBe("Full amount");
    expect(next.slips.map((s) => s.billId)).toEqual([null, null, bill.id]);
    await deleteBill(user.id, bill.id);
  });

  it("returns no list for a PDF with one slip", async () => {
    const user = await createTestUser();
    const doc = await storeDocument(
      user.id,
      await buildBillPdf({ qrPayload: buildPayload() }),
      "one.pdf",
      "application/pdf",
    );
    expect((await draftForDocument(user.id, doc.id)).slips).toEqual([]);
  });

  it("never reads another user's document", async () => {
    const { user, doc } = await setup();
    await draftForDocument(user.id, doc.id);
    const other = await createTestUser();
    await expect(draftForDocument(other.id, doc.id)).rejects.toThrow(
      /not found/i,
    );
  });
});
