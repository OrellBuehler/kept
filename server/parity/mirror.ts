/**
 * Sends every request to two servers and compares the answers. Ids that each server made up are
 * paired as they appear, and translated in later requests, so a whole session can be mirrored.
 */
const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g;
const TOLERANCE_MS = 120_000;
const RANDOM = [
  /^[0-9a-f]{64}$/,
  /^(kept_|kmcp_|kref_|kcode_)?[A-Za-z0-9_-]{22,90}$/,
  /^[A-Z2-7]{32,}$/,
];

const isInstant = (v: unknown): v is string | number =>
  typeof v === "number"
    ? v > 1.6e12 && v < 2.2e12
    : typeof v === "string" && /^\d{4}-\d\d-\d\dT[\d:.]+Z$/.test(v);
const ms = (v: string | number) =>
  typeof v === "number" ? v : Date.parse(v);

export interface Difference {
  request: string;
  what: string;
}

export class Mirror {
  readonly ids = new Map<string, string>();
  readonly differences: Difference[] = [];
  readonly tokens = new Map<string, string>();
  requests = 0;

  constructor(
    readonly old: string,
    readonly next: string,
  ) {}

  translate(text: string): string {
    let out = text.replace(UUID, (id) => this.ids.get(id) ?? id);
    for (const [a, b] of this.tokens) out = out.replaceAll(a, b);
    return out;
  }

  /** Compares two values, learning which ids belong together. */
  compare(path: string, a: unknown, b: unknown, out: string[]): void {
    if (out.length > 20) return;
    if (typeof a === "string" && typeof b === "string") {
      const ia = a.match(UUID) ?? [];
      const ib = b.match(UUID) ?? [];
      if (ia.length === ib.length)
        ia.forEach((id, i) => {
          if (!this.ids.has(id)) this.ids.set(id, ib[i]!);
        });
      if (this.translate(a) === b) return;
      if (isInstant(a) && isInstant(b) && Math.abs(ms(a) - ms(b)) < TOLERANCE_MS)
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
      if (isInstant(a) && isInstant(b) && Math.abs(a - b) < TOLERANCE_MS) return;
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
    if (kind.includes("json")) return await r.json();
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
    const before = await fetch(this.old + path, { ...init, redirect: "manual" });
    const mirrored = new Headers(
      [...headers].map(([k, v]) => [k, this.translate(v)] as [string, string]),
    );
    if (mirrored.has("origin")) mirrored.set("origin", this.next);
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
    for (const name of [
      "content-type",
      "cache-control",
      "location",
      "content-disposition",
      "x-frame-options",
      "referrer-policy",
      "x-content-type-options",
    ]) {
      const a = before.headers.get(name);
      const b = after.headers.get(name);
      if (norm(this.translate(a ?? "")) !== norm(b ?? ""))
        found.push(`header ${name}: ${a}, now ${b}`);
    }
    const copy = before.clone();
    const a = await this.read(before);
    const b = await this.read(after);
    if (before.status === after.status || found.length === 0)
      this.compare("", a, b, found);
    else found.push(`answer ${show(a)}, now ${show(b)}`);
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

const norm = (v: string) => v.toLowerCase().replaceAll("; ", ";");

function show(v: unknown): string {
  const s = v instanceof Date ? v.toISOString() : JSON.stringify(v);
  return s === undefined ? "undefined" : s.length > 200 ? `${s.slice(0, 200)}…` : s;
}
