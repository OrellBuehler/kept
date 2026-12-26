import { render } from "svelte/server";
import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { QRR, QR_IBAN } from "$lib/testing/fixtures/bills/payloads";
import BillDetails from "./BillDetails.svelte";
import PaymentCodeBody from "./PaymentCodeBody.svelte";

const bill = {
  id: "b1",
  kind: "invoice",
  status: "open",
  amount: minor(194975),
  remaining: minor(194975),
  currency: "CHF",
  creditorIban: QR_IBAN,
  reference: QRR,
  message: "Invoice 2024-0815",
  documentId: "doc1",
  issueDate: null,
  expectedAccountId: null,
  taxYear: null,
  notes: null,
  externalUrl: null,
  extraction: { source: "qr", warnings: ["Example warning"] },
};

const html = (over = {}, slipsWithoutBill = 0) =>
  render(BillDetails, {
    props: {
      data: {
        bill: { ...bill, ...over },
        accounts: [],
        links: [],
        slipsWithoutBill,
      } as never,
    },
  }).body;

const COPY = ["IBAN", "reference", "amount", "message"].map(
  (what) => `aria-label="Copy ${what}"`,
);

describe("bill details", () => {
  it.each(["open", "partially_paid"])(
    "offers to copy what a banking app asks for while %s",
    (status) => {
      const out = html({ status });
      for (const label of COPY) expect(out).toContain(label);
      expect(out).toContain("Amount to pay");
    },
  );

  it.each(["paid", "cancelled", "credit_due", "overpaid"])(
    "has no copy buttons once there is nothing to pay (%s)",
    (status) => {
      const out = html({ status });
      expect(out).not.toContain('aria-label="Copy');
      expect(out).not.toContain("Amount to pay");
    },
  );

  it("shows the amount to copy even when it is all there is", () => {
    const out = html({
      creditorIban: null,
      reference: null,
      message: null,
      extraction: null,
    });
    expect(out).toContain('aria-label="Copy amount"');
  });

  it("keeps the warnings of the PDF in view while the bill is unpaid", () => {
    expect(html()).toContain("Example warning");
    expect(html({ status: "partially_paid" })).toContain("Example warning");
    expect(html({ status: "paid" })).not.toContain("Example warning");
    expect(html({ status: "cancelled" })).not.toContain("Example warning");
  });

  it("shows the address and offers a payment file while unpaid", () => {
    const address = {
      creditorStreet: "Sample Street",
      creditorHouseNumber: "7a",
      creditorPostalCode: "8000",
      creditorTown: "Sampletown",
      creditorCountry: "CH",
    };
    expect(html(address)).toContain("Sample Street 7a, 8000 Sampletown, CH");
    expect(html()).toContain("/bills/pay?bill=b1");
    expect(html({ status: "paid" })).not.toContain("Pay with a file");
    expect(html({ kind: "credit_note" })).not.toContain("Pay with a file");
  });

  it("links to the payment slips that have no bill yet", () => {
    const link = "Add a bill for another slip";
    expect(html()).not.toContain(link);
    expect(html({}, 2)).toContain("/bills/new?document=doc1");
    expect(html({ status: "paid" }, 2)).toContain(link);
    expect(html({ status: "cancelled" }, 2)).not.toContain(link);
  });
});

describe("payment QR code", () => {
  const button = "Show QR code";

  it("is offered for an unpaid bill read from a QR code", () => {
    expect(html()).toContain(button);
    expect(html({ status: "partially_paid" })).toContain(button);
    expect(html({ status: "paid" })).not.toContain(button);
    expect(html({ documentId: null })).not.toContain(button);
    expect(
      html({ extraction: { source: "text", warnings: [] } }),
    ).not.toContain(button);
  });

  const body = (code: object) =>
    render(PaymentCodeBody, {
      props: { code: code as never },
      context: new Map(),
    }).body.replace(/<!--.*?-->|<[^>]+>|\s+/g, " ");
  const ok = {
    state: "ok",
    svg: "<svg/>",
    amount: minor(12000),
    remaining: minor(12000),
    currency: "CHF",
  };

  it("says what the code asks for and what is still open", () => {
    expect(body(ok)).toContain("The code asks for");
    expect(body(ok)).not.toContain("still open");
    expect(body({ ...ok, remaining: minor(8000) })).toContain("still open");
    expect(body({ ...ok, amount: null })).toContain("The code has no amount.");
  });

  it("shows no code for a bill that no longer fits it", () => {
    expect(body({ state: "changed" })).toContain("no longer match");
  });
});
