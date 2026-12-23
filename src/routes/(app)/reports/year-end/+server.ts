import { error } from "@sveltejs/kit";
import { requireUser } from "$lib/server/auth/guards";
import { yearEndFolder } from "$lib/server/export/year-end";
import { yearSchema } from "$lib/server/tax/schemas";
import type { RequestHandler } from "./$types";

export const GET: RequestHandler = async ({ locals, url }) => {
  const user = requireUser(locals);
  const year = yearSchema.safeParse(url.searchParams.get("year") ?? "");
  if (!year.success) error(400, year.error.issues[0]!.message);
  const folder = await yearEndFolder(user.id, year.data);
  return new Response(folder.body, {
    headers: {
      "Content-Type": "application/zip",
      "Content-Disposition": `attachment; filename="${folder.fileName}"`,
      "X-Content-Type-Options": "nosniff",
      "Cache-Control": "private, no-store",
    },
  });
};
