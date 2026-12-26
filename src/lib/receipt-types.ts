export const MAX_RECEIPTS_PER_PAYMENT = 10;

/** For the `accept` attribute of a file input. */
export const RECEIPT_ACCEPT = "application/pdf,image/jpeg,image/png,image/webp";

export interface ReceiptView {
  id: string;
  fileName: string;
  mimeType: string;
  size: number;
  createdAt: number;
}
