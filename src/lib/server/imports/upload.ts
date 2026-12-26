import { and, eq, gte } from "drizzle-orm";
import { inboxFiles, pendingImports, transaction } from "$lib/server/db";
import { getAccount } from "$lib/server/ledger/accounts";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import {
  getPendingMeta,
  MAX_UPLOAD_BYTES,
  storePending,
  type PendingMeta,
} from "./pending";
import { getCsvProfile } from "./profiles";
import { isStatementFormat } from "./statements";

async function importableAccount(userId: string, accountId: string) {
  const account = await getAccount(userId, accountId);
  if (account.archived) {
    throw new LedgerError(
      "invalid",
      "This account is archived; unarchive it to import into it.",
      "accountId",
    );
  }
  return account;
}

export function assertUploadSize(file: File): void {
  if (file.size > MAX_UPLOAD_BYTES) {
    throw new LedgerError(
      "invalid",
      `The file is larger than ${MAX_UPLOAD_BYTES / 1024 / 1024} MB.`,
      "file",
    );
  }
}

async function continuation(
  userId: string,
  meta: PendingMeta,
): Promise<{ meta: PendingMeta; needsMapping: boolean }> {
  const needsMapping =
    !isStatementFormat(meta.format) &&
    (await getCsvProfile(userId, meta.accountId)) === null;
  return { meta, needsMapping };
}

/**
 * Stores an uploaded file for the given account (which must belong to the
 * user and not be archived) and says where the flow continues: csv/xlsx
 * without a saved mapping go to the mapping page first.
 */
export async function startUpload(
  userId: string,
  accountId: string,
  file: File,
): Promise<{ meta: PendingMeta; needsMapping: boolean }> {
  const account = await importableAccount(userId, accountId);
  assertUploadSize(file);
  const meta = await storePending(userId, {
    accountId: account.id,
    fileName: file.name,
    bytes: new Uint8Array(await file.arrayBuffer()),
  });
  return await continuation(userId, meta);
}

/**
 * Moves a pending upload to another account of the user; continues like `startUpload`.
 * A file of the watch folder that waits for review follows it.
 */
export async function changePendingAccount(
  userId: string,
  pendingId: string,
  accountId: string,
): Promise<{ meta: PendingMeta; needsMapping: boolean }> {
  const meta = await getPendingMeta(userId, pendingId);
  const account = await importableAccount(userId, accountId);
  await transaction(async (tx) => {
    const moved = await tx
      .update(pendingImports)
      .set({ accountId: account.id })
      .where(
        and(
          eq(pendingImports.userId, userId),
          eq(pendingImports.id, meta.id),
          gte(pendingImports.expiresAt, new Date()),
        ),
      )
      .returning({ id: pendingImports.id });
    if (moved.length === 0) throw notFound("Upload");
    await tx
      .update(inboxFiles)
      .set({
        accountId: account.id,
        reason: "Moved to this account. Check it before importing.",
      })
      .where(
        and(
          eq(inboxFiles.userId, userId),
          eq(inboxFiles.sha256, meta.sha256),
          eq(inboxFiles.accountId, meta.accountId),
          eq(inboxFiles.status, "review"),
        ),
      );
  });
  return await continuation(userId, { ...meta, accountId: account.id });
}
