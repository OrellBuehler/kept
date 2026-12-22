import { NAV_COOKIE, parseNavOpen } from "$lib/components/app/nav";
import { SIDEBAR_COOKIE_NAME } from "$lib/components/ui/sidebar/constants";
import { requireUser } from "$lib/server/auth/guards";
import { overdueBillCount } from "$lib/server/dashboard";
import { localToday } from "$lib/server/ledger/balances";
import { getPreferences } from "$lib/server/preferences";
import type { LayoutServerLoad } from "./$types";

export const load: LayoutServerLoad = async ({ cookies, locals }) => {
  const user = requireUser(locals);
  return {
    user,
    overdueBills: await overdueBillCount(user.id, localToday()),
    preferences: await getPreferences(user.id),
    navOpen: parseNavOpen(cookies.get(NAV_COOKIE)),
    sidebarOpen: cookies.get(SIDEBAR_COOKIE_NAME) !== "false",
  };
};
