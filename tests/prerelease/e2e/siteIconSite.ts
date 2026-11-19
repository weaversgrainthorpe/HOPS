import * as http from 'node:http';
import * as net from 'node:net';
import type { AddressInfo } from 'node:net';
import { randomBytes, createHash } from 'node:crypto';
import { deflateSync } from 'node:zlib';
import type { Page } from '@playwright/test';
import { getCsrfToken } from '../helpers';

// Task 89: a fixture web site on loopback only (netguard allows loopback), never a real site, for
// Get icon (Add fingerprint, a detector's Add site icon). Each site /site/<id> declares its own icon
// /icon/<id>.png (fresh bytes per run, so its icon is new to HOPS); /plain has no icon. There is no
// /favicon.ico, so a site's icon is the one its page declares.

export interface IconSite {
  base: string;
  /** The address of a site with its own icon. */
  site(id: string): string;
  /** The address of a site with no icon. */
  plain: string;
  /** An address where nothing answers. */
  closed: string;
  close(): Promise<void>;
}

export async function startIconSite(): Promise<IconSite> {
  const salt = randomBytes(8).toString('hex');
  const png = (id: string) => solidPng(createHash('sha256').update(`${id}-${salt}`).digest().subarray(0, 3));
  const server = http.createServer((req, res) => {
    const url = req.url ?? '/';
    let m = /^\/site\/([\w-]+)$/.exec(url);
    if (m) {
      res.writeHead(200, { 'Content-Type': 'text/html' });
      res.end(`<html><head><title>Fixture ${m[1]}</title><link rel="icon" href="/icon/${m[1]}.png"></head><body>fixture</body></html>`);
      return;
    }
    m = /^\/icon\/([\w-]+)\.png$/.exec(url);
    if (m) {
      res.writeHead(200, { 'Content-Type': 'image/png' });
      res.end(png(m[1]));
      return;
    }
    if (url === '/plain') {
      res.writeHead(200, { 'Content-Type': 'text/html' });
      res.end('<html><head><title>Plain</title></head><body>no icon here</body></html>');
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok));
  const base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  const l = net.createServer();
  await new Promise<void>((ok) => l.listen(0, '127.0.0.1', ok));
  const closedPort = (l.address() as AddressInfo).port;
  await new Promise((ok) => l.close(ok));
  return {
    base,
    site: (id) => `${base}/site/${id}`,
    plain: `${base}/plain`,
    closed: `http://127.0.0.1:${closedPort}/`,
    close: () => new Promise<void>((ok) => server.close(() => ok())),
  };
}

// A real 16×16 PNG of one colour (so a browser draws it), the colour picked per site and run.
function solidPng(rgb: Buffer): Buffer {
  const crcTable = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (b: Buffer) => {
    let c = 0xffffffff;
    for (const x of b) c = crcTable[(c ^ x) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type, 'ascii'), data]);
    const c = Buffer.alloc(4);
    c.writeUInt32BE(crc(td));
    return Buffer.concat([len, td, c]);
  };
  const size = 16;
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 2; // truecolour
  const row = Buffer.concat([Buffer.from([0]), ...Array.from({ length: size }, () => rgb)]);
  const raw = Buffer.concat(Array.from({ length: size }, () => row));
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw)),
    chunk('IEND', Buffer.alloc(0)),
  ]);
}

/** Deletes your own fingerprints with these names (the API's list gives their internal keys). */
export async function deleteFingerprintsNamed(page: Page, names: string[]): Promise<void> {
  if (names.length === 0) return;
  const csrf = await getCsrfToken(page.context());
  const r = await page.request.get('/api/discovery/fingerprints');
  const body: { fingerprints: Array<{ hash: number; name: string; source: string }> } = await r.json();
  for (const f of body.fingerprints) {
    if (f.source !== 'builtin' && names.includes(f.name)) {
      await page.request.delete(`/api/discovery/fingerprints/${f.hash}`, { headers: { 'X-CSRF-Token': csrf } });
    }
  }
}
