#!/usr/bin/env bun
/**
 * Builds the sample files for the people who review the phone apps for the app stores: a Swiss
 * QR-bill as PDF and image, a camt.053 statement and a CSV export of it, and a page that explains
 * them. Everything is synthetic, and dates are relative to the build date, so the files are not
 * committed: the Pages workflow builds them into docs/review.
 *
 *   bun scripts/review-files/build.ts <output directory> [--today YYYY-MM-DD]
 */
import { mkdir, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { parseArgs } from "node:util";
import { z } from "zod";
import { buildBillPdf, renderPaymentPartPng, reviewBill } from "./bill";
import { buildIndexHtml } from "./page";
import { buildStatementCsv, buildStatementXml } from "./statement";

const USAGE =
  "usage: bun scripts/review-files/build.ts <output directory> [--today YYYY-MM-DD]";

export type ReviewFiles = Record<string, Uint8Array | string>;

/** Every file of the set by name. The same date gives the same bytes. */
export async function buildReviewFiles(today: string): Promise<ReviewFiles> {
  const pdf = await buildBillPdf(reviewBill(today), today);
  return {
    "qr-bill.pdf": pdf,
    "qr-bill.png": await renderPaymentPartPng(pdf),
    "statement-camt053.xml": buildStatementXml(today),
    "statement.csv": buildStatementCsv(today),
    "index.html": await buildIndexHtml(today),
  };
}

async function main() {
  const { values, positionals } = parseArgs({
    allowPositionals: true,
    options: { today: { type: "string" } },
  });
  const out = positionals[0];
  if (positionals.length !== 1 || !out) throw new Error(USAGE);
  const today = z.iso
    .date()
    .parse(values.today ?? new Date().toISOString().slice(0, 10));
  const dir = resolve(out);
  await mkdir(dir, { recursive: true });
  const files = await buildReviewFiles(today);
  for (const [name, content] of Object.entries(files)) {
    await writeFile(join(dir, name), content);
    console.log(
      `${name}: ${typeof content === "string" ? Buffer.byteLength(content) : content.byteLength} bytes`,
    );
  }
}

if (import.meta.main) {
  main().catch((error) => {
    console.error(error instanceof Error ? error.message : String(error));
    process.exit(1);
  });
}
