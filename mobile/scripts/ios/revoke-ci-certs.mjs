#!/usr/bin/env node
// Revokes the "Apple Development: Created via API" certificates that the
// release workflow's cloud signing mints one per run. They pile up until the
// Apple account hits its certificate cap and Archive fails with
// "Your account has reached the maximum number of certificates".
//
// Usage:
//   ASC_KEY_ID=... ASC_ISSUER_ID=... ASC_PRIVATE_KEY_PATH=... \
//     node scripts/ios/revoke-ci-certs.mjs [--apply]
//
//   (no flag)   list certificates and mark which would be revoked
//   --apply     revoke them
//
// Only DEVELOPMENT certificates whose display name is "Created via API" are
// touched; the distribution certificate and personal development certificates
// are always kept. Certificates are per Apple team, so this also removes the
// cloud-signing certificates of any other project signed by the same team.

import { ascFromEnv } from './asc.mjs';

const apply = process.argv.includes('--apply');
const asc = ascFromEnv();

const { data } = await asc('GET', '/v1/certificates?limit=200');
const targets = data.filter(
  (c) => c.attributes.certificateType === 'DEVELOPMENT' && c.attributes.displayName === 'Created via API'
);
const targetIds = new Set(targets.map((c) => c.id));

for (const c of data) {
  const a = c.attributes;
  const mark = targetIds.has(c.id) ? (apply ? 'REVOKE' : 'would revoke') : 'keep';
  console.log(
    `${mark.padEnd(12)} ${c.id} ${a.certificateType.padEnd(12)} "${a.name}" exp ${a.expirationDate.slice(0, 10)}`
  );
}

if (!apply) {
  console.log(`\n${targets.length} of ${data.length} would be revoked. Re-run with --apply.`);
  process.exit(0);
}

for (const c of targets) {
  await asc('DELETE', `/v1/certificates/${c.id}`);
  console.log(`revoked ${c.id}`);
}
const after = await asc('GET', '/v1/certificates?limit=200');
console.log(`\n${after.data.length} certificates remain.`);
