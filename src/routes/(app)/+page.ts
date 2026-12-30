import { pageLoad } from "$lib/page-data";
import type { DashboardData } from "./types";

export const load = pageLoad<DashboardData>({ search: true });
