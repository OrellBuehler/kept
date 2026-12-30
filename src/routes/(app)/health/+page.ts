import { pageLoad } from "$lib/page-data";
import type { HealthData } from "./types";

export const load = pageLoad<HealthData>({ search: true });
