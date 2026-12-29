import { pageLoad } from "$lib/page-data";
import type { AuditPageData } from "./types";

export const load = pageLoad<AuditPageData>({ search: true });
