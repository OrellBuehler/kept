import { json } from "@sveltejs/kit";
import { requireUser } from "$lib/server/auth/guards";
import { localToday } from "$lib/server/ledger";
import { searchIndex } from "$lib/server/search";
import type { RequestHandler } from "./$types";

export const GET: RequestHandler = async ({ locals }) => {
  const user = requireUser(locals);
  return json(await searchIndex(user.id, { today: localToday() }));
};
