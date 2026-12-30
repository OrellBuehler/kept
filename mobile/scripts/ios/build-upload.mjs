#!/usr/bin/env node
// Waits until App Store Connect has processed an uploaded build, and fails with
// Apple's errors when it refuses it. altool only confirms that the upload arrived.
//
// Usage:
//   ASC_KEY_ID=... ASC_ISSUER_ID=... ASC_PRIVATE_KEY_PATH=... \
//     node scripts/ios/build-upload.mjs <bundle id> <version> <build number>

import fs from 'node:fs';
import { setTimeout as sleep } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';
import { AscError, ascFromEnv } from './asc.mjs';

const MINUTE = 60 * 1000;

async function findApp(asc, bundleId) {
  const query = new URLSearchParams({ 'filter[bundleId]': bundleId, 'fields[apps]': 'bundleId', limit: '200' });
  const { data } = await asc('GET', `/v1/apps?${query}`);
  const found = data.find((a) => a.attributes.bundleId === bundleId);
  if (!found) throw new Error(`The App Store Connect account has no app with the bundle ID ${bundleId}.`);
  return found.id;
}

async function latestUpload(asc, appId, version, build) {
  const query = new URLSearchParams({
    'filter[cfBundleShortVersionString]': version,
    'filter[cfBundleVersion]': build,
    'filter[platform]': 'IOS',
    limit: '200'
  });
  const { data } = await asc('GET', `/v1/apps/${appId}/buildUploads?${query}`);
  // A refused build number can be uploaded again.
  return data.sort((a, b) => Date.parse(b.attributes.createdDate) - Date.parse(a.attributes.createdDate))[0];
}

function isTemporary(error) {
  return error instanceof AscError ? error.status === 429 || error.status >= 500 : error instanceof TypeError;
}

export async function waitForUpload(
  asc,
  { bundleId, version, build, timeout = 60 * MINUTE, interval = MINUTE / 2, wait = sleep, log = console.log }
) {
  let appId;
  let last;
  for (let waited = 0; ; waited += interval) {
    try {
      appId ??= await findApp(asc, bundleId);
      const state = (await latestUpload(asc, appId, version, build))?.attributes.state;
      const current = state?.state ?? 'NOT_LISTED';
      if (current !== last) log(`${version} (${build}): ${current}`);
      last = current;
      if (current === 'COMPLETE' || current === 'FAILED') {
        return { complete: current === 'COMPLETE', errors: state.errors ?? [], warnings: state.warnings ?? [] };
      }
    } catch (error) {
      if (!isTemporary(error)) throw error;
      log(`App Store Connect did not answer, trying again: ${error.message}`);
    }
    if (waited >= timeout) {
      throw new Error(
        `App Store Connect has not finished processing ${version} (${build}) after ${timeout / MINUTE} minutes ` +
          `(${last ?? 'no answer'}). Look at TestFlight, Build Uploads, or run this job again.`
      );
    }
    await wait(interval);
  }
}

const annotate = (level, { code, description }) =>
  console.log(`::${level}::${[code, description].filter(Boolean).join(': ').replaceAll('\n', ' ')}`);

async function main() {
  const [bundleId, version, build] = process.argv.slice(2);
  if (!bundleId || !version || !build) {
    console.error('Usage: build-upload.mjs <bundle id> <version> <build number>');
    process.exit(1);
  }
  try {
    const { complete, errors, warnings } = await waitForUpload(ascFromEnv(), { bundleId, version, build });
    for (const w of warnings) annotate('warning', w);
    for (const e of errors) annotate('error', e);
    if (complete) return;
    console.error(`::error::App Store Connect refused ${version} (${build}).`);
  } catch (error) {
    console.error(`::error::${error.message}`);
  }
  process.exit(1);
}

if (process.argv[1] && import.meta.url === pathToFileURL(fs.realpathSync(process.argv[1])).href) {
  await main();
}
