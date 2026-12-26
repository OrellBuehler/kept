import { requireUser } from "$lib/server/auth/guards";
import { listCategories } from "$lib/server/categories";
import { searchEverything } from "$lib/server/search/search";
import type { PageServerLoad } from "./$types";

export const load: PageServerLoad = async ({ locals, url }) => {
  const user = requireUser(locals);
  const results = await searchEverything(
    user.id,
    url.searchParams.get("q") ?? "",
  );
  return {
    ...results,
    categories: results.payments.total > 0 ? await listCategories(user.id) : [],
  };
};
