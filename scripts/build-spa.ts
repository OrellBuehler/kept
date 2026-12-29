// Builds the web app as a single-page app for the Go server: a copy of src/ in
// .spa/ whose pages fetch their data from it, built with SvelteKit's fallback
// page and written to server/internal/dist/dist. A page has a +page.ts for that
// (see src/lib/page-data.ts); one that still has only the load of the server in
// src/ gets it here.
import { createHash } from "node:crypto";
import {
  cpSync,
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { dirname, join, relative } from "node:path";
import { gzipSync } from "node:zlib";
import type { Adapter, Builder } from "@sveltejs/kit";
import { sveltekit } from "@sveltejs/kit/vite";
import tailwindcss from "@tailwindcss/vite";
import { SvelteKitPWA } from "@vite-pwa/sveltekit";
import { createBuilder, type Plugin } from "vite";
import { csp } from "../src/lib/csp-config.ts";
import { pwaOptions } from "../src/lib/pwa-config.ts";
import { generateServiceWorker } from "./adapter-bun.js";

const root = dirname(import.meta.dirname);
const source = join(root, "src");
const work = join(root, ".spa");
const out = join(root, "server/internal/dist/dist");
const SHELL = "200.html";
const FORBIDDEN =
  /\/src\/lib\/(server|testing)\/|\+(page|layout)\.server\.|\+server\.|\/node_modules\/(drizzle-orm|nodemailer|pdfmake|@simplewebauthn\/server)\//;

function walk(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    return entry.isDirectory() ? walk(path) : [path];
  });
}

function readsUrl(code: string, file: string): boolean | null {
  if (!/export\s+(const|async function|function)\s+load\b/.test(code)) {
    return null;
  }
  const args = code.match(
    /export\s+const\s+load\b[^=]*=\s*(?:async\s*)?\(([^)]*)\)/,
  )?.[1];
  if (args === undefined) throw new Error(`cannot read the load of ${file}`);
  const trimmed = args.trim();
  if (trimmed === "") return false;
  return trimmed.startsWith("{") ? /\burl\b/.test(trimmed) : true;
}

/** The pages of the Go server and whether they have data, by directory. */
function serverPages(): Map<string, boolean> {
  const { pages } = JSON.parse(
    readFileSync(join(root, "server/cmd/kept/routes.json"), "utf8"),
  ) as { pages: Record<string, { load: boolean }> };
  return new Map(Object.entries(pages).map(([dir, p]) => [dir, p.load]));
}

/** Writes the copy and returns the route ids that must come out as pages. */
function generate(): string[] {
  rmSync(work, { recursive: true, force: true });
  const skip =
    /^(lib\/(server|testing)|routes\/api|hooks\.server\.ts)(\/|$)|\.test\.ts$|(^|\/)\+server\.ts$|\.server\.ts$/;
  cpSync(source, join(work, "src"), {
    recursive: true,
    filter: (from) => !skip.test(relative(source, from)),
  });
  cpSync(join(root, "static"), join(work, "static"), { recursive: true });
  cpSync(join(root, "scripts/spa/load.ts"), join(work, "src/lib/page-data.ts"));

  const routes = join(source, "routes");
  const pages = new Set<string>();
  const loads = new Set<string>();
  for (const file of walk(routes)) {
    const name = relative(routes, file);
    if (name.startsWith("api/")) continue;
    const match = name.match(
      /(^|\/)\+(page|layout)(\.svelte|\.ts|\.server\.ts)$/,
    );
    if (!match) {
      if (/(^|\/)\+(page|layout)@.*$/.test(name)) {
        throw new Error(`${name}: resets are not handled`);
      }
      continue;
    }
    const [, , kind, ext] = match;
    const dir = dirname(name) === "." ? "" : dirname(name);
    if (kind === "page") pages.add(dir);
    if (ext === ".svelte") continue;
    const target = join(work, "src/routes", dir, `+${kind}.ts`);
    if (ext === ".server.ts") {
      if (existsSync(join(routes, dir, `+${kind}.ts`))) continue;
      const search = readsUrl(readFileSync(file, "utf8"), name);
      if (search === null) continue;
      mkdirSync(dirname(target), { recursive: true });
      writeFileSync(
        target,
        kind === "layout"
          ? `import { layoutLoad } from "$lib/page-data";\n\nexport const load = layoutLoad();\n`
          : `import { pageLoad } from "$lib/page-data";\n\nexport const load = pageLoad({ search: ${search} });\n`,
      );
    }
    if (kind === "page") loads.add(dir);
    else if (dir !== "(app)") {
      throw new Error(`${name}: the server has data for one layout only`);
    }
  }

  const served = serverPages();
  for (const dir of new Set([...pages, ...served.keys()])) {
    if (!pages.has(dir)) {
      throw new Error(`${dir}: the server has a page the web app does not`);
    }
    if (loads.has(dir) !== (served.get(dir) ?? false)) {
      throw new Error(
        loads.has(dir)
          ? `${dir}: the page asks for data the server does not have`
          : `${dir}: the server has data for the page: add a +page.ts (src/lib/page-data.ts)`,
      );
    }
  }

  writeFileSync(
    join(work, "src/routes/+layout.ts"),
    "export const ssr = false;\nexport const prerender = false;\n",
  );
  // .spa/ is ignored by git, which hides it from Tailwind's source detection.
  const css = join(work, "src/app.css");
  writeFileSync(css, `${readFileSync(css, "utf8")}\n@source "./";\n`);
  // The Svelte plugin reads the dependencies to know which packages to compile.
  for (const file of ["package.json", "tsconfig.json"]) {
    cpSync(join(root, file), join(work, file));
  }
  return [...pages].map((dir) => `/${dir}`).sort();
}

function adapter(expected: string[]): Adapter {
  return {
    name: "kept-spa",
    async adapt(builder: Builder) {
      const built = builder.routes
        .filter((route) => route.page.methods.length > 0)
        .map((route) => route.id as string)
        .sort();
      const missing = expected.filter((id) => !built.includes(id));
      const extra = built.filter((id) => !expected.includes(id));
      if (missing.length || extra.length) {
        throw new Error(
          `routes differ; missing: ${missing.join(" ")}; unexpected: ${extra.join(" ")}`,
        );
      }
      console.log(`${built.length} page routes:\n  ${built.join("\n  ")}`);
      await generateServiceWorker(builder, pwaOptions.workbox ?? {});
      builder.writeClient(out);
      const shell = join(out, SHELL);
      await builder.generateFallback(shell);
      writeFileSync(
        shell,
        readFileSync(shell, "utf8").replace(
          "</body>",
          "<noscript>Kept needs JavaScript. Turn it on in the browser and reload the page.</noscript></body>",
        ),
      );
    },
  };
}

function bundleCheck(): Plugin {
  return {
    name: "kept-spa-check",
    generateBundle(_, bundle) {
      if (this.environment.name !== "client") return;
      for (const chunk of Object.values(bundle)) {
        if (chunk.type !== "chunk") continue;
        const bad = chunk.moduleIds.find(
          (id) => FORBIDDEN.test(id) || id.startsWith(`${source}/`),
        );
        if (bad) this.error(`server code in the client bundle: ${bad}`);
      }
    },
  };
}

async function build(expected: string[]) {
  process.chdir(work);
  const builder = await createBuilder({
    configFile: false,
    root: work,
    plugins: [
      tailwindcss(),
      sveltekit({
        adapter: adapter(expected),
        alias: { $lib: "src/lib", "$lib/*": "src/lib/*" },
      }),
      SvelteKitPWA(pwaOptions),
      bundleCheck(),
    ],
    optimizeDeps: {
      exclude: ["pdfjs-dist", "zxing-wasm", "@napi-rs/canvas", "pdfmake"],
    },
  });
  await builder.buildApp();
}

// What the server has to know: the version, and the policy, which goes out as a
// header, so the shell's inline script needs its hash.
function writeInfo() {
  const html = readFileSync(join(out, SHELL), "utf8");
  const hashes = [
    ...html.matchAll(/<script(?![^>]*\ssrc=)[^>]*>([\s\S]*?)<\/script>/g),
  ].map(
    ([, body]) =>
      `sha256-${createHash("sha256").update(body!).digest("base64")}`,
  );
  if (hashes.length === 0) throw new Error("no bootstrap script in the shell");
  const directives = {
    ...(csp.directives as Record<string, string[]>),
  };
  directives["script-src"] = [...directives["script-src"]!, ...hashes];
  const header = Object.entries(directives)
    .map(([name, values]) =>
      [
        name,
        ...values.map((v) =>
          /^(self|none|unsafe-.*|sha256-.*)$/.test(v) ? `'${v}'` : v,
        ),
      ].join(" "),
    )
    .join("; ");
  const { version } = JSON.parse(
    readFileSync(join(root, "package.json"), "utf8"),
  );
  writeFileSync(
    join(out, "build.json"),
    `${JSON.stringify({ version, csp: header }, null, 2)}\n`,
  );
}

/** Keeps one copy of each file: gzip where it pays, as `<name>.gz`. */
function compress() {
  let files = 0;
  let raw = 0;
  let stored = 0;
  for (const file of walk(out)) {
    if (file.endsWith("build.json")) continue;
    const content = readFileSync(file);
    const gz = gzipSync(content, { level: 9 });
    const pays = gz.length < content.length * 0.95;
    if (pays) {
      writeFileSync(`${file}.gz`, gz);
      rmSync(file);
    }
    files++;
    raw += content.length;
    stored += pays ? gz.length : statSync(file).size;
  }
  const mib = (n: number) => `${(n / 1024 / 1024).toFixed(2)} MiB`;
  console.log(`${files} files, ${mib(raw)}, stored ${mib(stored)}`);
}

const started = Date.now();
const expected = generate();
// The placeholder stays: it lets the Go package compile before a first build.
if (existsSync(out)) {
  for (const name of readdirSync(out)) {
    if (name !== ".gitkeep")
      rmSync(join(out, name), { recursive: true, force: true });
  }
}
mkdirSync(out, { recursive: true });
writeFileSync(join(out, ".gitkeep"), "");
await build(expected);
writeInfo();
compress();
console.log(`built in ${((Date.now() - started) / 1000).toFixed(1)}s`);
