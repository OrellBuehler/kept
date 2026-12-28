import { error } from "@sveltejs/kit";
import { consumeDownloadToken } from "$lib/server/auth/admin-confirm";
import { recordAdminAction } from "$lib/server/auth/admin-audit";
import { requireAdmin } from "$lib/server/auth/guards";
import { createBackupDownload } from "$lib/server/backup/backup";
import { getDB } from "$lib/server/db";
import { dialect } from "$lib/server/db/dialect";
import type { RequestHandler } from "./$types";
import { describeError } from "$lib/server/errors";

export const GET: RequestHandler = async ({ locals, url }) => {
  const admin = requireAdmin(locals);
  if (dialect === "pg") error(404, "Not found");
  if (!consumeDownloadToken(url.searchParams.get("token"), admin.id)) {
    error(403, "Confirm your password on the backup page to download.");
  }
  // Audited before anything is created or streamed: a download that starts always has its row.
  await recordAdminAction(admin, "backup_download", {
    details: "outcome=started",
  });
  let download;
  try {
    download = await createBackupDownload(getDB());
  } catch (err) {
    console.error("backup download failed", describeError(err));
    await recordAdminAction(admin, "backup_download", {
      details: "outcome=failed",
    });
    error(500, "The backup could not be created. Check the server log.");
  }
  return new Response(download.stream, {
    headers: {
      "Content-Type": "application/vnd.sqlite3",
      "Content-Length": String(download.size),
      "Content-Disposition": `attachment; filename="${download.fileName}"`,
      "X-Content-Type-Options": "nosniff",
      "Cache-Control": "private, no-store",
    },
  });
};

// Without this a HEAD request would run GET: use up the one-time link and make a backup nobody receives.
export const HEAD: RequestHandler = () =>
  new Response(null, { status: 405, headers: { Allow: "GET" } });
