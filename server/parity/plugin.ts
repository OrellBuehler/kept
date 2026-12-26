import { existsSync, readFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import type { Plugin } from "vite";

const SRC = resolve(import.meta.dirname, "../../src");
const PREFIX = "\0parity:";
const HTTP_HELPERS = /\/lib\/testing\/(external-api|mcp|oauth)\.ts$/;
const NEVER = [
  /\/lib\/testing\//,
  /\/lib\/components\//,
  /\/lib\/server\/db\//,
  /\/lib\/server\/storage\/memory\.ts$/,
  /\/lib\/server\/audit\/context\.ts$/,
  /\/lib\/server\/detached\.ts$/,
  /\.test\.ts$/,
  /\.svelte(\.ts)?$/,
  /\/routes\/api\/app\/v1\/registry\.ts$/,
];

const cache = new Map<string, Map<string, string>>();

function file(id: string): string | null {
  for (const c of [id, `${id}.ts`, join(id, "index.ts")]) {
    if (c.endsWith(".ts") && existsSync(c)) return c;
  }
  return null;
}

function target(from: string, spec: string): string | null {
  if (spec.startsWith("$lib")) return file(spec.replace("$lib", `${SRC}/lib`));
  if (spec.startsWith(".")) return file(resolve(dirname(from), spec));
  return null;
}

function exportsOf(path: string): Map<string, string> {
  const known = cache.get(path);
  if (known) return known;
  const out = new Map<string, string>();
  cache.set(path, out);
  const code = readFileSync(path, "utf8");
  for (const m of code.matchAll(
    /^export\s+(?:async\s+)?(?:function\*?|const|let)\s+(\w+)/gm,
  )) {
    out.set(m[1]!, path);
  }
  for (const m of code.matchAll(
    /^export\s+\{([^}]*)\}\s*(?:from\s+"([^"]+)")?/gm,
  )) {
    const to = m[2] ? target(path, m[2]) : null;
    for (const part of m[1]!.split(",")) {
      const item = part.trim();
      if (!item || item.startsWith("type ")) continue;
      const [name, as] = item.split(/\s+as\s+/);
      out.set((as ?? name)!, (to && exportsOf(to).get(name!)) ?? to ?? path);
    }
  }
  for (const m of code.matchAll(/^export\s+\*\s+from\s+"([^"]+)"/gm)) {
    const to = target(path, m[1]!);
    if (!to) continue;
    for (const [name, at] of exportsOf(to)) {
      if (!out.has(name)) out.set(name, at);
    }
  }
  return out;
}

function moduleName(path: string): string {
  const rel = relative(SRC, path).replace(/\.ts$/, "");
  return rel.replace(/^lib\/server\//, "").replace(/\/index$/, "");
}

export function parityRecorder(): Plugin {
  const mocked = new Map<string, boolean>();
  const usesMocks = (path: string) => {
    let known = mocked.get(path);
    if (known === undefined) {
      known = /vi\.mock\(/.test(readFileSync(path, "utf8"));
      mocked.set(path, known);
    }
    return known;
  };
  return {
    name: "kept-parity-recorder",
    enforce: "pre",
    async resolveId(source, importer, options) {
      if (!importer || importer.startsWith(PREFIX)) return null;
      const from = importer.split("?")[0]!;
      const inTest = from.startsWith(SRC) && from.endsWith(".test.ts");
      const inHelper = from.startsWith(`${SRC}/lib/testing/`);
      if (!inTest && !inHelper) return null;
      if (inTest && usesMocks(from)) return null;
      const found = await this.resolve(source, importer, {
        ...options,
        skipSelf: true,
      });
      if (!found) return null;
      const id = found.id.split("?")[0]!;
      if (!id.startsWith(SRC) || !id.endsWith(".ts")) return null;
      if (NEVER.some((r) => r.test(id))) return null;
      if (/\/hooks\.server\.ts$/.test(id)) {
        return HTTP_HELPERS.test(from) ? PREFIX + id : null;
      }
      if (HTTP_HELPERS.test(from)) return null;
      return PREFIX + id;
    },
    load(id) {
      if (!id.startsWith(PREFIX)) return null;
      const path = id.slice(PREFIX.length);
      const spec = JSON.stringify(path);
      const lines = [
        `import * as m from ${spec};`,
        `export * from ${spec};`,
        `import { wrap, wrapActions, wrapHandle } from ${JSON.stringify(join(import.meta.dirname, "recorder.ts"))};`,
      ];
      const route = /\/routes\/(.*)\/\+(page|layout)?\.?server\.ts$/.exec(path);
      const names = exportsOf(path);
      if (/\/hooks\.server\.ts$/.test(path)) {
        lines.push(`export const handle = wrapHandle(m.handle);`);
      } else if (route || /\/routes\/\+/.test(path)) {
        const kind = path.includes("+page")
          ? "page"
          : path.includes("+layout")
            ? "layout"
            : "endpoint";
        const at = JSON.stringify(`${kind}:${route?.[1] ?? ""}`);
        for (const name of names.keys()) {
          lines.push(
            name === "actions"
              ? `export const actions = wrapActions(${at}, m.actions);`
              : `export const ${name} = wrap(${at} + ${JSON.stringify(`#${name}`)}, m.${name}, true);`,
          );
        }
      } else {
        for (const [name, at] of names) {
          lines.push(
            `export const ${name} = wrap(${JSON.stringify(`${moduleName(at)}.${name}`)}, m.${name});`,
          );
        }
      }
      return lines.join("\n");
    },
  };
}
