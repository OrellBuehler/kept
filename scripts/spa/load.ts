// Copied into the single-page build as $lib/spa-load: what the server loads
// were, asked from the server that renders their data as an ActionResult.
import { deserialize } from "$app/forms";
import { error, redirect, type LoadEvent } from "@sveltejs/kit";

const PREFIX = "/api/web/page";

async function request(fetch: LoadEvent["fetch"], path: string) {
  const response = await fetch(PREFIX + path, {
    headers: { accept: "application/json" },
    cache: "no-store",
  });
  const text = await response.text();
  let body;
  try {
    body = response.ok ? deserialize(text) : JSON.parse(text);
  } catch (err) {
    console.error("Could not read the page data", response.status, err);
  }
  if (!response.ok || !body) {
    error(response.ok ? 500 : response.status, {
      message: body?.message ?? "An unexpected error occurred.",
      errorId: body?.errorId,
    });
  }
  return body as ReturnType<typeof deserialize>;
}

function unwrap(result: ReturnType<typeof deserialize>, to?: string) {
  if (result.type === "redirect") {
    const location = to ?? result.location;
    // Only the OAuth authorization page leaves the app (back to the client).
    const external = !location.startsWith("/") || location.startsWith("//");
    redirect(
      result.status as 303,
      location,
      external ? { external: true } : undefined,
    );
  }
  if (result.type === "error") error(result.status ?? 500, result.error);
  if (result.type === "failure") error(result.status, "The request failed.");
  return result.data ?? {};
}

/** `search`: the page's data depends on the query string, so a change reloads it. */
export function pageLoad(search: boolean) {
  return async ({ url, fetch, untrack }: LoadEvent) => {
    const query = search ? url.search : untrack(() => url.search);
    return unwrap(await request(fetch, url.pathname + query));
  };
}

// The signed-in layout loads once and again after a change, not per navigation.
export async function layoutLoad({ url, fetch, untrack }: LoadEvent) {
  const result = await request(fetch, "/~layout");
  // The server can only name the data address it was asked for; send the
  // person back to the page they are on instead.
  if (
    result.type === "redirect" &&
    result.location.startsWith("/login?redirectTo=")
  ) {
    const here = untrack(() => url.pathname + url.search);
    return unwrap(result, `/login?redirectTo=${encodeURIComponent(here)}`);
  }
  return unwrap(result);
}
