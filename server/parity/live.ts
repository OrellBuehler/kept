/**
 * Compares two running servers over HTTP.
 *
 *   bun server/parity/live.ts <old origin> <new origin> <user> <password> [seed] [crawl]
 *
 * `seed` fills both (empty) databases with the demo household through the apps' API, `crawl` reads
 * every page with every record it links to. Both servers need the same settings and the same data.
 */
import { parse, unflatten } from "devalue";
import { seed } from "../../scripts/seed-demo/seed";
import { Client } from "../../scripts/seed-demo/client";
import { pages } from "../../src/routes/api/app/v1/registry";
import { Mirror } from "./mirror";

const [old, next, username, password, ...what] = process.argv.slice(2);
if (!old || !next || !username || !password)
  throw new Error("usage: live.ts <old> <new> <user> <password> [seed] [crawl]");
const mirror = new Mirror(old, next);

async function call(path: string, init: RequestInit = {}) {
  return await mirror.fetch(old + path, init);
}

// The first account, when there is none yet.
const setup = await call("/api/app/v1/server");
const { setupRequired } = (await setup.json()) as { setupRequired: boolean };
if (setupRequired) {
  for (const base of [old, next]) {
    const form = new URLSearchParams({
      username,
      password,
      displayName: "",
    });
    const r = await fetch(`${base}/setup`, {
      method: "POST",
      body: form,
      headers: { origin: base, "x-sveltekit-action": "true" },
    });
    console.log("setup", base, r.status, (await r.text()).slice(0, 200));
  }
}

/** A web page's data and the signed-in layout's, from either kind of server. */
async function webData(
  base: string,
  path: string,
  headers: Record<string, string>,
): Promise<{ page: unknown; layout: unknown }> {
  const [p, q = ""] = path.split("?");
  const query = q && `?${q}`;
  const own = await fetch(`${base}/api/web/page${p}${query}`, { headers });
  if (own.headers.get("content-type")?.includes("json")) {
    const layout = await fetch(`${base}/api/web/page/~layout`, { headers });
    const data = async (r: Response) => {
      const body = (await r.json()) as { data?: string };
      return body.data === undefined ? body : parse(body.data);
    };
    return { page: await data(own), layout: await data(layout) };
  }
  const r = await fetch(
    `${base}${p === "/" ? "" : p}/__data.json${query}`,
    { headers },
  );
  const [first, ...rest] = (await r.text()).split("\n");
  const { nodes } = JSON.parse(first!) as {
    nodes: ({ type: string; data: unknown[] } | null)[];
  };
  // What a load returns as a promise follows on lines of its own.
  const later = new Map<number, unknown>();
  for (const line of rest.filter(Boolean)) {
    const chunk = JSON.parse(line) as { id: number; data?: unknown[] };
    later.set(chunk.id, chunk.data && unflatten(chunk.data));
  }
  const list = nodes.flatMap((n) =>
    n?.type === "data"
      ? [
          unflatten(n.data, {
            Promise: (id: number) => later.get(id),
          }) as unknown,
        ]
      : [],
  );
  return { page: list.at(-1), layout: list.at(-2) };
}

async function signIn(): Promise<Record<string, string>> {
  const r = await call("/api/app/v1/auth/login", {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json" },
    body: JSON.stringify({ username, password }),
  });
  const { token } = (await r.json()) as { token: string };
  return { authorization: `Bearer ${token}`, accept: "application/json" };
}

if (what.includes("seed")) {
  const client = new Client(new URL(old), mirror.fetch);
  await client.signIn(username!, password!);
  await seed({ api: client, today: (await client.session()).today, log: () => {} });
  console.log("seeded");
}

if (what.includes("crawl")) {
  const headers = await signIn();
  const ids = new Map<string, Set<string>>();
  const get = async (path: string) => {
    const r = await call(path, { headers });
    const kind = r.headers.get("content-type") ?? "";
    return kind.includes("json")
      ? ((await r.json()) as { data?: Record<string, unknown> })
      : {};
  };
  const collect = (key: string, list: unknown) => {
    if (!Array.isArray(list)) return;
    const set = ids.get(key) ?? new Set();
    for (const x of list) if (x && typeof x === "object" && "id" in x) set.add(String(x.id));
    ids.set(key, set);
  };
  for (const p of pages) {
    if (p.api.includes("[")) continue;
    const { data } = await get(`/api/app/v1/pages/${p.api}`);
    if (p.api === "accounts" && data) collect("accounts", data.accounts);
    if (p.api === "bills" && data)
      for (const v of Object.values(data)) {
        collect("bills", v);
        if (v && typeof v === "object")
          for (const w of Object.values(v)) collect("bills", w);
      }
    if (p.api === "investments") console.log(Object.keys(data ?? {}).join(" "));
  }
  for (const id of ids.get("accounts") ?? []) {
    await get(`/api/app/v1/pages/accounts/${id}`);
    await get(`/api/app/v1/pages/accounts/${id}?page=2`);
    await get(`/api/app/v1/pages/accounts/${id}?q=a&direction=out`);
    await get(`/api/app/v1/pages/accounts/${id}/imports`);
    await get(`/api/app/v1/pages/pillar-3a?account=${id}`);
    await get(`/api/app/v1/pages/investments?account=${id}`);
  }
  for (const id of ids.get("bills") ?? []) {
    await get(`/api/app/v1/pages/bills/${id}`);
    await get(`/api/app/v1/endpoints/bills/${id}/document`);
  }
  const year = new Date().getFullYear();
  for (const y of [year - 1, year]) await get(`/api/app/v1/pages/taxes/${y}`);
  for (const q of ["range=1y", "range=all", "range=3m&step=week"])
    await get(`/api/app/v1/pages/dashboard?${q}`);
  for (const q of ["q=a", "direction=in", "page=2", "category=none", "sort=amount"])
    await get(`/api/app/v1/pages/payments?${q}`);
  for (const q of ["month=" + new Date().toISOString().slice(0, 7), "months=3"])
    for (const p of ["budgets", "review", "forecast"])
      await get(`/api/app/v1/pages/${p}?${q}`);
  for (const p of ["payments/export", `payments/export?direction=out`, "reminders"])
    await get(p === "reminders" ? "/api/app/v1/reminders" : `/api/app/v1/endpoints/${p}`);
  for (const kind of ["net-worth", "bills", "tax", "tax-deductions", "statement"])
    await get(`/api/app/v1/endpoints/reports/${kind}?year=${year}`);
  await get("/api/app/v1/session");
  await get("/api/app/v1/server");

  // Pages only the web has: SvelteKit's own data format on one side, ours on the other.
  const cookie = (h: Record<string, string>) => ({
    cookie: `kept_session=${h.authorization!.slice(7)}`,
  });
  const web = [
    "/goals",
    "/search?q=a",
    "/settings/security",
    "/settings/api-tokens",
    "/settings/changes",
    "/settings/calendar",
    "/settings/paperless",
    "/admin/users",
    "/admin/backup",
    ...pages.filter((p) => !p.api.includes("[")).map((p) => p.web),
  ];
  const mine = {
    authorization: mirror.translate(headers.authorization!),
  };
  for (const path of web) {
    const found: string[] = [];
    const a = await webData(old, path, cookie(headers));
    const b = await webData(next, path, cookie(mine));
    mirror.compare("", a.page, b.page, found);
    if (path === "/goals") mirror.compare("layout", a.layout, b.layout, found);
    for (const what of found)
      mirror.differences.push({ request: `web ${path}`, what });
    mirror.requests++;
  }
}
mirror.report(Number(process.env.LIMIT ?? 60));
