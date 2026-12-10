import { createRequire } from "node:module";
import path from "node:path";
import type { Content, TDocumentDefinitions } from "pdfmake/interfaces";
import { formatIban } from "../../src/lib/iban";
import { formatReference } from "../../src/lib/references";
import { EXAMPLE_IBAN_OTHER } from "../../src/lib/testing/fixtures/bill-identifiers";
import { buildPayload } from "../../src/lib/testing/fixtures/bills/payloads";
import { addDays, plain, qrr } from "../seed-demo/ledger";

const require = createRequire(import.meta.url);
const pdfmake = require("pdfmake");

const MM = 72 / 25.4;
const mm = (value: number) => value * MM;
const PAGE_HEIGHT = mm(297);
const PART_TOP = PAGE_HEIGHT - mm(105);
const NET_DAYS = 30;

interface Party {
  name: string;
  street: string;
  number: string;
  zip: string;
  town: string;
}

export interface ReviewBill {
  creditor: Party;
  debtor: Party;
  iban: string;
  reference: string;
  /** Minor units of CHF. */
  amount: number;
  invoiceNumber: string;
  invoiceDate: string;
  dueDate: string;
  message: string;
  items: { text: string; amount: number }[];
}

/** The invoice behind both bill files; its dates follow the build date. */
export function reviewBill(today: string): ReviewBill {
  const items = [
    { text: "Electricity, 310 kWh", amount: 14280 },
    { text: "Water and sewage", amount: 2815 },
    { text: "Basic fee", amount: 1340 },
  ];
  const invoiceDate = addDays(today, -3);
  return {
    creditor: {
      name: "Example Utilities AG",
      street: "Samplestrasse",
      number: "1",
      zip: "8000",
      town: "Zürich",
    },
    debtor: {
      name: "Erika Muster",
      street: "Beispielweg",
      number: "7",
      zip: "3000",
      town: "Bern",
    },
    iban: EXAMPLE_IBAN_OTHER,
    reference: qrr("260013"),
    amount: items.reduce((total, item) => total + item.amount, 0),
    invoiceNumber: "2026-1042",
    invoiceDate,
    dueDate: addDays(invoiceDate, NET_DAYS),
    message: "Invoice 2026-1042",
    items,
  };
}

const yymmdd = (date: string) => date.slice(2).replaceAll("-", "");
const dotted = (date: string) => date.split("-").reverse().join(".");

/** `1 234.50`: the grouping the QR-bill uses for amounts. */
function grouped(minorUnits: number): string {
  const [whole, fraction] = plain(minorUnits).split(".");
  return `${whole!.replace(/\B(?=(\d{3})+$)/g, " ")}.${fraction}`;
}

/** The SPC payload of the QR code (SIX Swiss Implementation Guidelines for the QR-bill, version 2.x). */
export function qrPayload(bill: ReviewBill): string {
  return buildPayload({
    iban: bill.iban,
    name: bill.creditor.name,
    line1: bill.creditor.street,
    line2: bill.creditor.number,
    postalCode: bill.creditor.zip,
    town: bill.creditor.town,
    amount: plain(bill.amount),
    currency: "CHF",
    debtor: [
      "S",
      bill.debtor.name,
      bill.debtor.street,
      bill.debtor.number,
      bill.debtor.zip,
      bill.debtor.town,
      "CH",
    ],
    referenceType: "QRR",
    reference: bill.reference,
    message: bill.message,
    billInformation: `//S1/10/${bill.invoiceNumber}/11/${yymmdd(bill.invoiceDate)}/40/0:${NET_DAYS}`,
  });
}

let fontsReady = false;
function ensureFonts() {
  if (fontsReady) return;
  const dir = path.join(
    path.dirname(require.resolve("pdfmake/package.json")),
    "fonts",
    "Roboto",
  );
  pdfmake.addFonts({
    Roboto: {
      normal: path.join(dir, "Roboto-Regular.ttf"),
      bold: path.join(dir, "Roboto-Medium.ttf"),
      italics: path.join(dir, "Roboto-Italic.ttf"),
      bolditalics: path.join(dir, "Roboto-MediumItalic.ttf"),
    },
  });
  fontsReady = true;
}

const address = (p: Party) =>
  `${p.name}\n${p.street} ${p.number}\n${p.zip} ${p.town}`;

interface Sizes {
  label: number;
  value: number;
}

/** A labelled value placed `x` and `y` millimetres from the top left corner of the payment part. */
function field(
  label: string,
  value: string,
  x: number,
  y: number,
  size: Sizes,
): Content {
  return {
    stack: [
      { text: label, bold: true, fontSize: size.label },
      { text: value, fontSize: size.value, margin: [0, 2, 0, 0] },
    ],
    absolutePosition: { x: mm(x), y: PART_TOP + mm(y) },
  };
}

function paymentPart(bill: ReviewBill): Content[] {
  const receipt: Sizes = { label: 6, value: 8 };
  const part: Sizes = { label: 8, value: 10 };
  const account = `${formatIban(bill.iban)}\n${address(bill.creditor)}`;
  const reference = formatReference(bill.reference);
  const payableBy = address(bill.debtor);
  const amount = grouped(bill.amount);

  const qrLeft = mm(67);
  const qrTop = PART_TOP + mm(17);
  const qrSize = mm(46);
  // The Swiss cross: a 7 mm black square with a white cross, on a 1 pt white border.
  const crossSize = mm(7);
  const arm = crossSize * (20 / 32);
  const thick = crossSize * (6 / 32);
  const inset = (crossSize - arm) / 2;
  const middle = (crossSize - thick) / 2;

  return [
    {
      canvas: [
        {
          type: "line",
          x1: 0,
          y1: PART_TOP,
          x2: mm(210),
          y2: PART_TOP,
          lineWidth: 0.75,
          dash: { length: 3, space: 3 },
        },
        {
          type: "line",
          x1: mm(62),
          y1: PART_TOP,
          x2: mm(62),
          y2: PAGE_HEIGHT,
          lineWidth: 0.75,
          dash: { length: 3, space: 3 },
        },
      ],
      absolutePosition: { x: 0, y: 0 },
    },

    {
      text: "Receipt",
      bold: true,
      fontSize: 11,
      absolutePosition: { x: mm(5), y: PART_TOP + mm(5) },
    },
    field("Account / Payable to", account, 5, 12, receipt),
    field("Reference", reference, 5, 36, receipt),
    field("Payable by", payableBy, 5, 46, receipt),
    field("Currency", "CHF", 5, 68, receipt),
    field("Amount", amount, 22, 68, receipt),
    {
      text: "Acceptance point",
      bold: true,
      fontSize: 6,
      absolutePosition: { x: mm(33), y: PART_TOP + mm(88) },
    },

    {
      text: "Payment part",
      bold: true,
      fontSize: 11,
      absolutePosition: { x: qrLeft, y: PART_TOP + mm(5) },
    },
    {
      qr: qrPayload(bill),
      eccLevel: "M",
      fit: qrSize,
      absolutePosition: { x: qrLeft, y: qrTop },
    },
    {
      canvas: [
        {
          type: "rect",
          x: 0,
          y: 0,
          w: crossSize + 2,
          h: crossSize + 2,
          color: "#ffffff",
        },
        {
          type: "rect",
          x: 1,
          y: 1,
          w: crossSize,
          h: crossSize,
          color: "#000000",
        },
        {
          type: "rect",
          x: 1 + inset,
          y: 1 + middle,
          w: arm,
          h: thick,
          color: "#ffffff",
        },
        {
          type: "rect",
          x: 1 + middle,
          y: 1 + inset,
          w: thick,
          h: arm,
          color: "#ffffff",
        },
      ],
      absolutePosition: {
        x: qrLeft + (qrSize - crossSize) / 2 - 1,
        y: qrTop + (qrSize - crossSize) / 2 - 1,
      },
    },
    field("Currency", "CHF", 67, 68, part),
    field("Amount", amount, 90, 68, part),

    field("Account / Payable to", account, 118, 5, part),
    field("Reference", reference, 118, 31, part),
    field("Additional information", bill.message, 118, 42, part),
    field("Payable by", payableBy, 118, 54, part),
  ] as Content[];
}

function letter(bill: ReviewBill): Content[] {
  const rows = bill.items.map((item) => [
    { text: item.text },
    { text: `CHF ${grouped(item.amount)}`, alignment: "right" as const },
  ]);
  return [
    { text: address(bill.creditor), fontSize: 10, margin: [0, 0, 0, 36] },
    { text: address(bill.debtor), fontSize: 11, margin: [300, 0, 0, 36] },
    {
      text: `Invoice ${bill.invoiceNumber}`,
      fontSize: 18,
      bold: true,
      margin: [0, 0, 0, 8],
    },
    {
      text: `Invoice date: ${dotted(bill.invoiceDate)}\nDue date: ${dotted(bill.dueDate)}\nCustomer: ${bill.debtor.name}`,
      fontSize: 10,
      margin: [0, 0, 0, 18],
    },
    {
      table: {
        widths: ["*", 110],
        body: [
          [
            { text: "Description", bold: true },
            { text: "Amount", bold: true, alignment: "right" },
          ],
          ...rows,
          [
            { text: "Total", bold: true },
            {
              text: `CHF ${grouped(bill.amount)}`,
              bold: true,
              alignment: "right",
            },
          ],
        ],
      },
      layout: "lightHorizontalLines",
      fontSize: 10,
    },
    {
      text: "Please pay by the due date with the payment part below. This is a fictional sample invoice for testing the Kept app; none of the names, accounts or amounts are real.",
      fontSize: 9,
      color: "#555555",
      margin: [0, 18, 0, 0],
    },
  ];
}

/** An A4 invoice with a Swiss QR-bill payment part; the text is selectable. */
export async function buildBillPdf(
  bill: ReviewBill,
  today: string,
): Promise<Uint8Array> {
  ensureFonts();
  const doc: TDocumentDefinitions = {
    pageSize: "A4",
    pageMargins: [mm(20), mm(20), mm(20), 0],
    info: {
      title: `Invoice ${bill.invoiceNumber}`,
      author: bill.creditor.name,
      creationDate: new Date(`${today}T00:00:00Z`),
    },
    defaultStyle: { font: "Roboto" },
    content: [...letter(bill), ...paymentPart(bill)],
  };
  return new Uint8Array(await pdfmake.createPdf(doc).getBuffer());
}

/** Renders the payment part (the bottom 105 mm of the first page, 300 dpi) of a bill PDF as PNG. */
export async function renderPaymentPartPng(
  pdf: Uint8Array,
): Promise<Uint8Array> {
  const pdfjs = await import("pdfjs-dist/legacy/build/pdf.mjs");
  const { createCanvas } = await import("@napi-rs/canvas");
  const pdfjsDir = path.dirname(require.resolve("pdfjs-dist/package.json"));
  const dir = (name: string) => path.join(pdfjsDir, name) + path.sep;
  const task = pdfjs.getDocument({
    data: pdf.slice(),
    wasmUrl: dir("wasm"),
    standardFontDataUrl: dir("standard_fonts"),
    cMapUrl: dir("cmaps"),
    iccUrl: dir("iccs"),
    cMapPacked: true,
  });
  try {
    const doc = await task.promise;
    const page = await doc.getPage(1);
    const viewport = page.getViewport({ scale: 300 / 72 });
    const full = createCanvas(
      Math.ceil(viewport.width),
      Math.ceil(viewport.height),
    );
    const context = full.getContext("2d");
    context.fillStyle = "#ffffff";
    context.fillRect(0, 0, full.width, full.height);
    await page.render({
      canvas: full as never,
      canvasContext: context as never,
      viewport,
    }).promise;
    const cropHeight = Math.round((105 / 297) * full.height);
    const crop = createCanvas(full.width, cropHeight);
    crop
      .getContext("2d")
      .drawImage(
        full,
        0,
        full.height - cropHeight,
        full.width,
        cropHeight,
        0,
        0,
        full.width,
        cropHeight,
      );
    return new Uint8Array(crop.toBuffer("image/png"));
  } finally {
    await task.destroy();
  }
}
