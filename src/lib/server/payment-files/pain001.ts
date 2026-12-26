/**
 * Builds an ISO 20022 pain.001.001.09 credit transfer file following the Swiss
 * Payment Standards. Pure: no database, no clock.
 */
import { isQrIban, normalizeIban } from "$lib/iban";
import {
  currencyExponent,
  minor,
  toDecimalString,
  type Minor,
} from "$lib/money";
import { version } from "../../../../package.json";

const NAMESPACE = "urn:iso:std:iso:20022:tech:xsd:pain.001.001.09";
const SCHEMA = "pain.001.001.09.ch.03.xsd";

const SEPA_COUNTRIES = new Set(
  (
    "AD AL AT BE BG CY CZ DE DK EE ES FI FR GB GI GR HR HU IE IS IT LT LU LV " +
    "MC MD ME MK MT NL NO PL PT RO RS SE SI SK SM VA"
  ).split(" "),
);

/** domestic: to a Swiss or Liechtenstein IBAN. */
export type PaymentKind = "domestic" | "sepa";

export function paymentKind(
  iban: string,
  currency: string,
): PaymentKind | null {
  const country = normalizeIban(iban).slice(0, 2);
  if (country === "CH" || country === "LI") {
    return currency === "CHF" || currency === "EUR" ? "domestic" : null;
  }
  return currency === "EUR" && SEPA_COUNTRIES.has(country) ? "sepa" : null;
}

const REPLACEMENTS: readonly [RegExp, string][] = [
  [/[\u2018\u2019\u201a\u201b\u2032]/g, "'"],
  [/[\u201c\u201d\u201e\u201f\u2033]/g, '"'],
  [/[\u2010-\u2015\u2212]/g, "-"],
  [/\u2026/g, "..."],
];
const NOT_ALLOWED =
  /[^\u0020-\u007e\u00a1-\u00ac\u00ae-\u017f\u0218-\u021b\u20ac]/g;

/** Text in the character set of the Swiss Payment Standards, at most `max` long. */
export function paymentText(value: string | null, max: number): string {
  let out = (value ?? "").normalize("NFC");
  for (const [from, to] of REPLACEMENTS) out = out.replace(from, to);
  out = out
    .replace(/\s+/g, " ")
    .replace(NOT_ALLOWED, "")
    .replace(/ {2,}/g, " ")
    .trim();
  return out.slice(0, max).trim();
}

export interface PaymentParty {
  name: string;
  iban: string;
}

export interface PaymentCreditor extends PaymentParty {
  street: string | null;
  houseNumber: string | null;
  postalCode: string | null;
  town: string;
  country: string;
}

export interface Payment {
  endToEndId: string;
  instructionId: string;
  amount: Minor;
  currency: string;
  /** YYYY-MM-DD */
  executionDate: string;
  creditor: PaymentCreditor;
  reference: string | null;
  referenceType: "QRR" | "SCOR" | "NON" | null;
  message: string | null;
}

export interface PaymentFileContent {
  messageId: string;
  /** Local time, `YYYY-MM-DDTHH:MM:SS`. */
  createdAt: string;
  initiatingParty: string;
  debtor: PaymentParty & { bic: string | null };
  payments: readonly Payment[];
}

const escapeXml = (value: string) =>
  value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");

/** An element with text; nothing at all when the text is empty. */
const leaf = (name: string, value: string, attributes = "") =>
  value === "" ? "" : `<${name}${attributes}>${escapeXml(value)}</${name}>`;

const node = (name: string, ...children: string[]) => {
  const inner = children.join("");
  return inner === "" ? "" : `<${name}>${inner}</${name}>`;
};

const identifier = (value: string) => {
  if (!/^[A-Za-z0-9-]{1,35}$/.test(value)) {
    throw new Error("Invalid identifier in payment file");
  }
  return value;
};

const account = (name: string, iban: string) =>
  node(name, node("Id", leaf("IBAN", normalizeIban(iban))));

function controlSum(payments: readonly Payment[]): string {
  const digits = Math.max(...payments.map((p) => currencyExponent(p.currency)));
  const total = payments.reduce(
    (sum, p) => sum + p.amount * 10 ** (digits - currencyExponent(p.currency)),
    0,
  );
  return toDecimalString(minor(total), digits);
}

function debtorAgent({ iban, bic }: PaymentFileContent["debtor"]): string {
  const id =
    bic !== null && /^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$/.test(bic)
      ? leaf("BICFI", bic)
      : node(
          "ClrSysMmbId",
          node("ClrSysId", leaf("Cd", "CHBCC")),
          leaf("MmbId", normalizeIban(iban).slice(4, 9)),
        );
  return node("DbtrAgt", node("FinInstnId", id));
}

function remittance(p: Payment, kind: PaymentKind): string {
  const reference =
    p.referenceType === "QRR" || p.referenceType === "SCOR"
      ? paymentText(p.reference, 35)
      : "";
  if (isQrIban(p.creditor.iban) && (p.referenceType !== "QRR" || !reference)) {
    throw new Error("A QR-IBAN needs a QR reference");
  }
  const message = paymentText(p.message, 140);
  if (reference === "") return node("RmtInf", leaf("Ustrd", message));
  const type =
    p.referenceType === "QRR"
      ? node("CdOrPrtry", leaf("Prtry", "QRR"))
      : node("CdOrPrtry", leaf("Cd", "SCOR")) + leaf("Issr", "ISO");
  return node(
    "RmtInf",
    node(
      "Strd",
      node("CdtrRefInf", node("Tp", type), leaf("Ref", reference)),
      // SEPA allows no additional text next to a reference.
      kind === "domestic" ? leaf("AddtlRmtInf", message) : "",
    ),
  );
}

function transfer(p: Payment, kind: PaymentKind): string {
  const c = p.creditor;
  return node(
    "CdtTrfTxInf",
    node(
      "PmtId",
      leaf("InstrId", identifier(p.instructionId)),
      leaf("EndToEndId", identifier(p.endToEndId)),
    ),
    node(
      "Amt",
      leaf(
        "InstdAmt",
        toDecimalString(p.amount, currencyExponent(p.currency)),
        ` Ccy="${escapeXml(p.currency)}"`,
      ),
    ),
    node(
      "Cdtr",
      leaf("Nm", paymentText(c.name, kind === "sepa" ? 70 : 140)),
      node(
        "PstlAdr",
        leaf("StrtNm", paymentText(c.street, 70)),
        leaf("BldgNb", paymentText(c.houseNumber, 16)),
        leaf("PstCd", paymentText(c.postalCode, 16)),
        leaf("TwnNm", paymentText(c.town, 35)),
        leaf("Ctry", c.country),
      ),
    ),
    account("CdtrAcct", c.iban),
    remittance(p, kind),
  );
}

export function buildPain001(file: PaymentFileContent): string {
  if (file.payments.length === 0) throw new Error("Empty payment file");
  const messageId = identifier(file.messageId);
  const groups = new Map<string, { kind: PaymentKind; payments: Payment[] }>();
  for (const p of file.payments) {
    const kind = paymentKind(p.creditor.iban, p.currency);
    if (kind === null) throw new Error("Unsupported payment");
    const key = `${p.executionDate} ${p.currency} ${kind}`;
    const group = groups.get(key);
    if (group) group.payments.push(p);
    else groups.set(key, { kind, payments: [p] });
  }

  const header = node(
    "GrpHdr",
    leaf("MsgId", messageId),
    leaf("CreDtTm", file.createdAt),
    leaf("NbOfTxs", String(file.payments.length)),
    leaf("CtrlSum", controlSum(file.payments)),
    node(
      "InitgPty",
      leaf("Nm", paymentText(file.initiatingParty, 70)),
      node(
        "CtctDtls",
        node("Othr", leaf("ChanlTp", "NAME"), leaf("Id", "Kept")),
        node("Othr", leaf("ChanlTp", "VRSN"), leaf("Id", version)),
      ),
    ),
  );

  const blocks = [...groups]
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([, { kind, payments }], i) =>
      node(
        "PmtInf",
        leaf("PmtInfId", identifier(`${messageId.slice(0, 30)}-P${i + 1}`)),
        leaf("PmtMtd", "TRF"),
        // One debit per bill, so that each one can be matched to its bill.
        leaf("BtchBookg", "false"),
        leaf("NbOfTxs", String(payments.length)),
        leaf("CtrlSum", controlSum(payments)),
        kind === "sepa"
          ? node("PmtTpInf", node("SvcLvl", leaf("Cd", "SEPA")))
          : "",
        node("ReqdExctnDt", leaf("Dt", payments[0]!.executionDate)),
        node("Dbtr", leaf("Nm", paymentText(file.debtor.name, 70))),
        account("DbtrAcct", file.debtor.iban),
        debtorAgent(file.debtor),
        ...payments.map((p) => transfer(p, kind)),
      ),
    );

  return (
    '<?xml version="1.0" encoding="UTF-8"?>\n' +
    `<Document xmlns="${NAMESPACE}" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="${NAMESPACE} ${SCHEMA}">` +
    node("CstmrCdtTrfInitn", header, ...blocks) +
    "</Document>\n"
  );
}
