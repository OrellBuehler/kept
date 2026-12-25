import { normalizeIban } from "$lib/iban";
import { profileFitsHeader } from "$lib/server/importers/csv";
import type { CsvMappingProfile } from "$lib/server/importers/mapping";
import { readCsv, readXlsx } from "$lib/server/importers/tabular";
import {
  ImportFormatError,
  type NormalizedStatement,
} from "$lib/server/importers/types";
import { listAccounts, type AccountView } from "$lib/server/ledger/accounts";
import { LedgerError } from "$lib/server/ledger/errors";
import { cachedParse } from "./cache";
import { detectFormat, getPendingMeta, readPending } from "./pending";
import type { ImportPreview } from "./preview";
import { getCsvProfile } from "./profiles";
import { isStatementFormat, parseStatementFile } from "./statements";
import { assertUploadSize } from "./upload";

export const CHOOSE_ACCOUNT_MESSAGE =
  "Choose the account this file belongs to.";
export const SEVERAL_ACCOUNTS_MESSAGE =
  "This file has statements for several accounts. Choose the one to import.";

/** The accounts whose IBAN one of the statements names. */
export function matchStatementAccounts<
  A extends { id: string; iban: string | null },
>(statements: Pick<NormalizedStatement, "accountIban">[], list: A[]): A[] {
  const byIban = new Map<string, A>();
  for (const a of list) if (a.iban) byIban.set(normalizeIban(a.iban), a);
  const matched = new Map<string, A>();
  for (const s of statements) {
    const account = s.accountIban
      ? byIban.get(normalizeIban(s.accountIban))
      : null;
    if (account) matched.set(account.id, account);
  }
  return [...matched.values()];
}

async function activeAccounts(userId: string): Promise<AccountView[]> {
  return (await listAccounts(userId)).filter((a) => !a.archived);
}

function readRows(
  format: "csv" | "xlsx",
  bytes: Uint8Array,
  profile?: CsvMappingProfile,
): string[][] {
  return format === "xlsx"
    ? readXlsx(bytes, { decimalSeparator: profile?.decimalSeparator })
    : readCsv(bytes, {
        delimiter: profile?.delimiter,
        encoding: profile?.encoding,
      });
}

/** The accounts whose saved column mapping names columns this csv/xlsx file has. */
async function matchProfileAccounts(
  userId: string,
  format: "csv" | "xlsx",
  bytes: Uint8Array,
  list: AccountView[],
): Promise<AccountView[]> {
  const fitting: AccountView[] = [];
  let readable = false;
  for (const account of list) {
    const saved = await getCsvProfile(userId, account.id);
    if (!saved) continue;
    let rows: string[][];
    try {
      rows = readRows(format, bytes, saved.profile);
    } catch (err) {
      // Not readable with these settings, so this is not the file's mapping.
      if (err instanceof ImportFormatError) continue;
      throw err;
    }
    readable = true;
    if (profileFitsHeader(rows, saved.profile)) fitting.push(account);
  }
  // Throws for a file that cannot be read at all.
  if (!readable) readRows(format, bytes);
  return fitting;
}

/**
 * Finds the account an uploaded file belongs to: by the IBAN it names, by the one saved
 * column mapping that fits it, or because the user has only one account. `message` says
 * what to ask the user when none of these decides.
 */
export async function findUploadAccount(
  userId: string,
  file: File,
): Promise<{ accountId: string } | { accountId: null; message: string }> {
  assertUploadSize(file);
  const bytes = new Uint8Array(await file.arrayBuffer());
  const format = detectFormat(bytes);
  const list = await activeAccounts(userId);
  let matched: AccountView[];
  try {
    matched = isStatementFormat(format)
      ? matchStatementAccounts(parseStatementFile(format, bytes), list)
      : await matchProfileAccounts(userId, format, bytes, list);
  } catch (err) {
    if (err instanceof ImportFormatError) {
      throw new LedgerError("invalid", err.message, "file");
    }
    throw err;
  }
  if (matched.length === 1) return { accountId: matched[0]!.id };
  if (isStatementFormat(format) && matched.length > 1) {
    return { accountId: null, message: SEVERAL_ACCOUNTS_MESSAGE };
  }
  if (list.length === 1) return { accountId: list[0]!.id };
  return { accountId: null, message: CHOOSE_ACCOUNT_MESSAGE };
}

/**
 * For a statement of another IBAN than the chosen account's: the one other account of the
 * user that has it, or null. A chosen account without an IBAN does not block the import, so
 * there only an account in the statement's currency is named (one IBAN can cover several).
 */
export async function findMatchingAccount(
  userId: string,
  preview: ImportPreview,
): Promise<{ id: string; name: string } | null> {
  const { pendingId, format, account, statement } = preview;
  if (!isStatementFormat(format)) return null;
  const named = (matched: AccountView[]) =>
    matched.length === 1
      ? { id: matched[0]!.id, name: matched[0]!.name }
      : null;
  const others = (await activeAccounts(userId)).filter(
    (a) => a.id !== account.id,
  );
  if (statement !== null) {
    if (account.iban) return null;
    return named(
      matchStatementAccounts(
        [statement],
        others.filter((a) => a.currency === statement.currency),
      ),
    );
  }
  if (preview.errors.length === 0) return null;
  const meta = await getPendingMeta(userId, pendingId);
  let statements: NormalizedStatement[];
  try {
    statements = await cachedParse(meta, format, async () =>
      parseStatementFile(format, (await readPending(userId, pendingId)).bytes),
    );
  } catch (err) {
    // The preview already shows why the file cannot be parsed.
    if (err instanceof ImportFormatError) return null;
    throw err;
  }
  if (matchStatementAccounts(statements, [account]).length > 0) {
    return null;
  }
  return named(matchStatementAccounts(statements, others));
}
