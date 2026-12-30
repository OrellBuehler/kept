import { pageLoad } from "$lib/page-data";
import type { BudgetsData } from "./types";

export const load = pageLoad<BudgetsData>({ search: true });
