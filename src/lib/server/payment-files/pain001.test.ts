import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_NON_SEPA,
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_IBAN_THIRD,
  EXAMPLE_QRR,
  EXAMPLE_SCOR,
  FOREIGN_IBANS,
} from "$lib/testing/fixtures/bill-identifiers";
import {
  buildPain001,
  paymentKind,
  paymentText,
  type Payment,
  type PaymentFileContent,
} from "./pain001";
import { executionDay } from "./payment-files";

const GERMAN_IBAN = FOREIGN_IBANS[0]!;

let n = 0;
function payment(over: Partial<Payment> = {}): Payment {
  n += 1;
  return {
    endToEndId: `E-${n}`,
    instructionId: `I-${n}`,
    amount: minor(12345),
    currency: "CHF",
    executionDate: "2026-12-28",
    creditor: {
      name: "Example Supplier",
      iban: EXAMPLE_IBAN,
      street: "Sample Street",
      houseNumber: "7a",
      postalCode: "8000",
      town: "Sampletown",
      country: "CH",
    },
    reference: null,
    referenceType: "NON",
    message: null,
    ...over,
  };
}

const creditor = (over: Partial<Payment["creditor"]>): Payment["creditor"] => ({
  ...payment().creditor,
  ...over,
});

const file = (
  payments: Payment[],
  over: Partial<PaymentFileContent> = {},
): PaymentFileContent => ({
  messageId: "KEPT-0123456789abcdef01234567",
  createdAt: "2026-12-25T10:11:12",
  initiatingParty: "Sam Sample",
  debtor: { name: "Sam Sample", iban: EXAMPLE_IBAN_THIRD, bic: null },
  payments,
  ...over,
});

const build = (...payments: Payment[]) => buildPain001(file(payments));

const tags = (xml: string, name: string) =>
  [...xml.matchAll(new RegExp(`<${name}>(.*?)</${name}>`, "g"))].map(
    (m) => m[1],
  );

describe("buildPain001", () => {
  it("writes a QR reference as a structured remittance with the message", () => {
    const xml = build(
      payment({
        creditor: creditor({ iban: EXAMPLE_IBAN_OTHER }),
        reference: EXAMPLE_QRR,
        referenceType: "QRR",
        message: "Order 12",
      }),
    );
    expect(xml).toContain(
      "<RmtInf><Strd><CdtrRefInf><Tp><CdOrPrtry><Prtry>QRR</Prtry></CdOrPrtry></Tp>" +
        `<Ref>${EXAMPLE_QRR}</Ref></CdtrRefInf><AddtlRmtInf>Order 12</AddtlRmtInf></Strd></RmtInf>`,
    );
    expect(xml).not.toContain("<Ustrd>");
  });

  it("writes a whole domestic file", () => {
    const xml = build(payment({ message: "Order 12" }));
    expect(xml.startsWith('<?xml version="1.0" encoding="UTF-8"?>\n')).toBe(
      true,
    );
    expect(xml).toContain(
      'xsi:schemaLocation="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09 pain.001.001.09.ch.03.xsd"',
    );
    expect(tags(xml, "MsgId")).toEqual(["KEPT-0123456789abcdef01234567"]);
    expect(tags(xml, "CreDtTm")).toEqual(["2026-12-25T10:11:12"]);
    expect(tags(xml, "NbOfTxs")).toEqual(["1", "1"]);
    expect(tags(xml, "CtrlSum")).toEqual(["123.45", "123.45"]);
    expect(tags(xml, "BtchBookg")).toEqual(["false"]);
    expect(xml).toContain("<ChanlTp>NAME</ChanlTp><Id>Kept</Id>");
    expect(xml).toContain("<ReqdExctnDt><Dt>2026-12-28</Dt></ReqdExctnDt>");
    expect(xml).toContain(
      "<DbtrAgt><FinInstnId><ClrSysMmbId><ClrSysId><Cd>CHBCC</Cd></ClrSysId><MmbId>04835</MmbId></ClrSysMmbId></FinInstnId></DbtrAgt>",
    );
    expect(xml).toContain('<InstdAmt Ccy="CHF">123.45</InstdAmt>');
    expect(xml).toContain(
      "<Cdtr><Nm>Example Supplier</Nm><PstlAdr><StrtNm>Sample Street</StrtNm><BldgNb>7a</BldgNb>" +
        "<PstCd>8000</PstCd><TwnNm>Sampletown</TwnNm><Ctry>CH</Ctry></PstlAdr></Cdtr>",
    );
    expect(xml).toContain("<RmtInf><Ustrd>Order 12</Ustrd></RmtInf>");
    expect(xml).not.toContain("PmtTpInf");
    expect(xml).not.toContain("CdtrAgt");
  });

  it("writes a creditor reference with its issuer", () => {
    const xml = build(
      payment({ reference: EXAMPLE_SCOR, referenceType: "SCOR" }),
    );
    expect(xml).toContain(
      `<Tp><CdOrPrtry><Cd>SCOR</Cd></CdOrPrtry><Issr>ISO</Issr></Tp><Ref>${EXAMPLE_SCOR}</Ref>`,
    );
  });

  it("marks SEPA payments and drops the text next to a reference", () => {
    const xml = build(
      payment({
        currency: "EUR",
        creditor: creditor({
          iban: GERMAN_IBAN,
          country: "DE",
          name: "x".repeat(100),
        }),
        reference: EXAMPLE_SCOR,
        referenceType: "SCOR",
        message: "Order 12",
      }),
    );
    expect(xml).toContain(
      "<PmtTpInf><SvcLvl><Cd>SEPA</Cd></SvcLvl></PmtTpInf>",
    );
    expect(xml).not.toContain("AddtlRmtInf");
    expect(xml).toContain(`<Nm>${"x".repeat(70)}</Nm>`);
  });

  it("names the debtor's bank by BIC when it is a valid one", () => {
    const debtor = file([]).debtor;
    const withBic = (bic: string) =>
      buildPain001(file([payment()], { debtor: { ...debtor, bic } }));
    expect(withBic("EXAMCHZZXXX")).toContain("<BICFI>EXAMCHZZXXX</BICFI>");
    expect(withBic("EXAMCHZZXXX")).not.toContain("ClrSysMmbId");
    expect(withBic("nonsense")).toContain("ClrSysMmbId");
  });

  it("groups by date, currency and payment kind, with sums", () => {
    const sepa = {
      currency: "EUR",
      creditor: creditor({ iban: GERMAN_IBAN, country: "DE" }),
    };
    const xml = build(
      payment({ amount: minor(10) }),
      payment({ amount: minor(20) }),
      payment({ amount: minor(100000), currency: "EUR" }),
      payment({ amount: minor(5), ...sepa }),
      payment({ amount: minor(1), executionDate: "2026-12-29" }),
    );
    expect(tags(xml, "NbOfTxs")).toEqual(["5", "2", "1", "1", "1"]);
    expect(tags(xml, "CtrlSum")).toEqual([
      "1000.36",
      "0.30",
      "1000.00",
      "0.05",
      "0.01",
    ]);
    const ids = tags(xml, "PmtInfId");
    expect(new Set(ids).size).toBe(4);
    expect(ids.every((id) => /^[A-Za-z0-9-]{1,35}$/.test(id!))).toBe(true);
  });

  it("replaces and escapes characters", () => {
    const xml = build(
      payment({
        creditor: creditor({
          name: "\u201cA\u201d & <B> \u2013 C\u2019s\n\tShop \u4e2d",
          street: "\u4e2d",
          houseNumber: null,
          postalCode: null,
        }),
      }),
    );
    expect(xml).toContain(
      "<Nm>&quot;A&quot; &amp; &lt;B&gt; - C's Shop</Nm><PstlAdr><TwnNm>Sampletown</TwnNm>",
    );
    expect(xml).not.toContain("<Ustrd");
    expect(xml).not.toContain("<RmtInf");
  });

  it("cuts long texts", () => {
    const xml = build(payment({ message: "m".repeat(500) }));
    expect(tags(xml, "Ustrd")).toEqual(["m".repeat(140)]);
  });

  it("refuses what a bank would reject", () => {
    expect(() =>
      build(payment({ creditor: creditor({ iban: EXAMPLE_IBAN_OTHER }) })),
    ).toThrow("QR reference");
    expect(() => build(payment({ currency: "USD" }))).toThrow("Unsupported");
    expect(() => build(payment({ endToEndId: "not valid!" }))).toThrow(
      "identifier",
    );
    expect(() => build()).toThrow("Empty");
  });
});

describe("paymentKind", () => {
  it.each([
    [EXAMPLE_IBAN, "CHF", "domestic"],
    [EXAMPLE_IBAN, "EUR", "domestic"],
    [EXAMPLE_IBAN, "USD", null],
    [GERMAN_IBAN, "EUR", "sepa"],
    [GERMAN_IBAN, "CHF", null],
    [EXAMPLE_IBAN_NON_SEPA, "EUR", null],
  ])("%s %s", (iban, currency, kind) => {
    expect(paymentKind(iban, currency)).toBe(kind);
  });
});

describe("paymentText", () => {
  it("keeps the allowed letters and composes accents first", () => {
    expect(paymentText("Zu\u0308rich \u0218 \u20ac\u00a0x\u00ad", 70)).toBe(
      "Z\u00fcrich \u0218 \u20ac x",
    );
  });
});

describe("executionDay", () => {
  it.each([
    ["2026-12-28", "2026-12-28"],
    ["2027-01-02", "2027-01-04"],
    ["2027-01-03", "2027-01-04"],
    ["2026-01-01", "2026-12-25"],
  ])("%s becomes %s", (wanted, day) => {
    expect(executionDay(wanted, "2026-12-25")).toBe(day);
  });

  it("moves a weekend today to Monday", () => {
    expect(executionDay("2026-12-20", "2026-12-26")).toBe("2026-12-28");
  });
});
