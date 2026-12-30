import { pageLoad } from "$lib/page-data";
import type { PensionData } from "./types";

export const load = pageLoad<PensionData>({ search: true });
