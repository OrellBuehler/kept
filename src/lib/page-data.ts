import { error } from "@sveltejs/kit";

/*
 * For the `+page.ts` of a page whose data only the Go server sends: it declares the type of the data.
 *
 *   export const load = pageLoad<Changes>({ search: true });
 *
 * The web app of the Go server is built with scripts/spa/load.ts in place of this file, which asks the
 * server for the data. Here it is what the page's `+page.server.ts` answers, for `bun dev`.
 */

interface ServerData {
  data: unknown;
}

function answered<T>({ data }: ServerData): T {
  if (!data) error(501, "This page needs the Go server.");
  return data as T;
}

/** `search`: the data depends on the query string, so a change of it loads the page again. */
export function pageLoad<T>(_: { search: boolean }) {
  return (event: ServerData) => answered<T>(event);
}

export function layoutLoad<T>() {
  return (event: ServerData) => answered<T>(event);
}
