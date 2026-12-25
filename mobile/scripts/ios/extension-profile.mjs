#!/usr/bin/env node
// Writes the App Store provisioning profile of an app extension to a file,
// registering the bundle ID, enabling its capabilities and creating the profile
// through the App Store Connect API when needed, so nothing has to be clicked in
// the Apple Developer portal.
//
// Usage:
//   ASC_KEY_ID=... ASC_ISSUER_ID=... ASC_PRIVATE_KEY_PATH=... DIST_CERT_SERIAL=... \
//     node scripts/ios/extension-profile.mjs <bundle id> <profile name> <output path> [capability...]
//
// DIST_CERT_SERIAL is the serial number (hex) of the distribution certificate
// that signs the export. A capability is a key of CAPABILITIES below.

import fs from 'node:fs';
import { pathToFileURL } from 'node:url';
import { AscError, ascFromEnv } from './asc.mjs';

const DAY = 24 * 60 * 60 * 1000;

export const CAPABILITIES = {
  'complete-data-protection': {
    type: 'DATA_PROTECTION',
    setting: 'DATA_PROTECTION_PERMISSION_LEVEL',
    option: 'COMPLETE_PROTECTION',
    entitlement: 'com.apple.developer.default-data-protection',
    value: 'NSFileProtectionComplete'
  }
};

export function normalizeSerial(serial) {
  return serial.trim().replace(/^0+/, '').toUpperCase();
}

// The entitlements sit as a plain XML plist inside the signed profile.
function grants(profileContent, { entitlement, value }) {
  const xml = Buffer.from(profileContent, 'base64').toString('latin1');
  const key = entitlement.replaceAll('.', '\\.');
  return new RegExp(`<key>${key}</key>\\s*<string>${value}</string>`).test(xml);
}

export function isUsable(profile, { bundleIdId, certificateId, capabilities, now }) {
  const a = profile.attributes;
  return (
    a.profileType === 'IOS_APP_STORE' &&
    a.profileState === 'ACTIVE' &&
    Date.parse(a.expirationDate) - now >= DAY &&
    profile.relationships.bundleId.data?.id === bundleIdId &&
    profile.relationships.certificates.data.some((c) => c.id === certificateId) &&
    capabilities.every((c) => grants(a.profileContent, c))
  );
}

async function findOrRegisterBundleId(asc, identifier, log) {
  const query = new URLSearchParams({ 'filter[identifier]': identifier, limit: '200' });
  const { data } = await asc('GET', `/v1/bundleIds?${query}`);
  // The filter also returns longer identifiers that start with this one.
  const found = data.find((b) => b.attributes.identifier === identifier);
  if (found) return found.id;
  const created = await asc('POST', '/v1/bundleIds', {
    data: {
      type: 'bundleIds',
      attributes: { identifier, name: identifier.replace(/[^A-Za-z0-9]+/g, ' '), platform: 'IOS' }
    }
  });
  log(`registered bundle ID ${identifier}`);
  return created.data.id;
}

async function ensureCapability(asc, bundleIdId, capability, log) {
  const { data } = await asc('GET', `/v1/bundleIds/${bundleIdId}/bundleIdCapabilities`);
  const found = data.find((c) => c.attributes.capabilityType === capability.type);
  const configured = found?.attributes.settings?.some(
    (s) => s.key === capability.setting && s.options?.some((o) => o.key === capability.option && o.enabled !== false)
  );
  if (configured) return;
  const attributes = {
    capabilityType: capability.type,
    settings: [{ key: capability.setting, options: [{ key: capability.option, enabled: true }] }]
  };
  if (found) {
    await asc('PATCH', `/v1/bundleIdCapabilities/${found.id}`, {
      data: { type: 'bundleIdCapabilities', id: found.id, attributes }
    });
  } else {
    await asc('POST', '/v1/bundleIdCapabilities', {
      data: {
        type: 'bundleIdCapabilities',
        attributes,
        relationships: { bundleId: { data: { type: 'bundleIds', id: bundleIdId } } }
      }
    });
  }
  log(`set capability ${capability.type} to ${capability.option}`);
}

async function findCertificate(asc, serial) {
  const query = new URLSearchParams({ 'filter[certificateType]': 'DISTRIBUTION,IOS_DISTRIBUTION', limit: '200' });
  const { data } = await asc('GET', `/v1/certificates?${query}`);
  const found = data.find((c) => normalizeSerial(c.attributes.serialNumber) === normalizeSerial(serial));
  if (!found) {
    throw new Error(
      `The App Store Connect account has no distribution certificate with serial ${normalizeSerial(serial)}. ` +
        'IOS_DIST_CERT_P12_BASE64 holds a revoked certificate or one of another team: export the current Apple ' +
        'Distribution certificate as .p12 and update that secret and IOS_DIST_CERT_PASSWORD.'
    );
  }
  return found.id;
}

export async function ensureProfile(
  asc,
  { bundleId, name, serial, capabilities = [], now = Date.now(), log = console.log }
) {
  const certificateId = await findCertificate(asc, serial);
  const bundleIdId = await findOrRegisterBundleId(asc, bundleId, log);
  // Before looking at profiles: changing a capability invalidates them.
  for (const capability of capabilities) {
    await ensureCapability(asc, bundleIdId, capability, log);
  }

  const query = new URLSearchParams({
    'filter[name]': name,
    include: 'bundleId,certificates',
    'limit[certificates]': '50',
    limit: '200'
  });
  const { data } = await asc('GET', `/v1/profiles?${query}`);
  const named = data.filter((p) => p.attributes.name === name);
  const usable = named.find((p) => isUsable(p, { bundleIdId, certificateId, capabilities, now }));
  if (usable) {
    log(`reusing profile '${name}'`);
    return usable.attributes.profileContent;
  }

  for (const stale of named.filter((p) => p.relationships.bundleId.data?.id === bundleIdId)) {
    await asc('DELETE', `/v1/profiles/${stale.id}`);
    log(`deleted unusable profile '${name}'`);
  }
  const created = await asc('POST', '/v1/profiles', {
    data: {
      type: 'profiles',
      attributes: { name, profileType: 'IOS_APP_STORE' },
      relationships: {
        bundleId: { data: { type: 'bundleIds', id: bundleIdId } },
        certificates: { data: [{ type: 'certificates', id: certificateId }] }
      }
    }
  });
  log(`created profile '${name}'`);
  return created.data.attributes.profileContent;
}

export function explain(error, { bundleId, name, capabilities = [] }) {
  if (!(error instanceof AscError)) return error.message;
  const enable = capabilities.map((c) => ` with ${c.type} set to ${c.option}`).join('');
  const byHand =
    `By hand: in the Apple Developer portal register the App ID ${bundleId}${enable} and create an App Store ` +
    `profile named '${name}' for it with the Apple Distribution certificate, then run the workflow again.`;
  if (error.status === 401 || error.status === 403) {
    return (
      `${error.message}\nThe API refused the key. It needs the role Admin or App Manager with access to ` +
      `certificates, identifiers and profiles, and no agreement may be waiting to be accepted. ${byHand}`
    );
  }
  return `${error.message}\n${byHand}`;
}

async function main() {
  const [bundleId, name, output, ...wanted] = process.argv.slice(2);
  const serial = process.env.DIST_CERT_SERIAL;
  if (!bundleId || !name || !output || !serial || !wanted.every((w) => Object.hasOwn(CAPABILITIES, w))) {
    console.error(
      'Usage: DIST_CERT_SERIAL=... extension-profile.mjs <bundle id> <profile name> <output path> ' +
        `[${Object.keys(CAPABILITIES).join('|')}...]`
    );
    process.exit(1);
  }
  const capabilities = wanted.map((w) => CAPABILITIES[w]);
  try {
    const content = await ensureProfile(ascFromEnv(), { bundleId, name, serial, capabilities });
    fs.writeFileSync(output, Buffer.from(content, 'base64'), { mode: 0o600 });
  } catch (error) {
    console.error(explain(error, { bundleId, name, capabilities }));
    process.exit(1);
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(fs.realpathSync(process.argv[1])).href) {
  await main();
}
