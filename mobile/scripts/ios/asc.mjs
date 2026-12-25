// Minimal App Store Connect API client shared by the release scripts.

import crypto from 'node:crypto';
import fs from 'node:fs';

export class AscError extends Error {
  constructor(method, endpoint, status, body) {
    super(`${method} ${endpoint} -> ${status}\n${body}`);
    this.status = status;
  }
}

const b64url = (buf) => Buffer.from(buf).toString('base64url');

export function ascClient({ keyId, issuerId, privateKey, fetch = globalThis.fetch }) {
  function bearer() {
    const header = b64url(JSON.stringify({ alg: 'ES256', kid: keyId, typ: 'JWT' }));
    const now = Math.floor(Date.now() / 1000);
    const payload = b64url(JSON.stringify({ iss: issuerId, iat: now, exp: now + 600, aud: 'appstoreconnect-v1' }));
    const signer = crypto.createSign('SHA256');
    signer.update(`${header}.${payload}`);
    // ES256 wants the raw r||s pair, not OpenSSL's DER wrapping.
    const sig = signer.sign({ key: privateKey, dsaEncoding: 'ieee-p1363' });
    return `${header}.${payload}.${b64url(sig)}`;
  }

  return async function asc(method, endpoint, body) {
    const headers = { Authorization: `Bearer ${bearer()}` };
    if (body) headers['Content-Type'] = 'application/json';
    const res = await fetch(`https://api.appstoreconnect.apple.com${endpoint}`, {
      method,
      headers,
      body: body && JSON.stringify(body)
    });
    const text = await res.text();
    if (!res.ok) throw new AscError(method, endpoint, res.status, text);
    return text ? JSON.parse(text) : null;
  };
}

export function ascFromEnv() {
  const { ASC_KEY_ID, ASC_ISSUER_ID, ASC_PRIVATE_KEY_PATH } = process.env;
  if (!ASC_KEY_ID || !ASC_ISSUER_ID || !ASC_PRIVATE_KEY_PATH) {
    console.error('Set ASC_KEY_ID, ASC_ISSUER_ID and ASC_PRIVATE_KEY_PATH.');
    process.exit(1);
  }
  return ascClient({
    keyId: ASC_KEY_ID,
    issuerId: ASC_ISSUER_ID,
    privateKey: fs.readFileSync(ASC_PRIVATE_KEY_PATH, 'utf8')
  });
}
