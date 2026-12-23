import { createHash } from "node:crypto";
import { and, eq } from "drizzle-orm";
import { recordUpdate } from "$lib/server/audit/record";
import { first, getDB, institutions, transaction } from "$lib/server/db";
import { LedgerError, notFound } from "./errors";
import { UnsafeSvgError, sanitizeSvg } from "./svg-sanitize";

export const MAX_LOGO_BYTES = 512 * 1024;
export type LogoMime =
  "image/png" | "image/jpeg" | "image/webp" | "image/svg+xml";

const ascii = (b: Uint8Array, from: number, to: number) =>
  String.fromCharCode(...b.subarray(from, to));

/** Detects the image type from the content; the declared type and file name are ignored. */
export function sniffLogo(bytes: Uint8Array): LogoMime | null {
  if (
    bytes.length > 8 &&
    bytes[0] === 0x89 &&
    ascii(bytes, 1, 4) === "PNG" &&
    bytes[4] === 0x0d &&
    bytes[5] === 0x0a &&
    bytes[6] === 0x1a &&
    bytes[7] === 0x0a
  ) {
    return "image/png";
  }
  if (
    bytes.length > 3 &&
    bytes[0] === 0xff &&
    bytes[1] === 0xd8 &&
    bytes[2] === 0xff
  ) {
    return "image/jpeg";
  }
  if (
    bytes.length > 12 &&
    ascii(bytes, 0, 4) === "RIFF" &&
    ascii(bytes, 8, 12) === "WEBP"
  ) {
    return "image/webp";
  }
  const head = new TextDecoder("utf-8").decode(bytes.subarray(0, 2048));
  return isSvg(head) ? "image/svg+xml" : null;
}

/** Skips the comments one by one: a repeated group in the pattern takes exponential time on crafted files. */
function isSvg(head: string): boolean {
  let rest = head.replace(/^\ufeff?\s*(<\?xml[^>]*\?>)?/i, "").trimStart();
  while (rest.startsWith("<!--")) {
    const end = rest.indexOf("-->", 4);
    if (end === -1) return false;
    rest = rest.slice(end + 3).trimStart();
  }
  return /^(<!DOCTYPE[^>]*>\s*)?<svg[\s>]/i.test(rest);
}

export interface StoredLogo {
  bytes: Uint8Array;
  mime: LogoMime;
}

/** Validates an upload by content and returns what should be stored (SVGs are sanitized). */
export function prepareLogo(bytes: Uint8Array): StoredLogo {
  if (bytes.byteLength === 0) {
    throw new LedgerError("invalid", "The file is empty.", "logo");
  }
  if (bytes.byteLength > MAX_LOGO_BYTES) {
    throw new LedgerError(
      "invalid",
      `The logo is larger than ${MAX_LOGO_BYTES / 1024} KB.`,
      "logo",
    );
  }
  const mime = sniffLogo(bytes);
  if (!mime) {
    throw new LedgerError(
      "invalid",
      "Choose a PNG, JPEG, WebP or SVG image.",
      "logo",
    );
  }
  if (mime !== "image/svg+xml") return { bytes, mime };
  try {
    const clean = sanitizeSvg(
      new TextDecoder("utf-8", { fatal: true }).decode(bytes),
    );
    return { bytes: new TextEncoder().encode(clean), mime };
  } catch (err) {
    if (err instanceof UnsafeSvgError || err instanceof TypeError) {
      throw new LedgerError(
        "invalid",
        "The SVG could not be used safely.",
        "logo",
      );
    }
    throw err;
  }
}

export async function setInstitutionLogo(
  userId: string,
  id: string,
  upload: Uint8Array,
): Promise<string> {
  const { bytes, mime } = prepareLogo(upload);
  const version = createHash("sha256").update(bytes).digest("hex").slice(0, 16);
  await writeLogo(userId, id, {
    logo: Buffer.from(bytes),
    logoMime: mime,
    logoVersion: version,
  });
  return version;
}

export async function removeInstitutionLogo(
  userId: string,
  id: string,
): Promise<void> {
  await writeLogo(userId, id, {
    logo: null,
    logoMime: null,
    logoVersion: null,
  });
}

/** The change log names the image by its version only, never its bytes. */
async function writeLogo(
  userId: string,
  id: string,
  values: {
    logo: Buffer | null;
    logoMime: LogoMime | null;
    logoVersion: string | null;
  },
): Promise<void> {
  const own = and(eq(institutions.userId, userId), eq(institutions.id, id));
  await transaction(async (tx) => {
    const before = await first(
      tx
        .select({
          name: institutions.name,
          logoVersion: institutions.logoVersion,
        })
        .from(institutions)
        .where(own)
        .limit(1),
    );
    if (!before) throw notFound("Bank or provider");
    await tx.update(institutions).set(values).where(own);
    await recordUpdate(
      {
        userId,
        action: "institution.update",
        entityId: id,
        summary: before.name,
      },
      { logoVersion: before.logoVersion },
      { logoVersion: values.logoVersion },
    );
  });
}

export async function readInstitutionLogo(
  userId: string,
  id: string,
): Promise<StoredLogo & { version: string }> {
  const row = await first(
    getDB()
      .select({
        logo: institutions.logo,
        mime: institutions.logoMime,
        version: institutions.logoVersion,
      })
      .from(institutions)
      .where(and(eq(institutions.userId, userId), eq(institutions.id, id)))
      .limit(1),
  );
  if (!row) throw notFound("Bank or provider");
  if (!row.logo || !row.mime || !row.version) throw notFound("Logo");
  return {
    bytes: new Uint8Array(row.logo),
    mime: row.mime as LogoMime,
    version: row.version,
  };
}
