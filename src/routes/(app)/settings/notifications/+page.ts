import { pageLoad } from "$lib/page-data";
import type { NotificationsData } from "./types";

export const load = pageLoad<NotificationsData>({ search: false });
