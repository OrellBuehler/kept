#!/usr/bin/env node
// Fails when a text of an App Intent names Apple or one of its products. App
// Store Connect refuses such a build with error 90626 ("Invalid Siri Support"),
// but only while it processes the upload, long after altool accepted it.
//
// Usage: node scripts/ios/intent-texts.mjs <path to the built .app>

import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const REFUSED = /\b(apple|siri|iphone|ipad|ipod|mac|macbook|macos|ios|ipados|watchos|homepod|airpods|carplay)\b/i;
const SYSTEM_IDENTIFIER = /^com\.apple\./;

function strings(value) {
  if (typeof value === 'string') return [value];
  return value && typeof value === 'object' ? Object.values(value).flatMap(strings) : [];
}

export function refusedTexts(metadata) {
  return [...new Set(strings(metadata))].filter((s) => REFUSED.test(s) && !SYSTEM_IDENTIFIER.test(s));
}

function main() {
  const app = process.argv[2];
  if (!app) {
    console.error('Usage: intent-texts.mjs <path to the built .app>');
    process.exit(1);
  }
  const files = fs
    .readdirSync(app, { recursive: true })
    .filter((f) => f.endsWith('.actionsdata'))
    .map((f) => path.join(app, f));
  if (files.length === 0) {
    console.error(`::error::${app} contains no App Intents metadata`);
    process.exit(1);
  }
  const refused = files.flatMap((f) => refusedTexts(JSON.parse(fs.readFileSync(f, 'utf8'))));
  for (const text of refused) {
    console.error(`::error::App Store Connect refuses this App Intent text, it names Apple or a product of it: "${text}"`);
  }
  if (refused.length > 0) process.exit(1);
  console.log(`OK: no App Intent text names Apple or its products (${files.length} metadata files)`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(fs.realpathSync(process.argv[1])).href) {
  main();
}
