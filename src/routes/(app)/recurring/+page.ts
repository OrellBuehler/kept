import { pageLoad } from "$lib/page-data";
import type { RecurringData } from "./types";

export const load = pageLoad<RecurringData>({ search: false });
