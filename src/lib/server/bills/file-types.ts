/** What a file is, judged by its first bytes; the declared type is never trusted. */
import { LedgerError } from "$lib/server/ledger/errors";

export const FILE_EXTENSIONS: Readonly<Record<string, string>> = {
  "application/pdf": ".pdf",
  "image/jpeg": ".jpg",
  "image/png": ".png",
  "image/webp": ".webp",
};

export const RECEIPT_TYPE_MESSAGE =
  "Choose a PDF or a photo (JPEG, PNG or WebP).";
export const HEIC_MESSAGE =
  "This photo format (HEIC) is not supported. Save it as JPEG.";

const HEIC_BRANDS = ["heic", "heix", "hevc", "hevx", "heim", "heis", "mif1"];

const latin1 = (bytes: Uint8Array, from: number, to: number) =>
  new TextDecoder("latin1").decode(bytes.subarray(from, to));

const startsWith = (bytes: Uint8Array, magic: readonly number[]) =>
  magic.every((b, i) => bytes[i] === b);

export function hasPdfMagic(bytes: Uint8Array): boolean {
  let i = 0;
  while (
    i < bytes.length &&
    i < 64 &&
    [0x20, 0x09, 0x0a, 0x0d].includes(bytes[i]!)
  )
    i++;
  return latin1(bytes, i, i + 5) === "%PDF-";
}

export function detectFileType(bytes: Uint8Array): string | null {
  if (hasPdfMagic(bytes)) return "application/pdf";
  if (startsWith(bytes, [0xff, 0xd8, 0xff])) return "image/jpeg";
  if (startsWith(bytes, [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) {
    return "image/png";
  }
  if (latin1(bytes, 0, 4) === "RIFF" && latin1(bytes, 8, 12) === "WEBP") {
    return "image/webp";
  }
  return null;
}

function isHeic(bytes: Uint8Array): boolean {
  return (
    latin1(bytes, 4, 8) === "ftyp" &&
    HEIC_BRANDS.includes(latin1(bytes, 8, 12)) &&
    // AVIF shares the generic `mif1` brand.
    !latin1(bytes, 12, 32).includes("avif")
  );
}

/** The type of a receipt file; refuses everything else. */
export function sniffReceiptType(bytes: Uint8Array): string {
  const type = detectFileType(bytes);
  if (type) return type;
  throw new LedgerError(
    "invalid",
    isHeic(bytes) ? HEIC_MESSAGE : RECEIPT_TYPE_MESSAGE,
    "file",
  );
}

export function extensionMatches(fileName: string, mimeType: string): boolean {
  const name = fileName.toLowerCase();
  if (mimeType === "image/jpeg" && name.endsWith(".jpeg")) return true;
  return name.endsWith(FILE_EXTENSIONS[mimeType]!);
}
