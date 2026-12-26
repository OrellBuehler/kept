import { AsyncLocalStorage } from "node:async_hooks";
import { createHash } from "node:crypto";
import { appendFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { isActionFailure, isHttpError, isRedirect } from "@sveltejs/kit";
import { afterAll, expect } from "vitest";
import { currentActor } from "../../src/lib/server/audit/context";
import { inTransaction, withExclusiveClient } from "../../src/lib/server/db";
import { drainDetached } from "../../src/lib/server/detached";
import {
  getStore,
  MemoryBlobStore,
  setStore,
} from "../../src/lib/server/storage";

const OUT = process.env.KEPT_PARITY_OUT;
const PER_FUNCTION = Number(process.env.KEPT_PARITY_PER_FUNCTION ?? 60);
const PER_FUNCTION_IN_HELPERS = 6;

const realSetTimeout = globalThis.setTimeout;
const realClearTimeout = globalThis.clearTimeout;

class Unserialisable extends Error {}

interface Case {
  name: string;
  file: string;
  test: string;
  now: number;
  env: Record<string, string>;
  actor: unknown;
  args: unknown[];
  before?: World;
  after?: World;
  outcome: unknown;
}
interface World {
  db: Record<string, string>;
  blobs: Record<string, string>;
}

const lines: string[] = [];
const written = new Set<string>();
const counts = new Map<string, number>();
const skipped = new Map<string, number>();
const seen = new Set<string>();
const inside = new AsyncLocalStorage<true>();
let active = 0;
let overlaps = 0;

const sha = (data: string | Uint8Array) =>
  createHash("sha256").update(data).digest("base64url").slice(0, 24);

function encode(value: unknown, depth = 0): unknown {
  if (depth > 40) throw new Unserialisable("too deep");
  if (value === null || typeof value === "string" || typeof value === "boolean")
    return value;
  if (value === undefined) return { $undefined: true };
  if (typeof value === "number") {
    return Number.isFinite(value) ? value : { $number: String(value) };
  }
  if (typeof value === "bigint") return { $bigint: value.toString() };
  if (typeof value === "function" || typeof value === "symbol")
    throw new Unserialisable(typeof value);
  const next = (v: unknown) => encode(v, depth + 1);
  if (Array.isArray(value)) return value.map(next);
  const v = value as object;
  if (v instanceof Date) return { $date: v.getTime() };
  if (v instanceof Map)
    return { $map: [...v].map(([k, x]) => [next(k), next(x)]) };
  if (v instanceof Set) return { $set: [...v].map(next) };
  if (v instanceof URL) return { $url: v.href };
  if (v instanceof URLSearchParams) return { $query: v.toString() };
  if (v instanceof Uint8Array)
    return { $bytes: Buffer.from(v).toString("base64") };
  if (v instanceof ArrayBuffer)
    return { $bytes: Buffer.from(v).toString("base64") };
  if (v instanceof RegExp) return { $regexp: v.source, flags: v.flags };
  if (v instanceof Error) return encodeError(v);
  if (typeof (v as { then?: unknown }).then === "function")
    throw new Unserialisable("promise");
  const proto = Object.getPrototypeOf(v) as object | null;
  if (proto !== Object.prototype && proto !== null) {
    throw new Unserialisable(proto.constructor?.name ?? "class instance");
  }
  const out: Record<string, unknown> = {};
  for (const [k, x] of Object.entries(v)) {
    if (x !== undefined) out[k] = next(x);
  }
  return out;
}

function encodeError(err: Error): unknown {
  const e = err as Error & { code?: unknown; status?: unknown };
  return {
    $error: err.name,
    message: err.message,
    ...(typeof e.code === "string" ? { code: e.code } : {}),
  };
}

async function encodeForm(form: FormData): Promise<unknown> {
  const out: unknown[] = [];
  for (const [k, v] of form) {
    out.push(
      typeof v === "string"
        ? [k, v]
        : [
            k,
            {
              name: v.name,
              type: v.type,
              $bytes: Buffer.from(await v.arrayBuffer()).toString("base64"),
            },
          ],
    );
  }
  return out;
}

interface EventLike {
  locals: Record<string, unknown>;
  params: Record<string, string>;
  url: URL;
  request: Request;
  cookies: {
    getAll(): { name: string; value: string }[];
    deleted?: string[];
    options?(name: string): Record<string, unknown> | undefined;
  };
  getClientAddress(): string;
}

const isEvent = (v: unknown): v is EventLike =>
  typeof v === "object" &&
  v !== null &&
  "locals" in v &&
  "request" in v &&
  "cookies" in v;

async function encodeEvent(e: EventLike): Promise<unknown> {
  const headers = Object.fromEntries(e.request.headers);
  let form: unknown;
  let body: string | undefined;
  if (e.request.method !== "GET" && !e.request.bodyUsed && e.request.body) {
    if (/form/.test(headers["content-type"] ?? "")) {
      form = await encodeForm(await e.request.clone().formData());
    } else {
      body = Buffer.from(await e.request.clone().arrayBuffer()).toString(
        "base64",
      );
    }
  }
  return {
    $event: true,
    method: e.request.method,
    url: e.url.href,
    params: { ...e.params },
    headers,
    form,
    body,
    cookies: Object.fromEntries(
      e.cookies.getAll().map((c) => [c.name, c.value]),
    ),
    ip: e.getClientAddress(),
    user: encode(e.locals.user ?? null),
    session: encode(e.locals.session ?? null),
    grant: encode(e.locals.grant ?? null),
    apiToken: encode(e.locals.apiToken ?? null),
  };
}

function encodeCookies(e: EventLike): unknown {
  return {
    set: e.cookies.getAll().map((c) => ({
      ...c,
      options: encode(e.cookies.options?.(c.name) ?? null),
    })),
    deleted: e.cookies.deleted ?? [],
  };
}

async function encodeResponse(r: Response): Promise<unknown> {
  const bytes = new Uint8Array(await r.clone().arrayBuffer());
  const type = r.headers.get("content-type") ?? "";
  const text = /json|text|csv|xml/.test(type) || bytes.length === 0;
  return {
    $response: r.status,
    headers: Object.fromEntries(r.headers),
    ...(text
      ? { text: Buffer.from(bytes).toString("utf8") }
      : { $bytes: Buffer.from(bytes).toString("base64") }),
  };
}

function put(kind: "table" | "blob", content: string): string {
  const id = sha(content);
  if (!written.has(id)) {
    written.add(id);
    lines.push(`{"kind":"${kind}","id":"${id}","data":${content}}`);
  }
  return id;
}

const storeCopies = new WeakMap<object, Map<string, string>>();

async function world(): Promise<World> {
  const db: Record<string, string> = {};
  await withExclusiveClient((client) => {
    const tables = client
      .query(
        "select name from sqlite_master where type = 'table' and name not like 'sqlite_%' and name not like '\\_\\_%' escape '\\' order by name",
      )
      .values() as string[][];
    for (const [name] of tables) {
      const stmt = client.query(`select * from "${name}" order by rowid`);
      const rows = stmt.values() as unknown[][];
      if (rows.length === 0) continue;
      const data = JSON.stringify({
        table: name,
        columns: stmt.columnNames,
        rows: rows.map((r) =>
          r.map((v) =>
            v instanceof Uint8Array
              ? { $bytes: Buffer.from(v).toString("base64") }
              : v,
          ),
        ),
      });
      db[name!] = put("table", data);
    }
  });
  const blobs: Record<string, string> = {};
  let store: unknown = null;
  try {
    store = getStore();
  } catch (err) {
    if (!(err instanceof Error)) throw err;
  }
  if (store instanceof MemoryBlobStore) {
    const known = storeCopies.get(store) ?? new Map<string, string>();
    storeCopies.set(store, known);
    for await (const b of store.list("")) {
      const bytes = await store.get(b.key);
      blobs[b.key] = put(
        "blob",
        JSON.stringify(Buffer.from(bytes!).toString("base64")),
      );
    }
  }
  return { db, blobs };
}

function envNow(): Record<string, string> {
  return Object.fromEntries(
    Object.entries(process.env).filter(
      ([k, v]) =>
        v !== undefined &&
        /^(KEPT_|ORIGIN$|ADDRESS_HEADER$|DATABASE_)/.test(k) &&
        !/^KEPT_PARITY/.test(k),
    ),
  ) as Record<string, string>;
}

function skip(name: string, why: string) {
  const key = `${name}\t${why}`;
  skipped.set(key, (skipped.get(key) ?? 0) + 1);
}

function calledFromHelper(): boolean {
  const stack = new Error().stack ?? "";
  return /\/src\/lib\/testing\//.test(stack);
}

function allowed(name: string, helper: boolean): boolean {
  const key = `${helper ? "h" : "t"}:${name}`;
  const n = counts.get(key) ?? 0;
  if (n >= (helper ? PER_FUNCTION_IN_HELPERS : PER_FUNCTION)) return false;
  counts.set(key, n + 1);
  return true;
}

function emit(c: Case) {
  const body = JSON.stringify(c);
  if (body.length > 12_000_000) return skip(c.name, "too large");
  const key = sha(
    JSON.stringify([c.name, c.args, c.before ?? null, c.outcome]),
  );
  if (seen.has(key)) return;
  seen.add(key);
  lines.push(`{"kind":"case","id":"${key}",${body.slice(1)}`);
}

const where = () => {
  const s = expect.getState();
  return {
    file: (s.testPath ?? "").replace(/^.*\/src\//, "src/"),
    test: s.currentTestName ?? "",
  };
};

async function encodeOutcome(
  run: () => unknown,
): Promise<{ replay: () => unknown; outcome: () => Promise<unknown> }> {
  try {
    const value = await run();
    return {
      replay: () => value,
      outcome: async () => {
        if (value instanceof Response) return await encodeResponse(value);
        if (isActionFailure(value))
          return { fail: value.status, data: encode(value.data) };
        return { value: encode(value) };
      },
    };
  } catch (err) {
    return {
      replay: () => {
        throw err;
      },
      outcome: async () => {
        if (isRedirect(err)) return { redirect: err.status, to: err.location };
        if (isHttpError(err))
          return { httpError: err.status, message: err.body.message };
        if (err instanceof Error) return { throws: encodeError(err) };
        throw new Unserialisable("thrown value");
      },
    };
  }
}

async function drained(): Promise<boolean> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<false>((r) => {
    timer = realSetTimeout(() => r(false), 1500);
  });
  try {
    return await Promise.race([drainDetached().then(() => true), late]);
  } finally {
    realClearTimeout(timer);
  }
}

async function recordAsync(
  name: string,
  call: () => unknown,
  args: unknown[],
  http = false,
): Promise<unknown> {
  let encoded: unknown[];
  let before: World;
  const now = Date.now();
  const mine = ++active;
  const overlapsBefore = overlaps;
  if (mine > 1) overlaps++;
  try {
    try {
      encoded = await Promise.all(
        args.map((a) => (isEvent(a) ? encodeEvent(a) : encode(a))),
      );
      before = await world();
    } catch (err) {
      skip(name, err instanceof Unserialisable ? err.message : "no database");
      return await inside.run(true, call);
    }
    const env = envNow();
    const actor = encode(currentActor() ?? null);
    const result = await encodeOutcome(() => inside.run(true, call));
    try {
      const outcome = await result.outcome();
      const settled = await drained();
      const event = args.find(isEvent);
      if (event && !http)
        Object.assign(outcome as object, { cookies: encodeCookies(event) });
      const after = await world();
      if (overlaps !== overlapsBefore || !settled) skip(name, "concurrent");
      else
        emit({
          name,
          ...where(),
          now,
          env,
          actor,
          args: encoded,
          before,
          after,
          outcome,
        });
    } catch (err) {
      skip(name, err instanceof Unserialisable ? err.message : "no database");
    }
    return result.replay();
  } finally {
    active--;
  }
}

function recordSync(name: string, call: () => unknown, args: unknown[]) {
  let encoded: unknown[] | null = null;
  try {
    encoded = args.map((a) => encode(a));
  } catch (err) {
    if (!(err instanceof Unserialisable)) throw err;
    skip(name, err.message);
  }
  let value: unknown;
  let outcome: unknown;
  let failed: unknown;
  let threw = false;
  const now = Date.now();
  try {
    value = call();
  } catch (err) {
    threw = true;
    failed = err;
  }
  if (encoded) {
    try {
      outcome = threw
        ? { throws: encodeError(failed as Error) }
        : { value: encode(value) };
      emit({
        name,
        ...where(),
        now,
        env: envNow(),
        actor: null,
        args: encoded,
        outcome,
      });
    } catch (err) {
      if (!(err instanceof Unserialisable)) throw err;
      skip(name, err.message);
    }
  }
  if (threw) throw failed;
  return value;
}

type Fn = (...args: unknown[]) => unknown;

export function wrap<T>(name: string, fn: T, async = false): T {
  if (!OUT || typeof fn !== "function") return fn;
  if (/^class\b/.test(Function.prototype.toString.call(fn))) return fn;
  const f = fn as unknown as Fn;
  const isAsync = async || f.constructor.name === "AsyncFunction";
  const wrapped = function (this: unknown, ...args: unknown[]) {
    const call = () => f.apply(this, args);
    if (inside.getStore() || !expect.getState().currentTestName) return call();
    if (!allowed(name, calledFromHelper())) return call();
    if (!isAsync) return recordSync(name, call, args);
    if (inTransaction()) {
      skip(name, "inside a transaction");
      return call();
    }
    return recordAsync(name, call, args);
  };
  return Object.assign(wrapped, fn) as T;
}

export function wrapActions<T extends Record<string, unknown>>(
  at: string,
  actions: T,
): T {
  return Object.fromEntries(
    Object.entries(actions).map(([k, v]) => [k, wrap(`${at}?/${k}`, v, true)]),
  ) as T;
}

export function wrapHandle<T>(handle: T): T {
  if (!OUT) return handle;
  const f = handle as unknown as (input: { event: EventLike }) => unknown;
  return ((input: { event: EventLike }) => {
    const call = () => f(input);
    if (inside.getStore() || !expect.getState().currentTestName) return call();
    if (inTransaction()) return call();
    const name = `http:${input.event.request.method} ${input.event.url.pathname}`;
    if (!allowed(`http:${input.event.url.pathname}`, false)) return call();
    return recordAsync(name, call, [input.event], true);
  }) as unknown as T;
}

if (OUT) {
  afterAll(() => {
    if (lines.length === 0 && skipped.size === 0) return;
    const file = expect.getState().testPath ?? "unknown";
    for (const [key, n] of skipped) {
      const [name, why] = key.split("\t");
      lines.push(JSON.stringify({ kind: "skip", name, why, n }));
    }
    mkdirSync(OUT, { recursive: true });
    const to = join(
      OUT,
      `${file.replace(/^.*\/src\//, "").replace(/[^\w.-]+/g, "_")}.jsonl.gz`,
    );
    appendFileSync(to, Bun.gzipSync(Buffer.from(lines.join("\n") + "\n")));
    lines.length = 0;
    skipped.clear();
  });
}

export { setStore };
