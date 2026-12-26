import { minorToInput } from "$lib/amount-input";
import type {
  BillKind,
  BillReferenceType,
  BillStatusName,
} from "$lib/bill-types";
import { formatIban, normalizeIban } from "$lib/iban";
import type { Minor } from "$lib/money";
import { formatReference } from "$lib/references";

export const STATUS_LABELS: Record<BillStatusName, string> = {
  open: "Still to pay",
  partially_paid: "Partially paid",
  paid: "Paid",
  overpaid: "Overpaid",
  credit_due: "Waiting for refund",
  cancelled: "Cancelled",
};

export const KIND_LABELS: Record<BillKind, string> = {
  invoice: "Invoice",
  credit_note: "Credit note",
};

/** Token-friendly badge colours, one distinct hue per status. */
export const STATUS_CLASSES: Record<BillStatusName, string> = {
  open: "border-border bg-secondary text-secondary-foreground",
  partially_paid:
    "border-transparent bg-amber-100 text-amber-900 dark:bg-amber-400/15 dark:text-amber-300",
  paid: "border-transparent bg-emerald-100 text-emerald-900 dark:bg-emerald-400/15 dark:text-emerald-300",
  overpaid:
    "border-transparent bg-sky-100 text-sky-900 dark:bg-sky-400/15 dark:text-sky-300",
  credit_due:
    "border-transparent bg-violet-100 text-violet-900 dark:bg-violet-400/15 dark:text-violet-300",
  cancelled: "border-border bg-muted text-muted-foreground line-through",
};

const plural = (n: number, unit: string) => `${n} ${unit}${n === 1 ? "" : "s"}`;

/** "3 days overdue", "Due in 5 days"; null when the hint would add nothing. */
export function dueHint(bill: {
  dueInDays: number | null;
  overdue: boolean;
  status: BillStatusName;
}): string | null {
  if (bill.dueInDays === null) return null;
  if (bill.overdue) return `${plural(-bill.dueInDays, "day")} overdue`;
  if (bill.status !== "open" && bill.status !== "partially_paid") return null;
  if (bill.dueInDays === 0) return "Due today";
  if (bill.dueInDays === 1) return "Due tomorrow";
  if (bill.dueInDays > 1) return `Due in ${bill.dueInDays} days`;
  return null;
}

/** The creditor's address on the bill form, in the order it is written. */
export const ADDRESS_FIELDS = [
  "creditorStreet",
  "creditorHouseNumber",
  "creditorPostalCode",
  "creditorTown",
  "creditorCountry",
] as const;

export type AddressValues = Record<(typeof ADDRESS_FIELDS)[number], string>;

const EMPTY_ADDRESS: AddressValues = {
  creditorStreet: "",
  creditorHouseNumber: "",
  creditorPostalCode: "",
  creditorTown: "",
  creditorCountry: "",
};

export function addressValues(
  from: Partial<Record<keyof AddressValues, string | null>>,
): AddressValues {
  return Object.fromEntries(
    ADDRESS_FIELDS.map((key) => [key, from[key] ?? ""]),
  ) as AddressValues;
}

/** "Sample Street 7a, 8000 Sampletown, CH"; "" without any part. */
export function formatAddress(
  from: Partial<Record<keyof AddressValues, string | null>>,
): string {
  const a = addressValues(from);
  return [
    [a.creditorStreet, a.creditorHouseNumber],
    [a.creditorPostalCode, a.creditorTown],
    [a.creditorCountry],
  ]
    .map((part) => part.filter((v) => v !== "").join(" "))
    .filter((part) => part !== "")
    .join(", ");
}

export interface AddressState {
  address: AddressValues;
  /** The IBAN the address in the form belongs to, "" for none yet. */
  owner: string;
  /** An address taken out because the IBAN changed, kept to put it back. */
  removed: { owner: string; address: AddressValues } | null;
}

export function addressState(
  iban: string,
  address: AddressValues,
): AddressState {
  return { address, owner: normalizeIban(iban), removed: null };
}

/**
 * An address belongs to the creditor of one IBAN: another IBAN takes it out,
 * and the old IBAN brings it back unless a new one was typed meanwhile.
 */
export function addressForIban(
  state: AddressState,
  iban: string,
): AddressState {
  const next = normalizeIban(iban);
  const empty = ADDRESS_FIELDS.every((key) => state.address[key].trim() === "");
  if (next === "") return state;
  if (state.removed && next === state.removed.owner && empty) {
    return { address: state.removed.address, owner: next, removed: null };
  }
  if (empty || state.owner === "" || next === state.owner) {
    return { ...state, owner: next };
  }
  return {
    address: { ...EMPTY_ADDRESS },
    owner: next,
    removed: { owner: state.owner, address: state.address },
  };
}

/** Form fields of the bill form; other error keys are folded into the form error. */
export const BILL_FIELDS = [
  "kind",
  "creditorName",
  "creditorIban",
  ...ADDRESS_FIELDS,
  "amount",
  "currency",
  "issueDate",
  "dueDate",
  "reference",
  "referenceType",
  "message",
  "invoiceNumber",
  "expectedAccountId",
  "notes",
  "taxYear",
  "documentId",
] as const;

export const REFERENCE_TYPE_LABELS: Record<BillReferenceType | "", string> = {
  "": "Detect automatically",
  QRR: "QR reference (QRR)",
  SCOR: "Creditor reference (SCOR)",
  NON: "No reference (NON)",
};

/** Everything the bill form edits, as the strings typed into the inputs. */
export interface BillFormValues extends AddressValues {
  kind: BillKind;
  creditorName: string;
  creditorIban: string;
  amount: string;
  currency: string;
  issueDate: string;
  dueDate: string;
  reference: string;
  referenceType: BillReferenceType | "";
  message: string;
  invoiceNumber: string;
  expectedAccountId: string;
  notes: string;
  taxYear: string;
}

export function emptyBillValues(currency = "CHF"): BillFormValues {
  return {
    kind: "invoice",
    creditorName: "",
    creditorIban: "",
    ...EMPTY_ADDRESS,
    amount: "",
    currency,
    issueDate: "",
    dueDate: "",
    reference: "",
    referenceType: "",
    message: "",
    invoiceNumber: "",
    expectedAccountId: "",
    notes: "",
    taxYear: "",
  };
}

export function billToFormValues(bill: {
  kind: BillKind;
  creditorName: string | null;
  creditorIban: string | null;
  creditorStreet: string | null;
  creditorHouseNumber: string | null;
  creditorPostalCode: string | null;
  creditorTown: string | null;
  creditorCountry: string | null;
  amount: Minor | null;
  currency: string;
  issueDate: string | null;
  dueDate: string | null;
  reference: string | null;
  referenceType: BillReferenceType | null;
  message: string | null;
  invoiceNumber: string | null;
  expectedAccountId: string | null;
  notes: string | null;
  taxYear: number | null;
}): BillFormValues {
  return {
    kind: bill.kind,
    creditorName: bill.creditorName ?? "",
    creditorIban: bill.creditorIban ? formatIban(bill.creditorIban) : "",
    ...addressValues(bill),
    amount:
      bill.amount === null ? "" : minorToInput(bill.amount, bill.currency),
    currency: bill.currency,
    issueDate: bill.issueDate ?? "",
    dueDate: bill.dueDate ?? "",
    reference: bill.reference ? formatReference(bill.reference) : "",
    referenceType: bill.referenceType ?? "",
    message: bill.message ?? "",
    invoiceNumber: bill.invoiceNumber ?? "",
    expectedAccountId: bill.expectedAccountId ?? "",
    notes: bill.notes ?? "",
    taxYear: bill.taxYear === null ? "" : String(bill.taxYear),
  };
}

const PDF_KEYS = [
  "creditorName",
  "creditorIban",
  "amount",
  "issueDate",
  "dueDate",
  "reference",
  "referenceType",
  "message",
  "invoiceNumber",
] as const;

/**
 * Overlays the values read from a PDF onto the stored bill for review.
 * Only fields the PDF actually yielded replace stored ones; kind is never
 * changed, and currency only from a QR code (the text fallback defaults it)
 * and only while no payments are linked.
 */
export function mergeRereadDraft(
  base: BillFormValues,
  draft: Partial<BillFormValues>,
  opts: { source: "qr" | "text" | "none"; hasAllocations: boolean },
): BillFormValues {
  const out = { ...base };
  for (const key of PDF_KEYS) {
    const value = draft[key];
    if (value !== undefined && value !== "") {
      (out as Record<string, string>)[key] = value;
    }
  }
  // Parts of two addresses must not be mixed, so it is taken as a whole.
  if (draft.creditorTown) Object.assign(out, addressValues(draft));
  if (out.creditorIban) out.creditorIban = formatIban(out.creditorIban);
  if (out.reference) out.reference = formatReference(out.reference);
  if (opts.source === "qr" && !opts.hasAllocations && draft.currency) {
    out.currency = draft.currency;
  }
  return out;
}
