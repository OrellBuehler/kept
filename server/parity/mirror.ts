import { parse } from "devalue";

/**
 * Sends every request to two servers and compares the answers. Ids that each server made up are
 * paired as they appear, and translated in later requests, so a whole session can be mirrored.
 */
import { parse, unflatten } from "devalue";

const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g;
const TOLERANCE_MS = 120_000;
const RANDOM = [
  /^[0-9a-f]{64}$/,
  /^(kept_|kmcp_|kref_|kcode_)?[A-Za-z0-9_-]{22,90}$/,
  /^[A-Z2-7]{32,}$/,
];

/** A position in the change log: microseconds. */
const isSequence = (v: number) => v > 1.6e15 && v < 2.2e15;
const isInstant = (v: unknown): v is string | number =>
  typeof v === "number"
    ? (v > 1.6e12 && v < 2.2e12) || isSequence(v)
    : typeof v === "string" && /^\d{4}-\d\d-\d\dT[\d:.]+Z$/.test(v);
const ms = (v: string | number) =>
  typeof v === "string" ? Date.parse(v) : isSequence(v) ? v / 1000 : v;

export interface Difference {
  request: string;
  what: string;
}

export class Mirror {
  readonly ids = new Map<string, string>();
  readonly differences: Difference[] = [];
  readonly tokens = new Map<string, string>();
  requests = 0;
  /** Response headers compared; ids and origins in them are paired like those of a body. */
  readonly headers = [
    "content-type",
    "cache-control",
    "location",
    "content-disposition",
    "x-frame-options",
    "referrer-policy",
    "x-content-type-options",
  ];
  /** Also compares the texts of JSON answers byte for byte, which catches the order of keys. */
  exact = false;

  constructor(
    readonly old: string,
    readonly next: string,
  ) {}

  translate(text: string): string {
    let out = text.replace(UUID, (id) => this.ids.get(id) ?? id);
    out = out
      .replaceAll(this.old, this.next)
      .replaceAll(encodeURIComponent(this.old), encodeURIComponent(this.next));
    for (const [a, b] of this.tokens) out = out.replaceAll(a, b);
    return out;
  }

  /** Compares two values, learning which ids belong together. */
  compare(path: string, a: unknown, b: unknown, out: string[]): void {
    if (out.length > 20) return;
    if (typeof a === "string" && typeof b === "string") {
      // A JSON text inside an answer (a tool's result) is compared as the value it is.
      if (a !== b && /^[[{]/.test(a) && /^[[{]/.test(b)) {
        const va = json(a);
        const vb = json(b);
        if (va !== undefined && vb !== undefined)
          return this.compare(path, va, vb, out);
      }
      const ia = a.match(UUID) ?? [];
      const ib = b.match(UUID) ?? [];
      if (ia.length === ib.length)
        ia.forEach((id, i) => {
          if (!this.ids.has(id)) this.ids.set(id, ib[i]!);
        });
      if (this.translate(a) === b) return;
      if (
        isInstant(a) &&
        isInstant(b) &&
        Math.abs(ms(a) - ms(b)) < TOLERANCE_MS
      )
        return;
      const pa = a.split(/([/?=&])/);
      const pb = b.split(/([/?=&])/);
      if (
        pa.length === pb.length &&
        pa.every(
          (v, i) =>
            this.translate(v) === pb[i] ||
            RANDOM.some((r) => r.test(v) && r.test(pb[i]!)),
        )
      ) {
        pa.forEach((v, i) => {
          if (this.translate(v) !== pb[i]) this.tokens.set(v, pb[i]!);
        });
        return;
      }
    } else if (typeof a === "number" && typeof b === "number") {
      if (a === b) return;
      if (
        isInstant(a) &&
        isInstant(b) &&
        Math.abs(ms(a) - ms(b)) < TOLERANCE_MS
      )
        return;
      if (Math.abs(a - b) <= 1e-12 * Math.max(Math.abs(a), Math.abs(b))) return;
    } else if (a instanceof Date && b instanceof Date) {
      if (Math.abs(+a - +b) < TOLERANCE_MS) return;
    } else if (Array.isArray(a) && Array.isArray(b)) {
      if (a.length !== b.length) {
        out.push(`${path}: ${a.length} items, now ${b.length}`);
        return;
      }
      a.forEach((v, i) => this.compare(`${path}[${i}]`, v, b[i], out));
      return;
    } else if (a && b && typeof a === "object" && typeof b === "object") {
      const ka = Object.keys(a);
      const kb = new Map(Object.entries(b));
      for (const k of ka) {
        const t = this.translate(k);
        const va = (a as Record<string, unknown>)[k];
        if (!kb.has(t)) {
          if (va !== undefined) out.push(`${path}.${k}: gone, was ${show(va)}`);
          continue;
        }
        this.compare(`${path}.${k}`, va, kb.get(t), out);
        kb.delete(t);
      }
      for (const [k, v] of kb)
        if (v !== undefined) out.push(`${path}.${k}: new, ${show(v)}`);
      return;
    } else if (a === b) return;
    out.push(`${path}: ${show(a)}, now ${show(b)}`);
  }

  private note(request: string, found: string[]) {
    for (const what of found) this.differences.push({ request, what });
  }

  private async read(r: Response): Promise<unknown> {
    const kind = r.headers.get("content-type") ?? "";
    if (kind.includes("json")) {
      const text = await r.text();
      // A HEAD answer has the headers of one without the body.
      const body = json(text) as { type?: unknown; data?: unknown } | undefined;
      if (body === undefined) return text;
      // A form action's answer carries its values encoded.
      if (typeof body?.type === "string" && typeof body.data === "string")
        body.data = parse(body.data);
      return body;
    }
    // The two builds render their documents differently; status and headers say enough.
    if (kind.includes("html")) return { html: true };
    if (kind.startsWith("text/")) return await r.text();
    const bytes = new Uint8Array(await r.arrayBuffer());
    // Documents are compared by kind and rough size only.
    if (kind.includes("pdf") || kind.includes("zip"))
      return { starts: String.fromCharCode(...bytes.slice(0, 4)) };
    return { bytes: Bun.hash(bytes).toString() };
  }

  fetch = async (input: string, init: RequestInit = {}): Promise<Response> => {
    this.requests++;
    const url = new URL(input);
    const path = url.pathname + url.search;
    const label = `${init.method ?? "GET"} ${path}`;
    const headers = new Headers(init.headers);
    const before = await fetch(this.old + path, {
      ...init,
      redirect: "manual",
    });
    const mirrored = new Headers(
      [...headers].map(([k, v]) => [k, this.translate(v)] as [string, string]),
    );
    const after = await fetch(this.next + this.translate(path), {
      ...init,
      headers: mirrored,
      body:
        typeof init.body === "string" ? this.translate(init.body) : init.body,
      redirect: "manual",
    });
    const found: string[] = [];
    if (before.status !== after.status)
      found.push(`status ${before.status}, now ${after.status}`);
    for (const name of this.headers) {
      const a = before.headers.get(name);
      const b = after.headers.get(name);
      if (norm(this.translate(a ?? "")) === norm(b ?? "")) continue;
      // A wait that was computed a moment later.
      if (name === "retry-after" && Math.abs(Number(a) - Number(b)) <= 3)
        continue;
      const unpaired: string[] = [];
      if (a !== null && b !== null) this.compare(name, a, b, unpaired);
      else unpaired.push(name);
      if (unpaired.length > 0) found.push(`header ${name}: ${a}, now ${b}`);
    }
    const copy = before.clone();
    const texts = this.exact ? [before.clone(), after.clone()] : null;
    const a = await this.read(before);
    const b = await this.read(after);
    if (before.status === after.status || found.length === 0)
      this.compare("", a, b, found);
    else found.push(`answer ${show(a)}, now ${show(b)}`);
    const kind = copy.headers.get("content-type") ?? "";
    if (texts && found.length === 0 && kind.includes("json")) {
      const [x, y] = await Promise.all(texts.map((r) => r.text()));
      // A form action's values are encoded in an order of their own.
      if (!x!.startsWith('{"type":')) {
        const left = mask(this.translate(x!));
        const right = mask(y!);
        if (left !== right) found.push(`text ${around(left, right)}`);
      }
    }
    this.note(label, found);
    return copy;
  };

  report(limit = 60): void {
    console.log(
      `${this.requests} requests, ${this.differences.length} differences`,
    );
    let last = "";
    for (const d of this.differences.slice(0, limit)) {
      if (d.request !== last) console.log(d.request);
      last = d.request;
      console.log(`    ${d.what}`);
    }
  }
}

function json(text: string): unknown {
  try {
    return JSON.parse(text) as unknown;
  } catch (err) {
    if (err instanceof SyntaxError) return undefined;
    throw err;
  }
}

/** Without what two servers cannot agree on: times and secrets made up on the spot. */
const mask = (text: string) =>
  text
    .replace(/\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z/g, "<time>")
    .replace(/\b1[6-9]\d{11}\b/g, "<ms>")
    .replace(/(kept|keptat|keptrt|keptac)_[A-Za-z0-9_-]{8,}/g, "<secret>")
    .replace(/[A-Za-z0-9_-]{60,}/g, "<opaque>")
    .replace(/("client_id_issued_at":)\d+/g, "$1<s>");

function around(a: string, b: string): string {
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  const cut = (s: string) =>
    JSON.stringify(s.slice(Math.max(0, i - 60), i + 100));
  return `differs at ${i}: ${cut(a)}, now ${cut(b)}`;
}

const norm = (v: string) => v.toLowerCase().replaceAll("; ", ";");

function show(v: unknown): string {
  const s = v instanceof Date ? v.toISOString() : JSON.stringify(v);
  return s === undefined
    ? "undefined"
    : s.length > 200
      ? `${s.slice(0, 200)}…`
      : s;
}

/** A web page's data and the signed-in layout's, from either kind of server. */
export async function webData(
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
  const r = await fetch(`${base}${p === "/" ? "" : p}/__data.json${query}`, {
    headers,
  });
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
