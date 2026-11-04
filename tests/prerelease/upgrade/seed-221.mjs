// Runs INSIDE the 2.2.1 seeding container (docker --network none; see upgrade.spec.ts seed2):
// talks to HOPS 2.2.1 on the container's own loopback only. Signs in (admin/admin, then the
// forced password change), imports the v2 fixture, and writes 2.2.1's v2 export.
// usage: node seed-221.mjs <port> <fixture> <export-out> <import-result-out> <new-password>
import * as fs from 'node:fs';

const [port, fixture, exportOut, importOut, password] = process.argv.slice(2);
const BASE = `http://127.0.0.1:${port}`;
const jar = new Map();

async function call(method, path, body, json = false) {
	const headers = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') };
	if (jar.has('hops_csrf')) headers['X-CSRF-Token'] = jar.get('hops_csrf');
	if (json) headers['Content-Type'] = 'application/json';
	const res = await fetch(BASE + path, { method, headers, body });
	for (const c of res.headers.getSetCookie()) {
		const kv = c.split(';')[0];
		const i = kv.indexOf('=');
		jar.set(kv.slice(0, i), kv.slice(i + 1));
	}
	const text = await res.text();
	if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${text.slice(0, 500)}`);
	return text;
}

const deadline = Date.now() + 30_000;
for (;;) {
	try {
		if ((await fetch(`${BASE}/api/health`)).ok) break;
	} catch { /* not up yet */ }
	if (Date.now() > deadline) throw new Error('2.2.1 did not start');
	await new Promise((r) => setTimeout(r, 200));
}
const version = JSON.parse(await call('GET', '/api/version')).version;
if (version !== '2.2.1') throw new Error(`expected 2.2.1, got ${version}`);

const login = JSON.parse(await call('POST', '/api/auth/login', JSON.stringify({ username: 'admin', password: 'admin' }), true));
if (login.mustChangePassword) {
	await call('POST', '/api/auth/change-password', JSON.stringify({ oldPassword: 'admin', newPassword: password }), true);
}
const form = new FormData();
form.append('file', new Blob([fs.readFileSync(fixture)], { type: 'application/json' }), 'v2-layouts.json');
fs.writeFileSync(importOut, await call('POST', '/api/config/import', form));
fs.writeFileSync(exportOut, await call('GET', '/api/config/export'));
console.log(`seeded 2.2.1 (${version})`);
