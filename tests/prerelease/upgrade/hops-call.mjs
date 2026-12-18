// Runs INSIDE a seeding container (docker --network none; see upgrade.spec.ts withContainer): one call to the HOPS
// release started there, on the container's own loopback only, with the cookies (the sign-in and its CSRF token) kept
// in a file between calls. Prints the answer's body.
// usage: node hops-call.mjs <port> <cookie-file> <method> <path>
//          [json <body>] | [file <picture-or-file> <type> [<field>=<value> ...]]
// Exit 2: nothing answers yet (HOPS isn't up); exit 1: HOPS answered with an error (its status and body are printed).
import * as fs from 'node:fs';
import * as path from 'node:path';

const [port, jarFile, method, where, how, ...rest] = process.argv.slice(2);
const jar = new Map(fs.existsSync(jarFile) ? JSON.parse(fs.readFileSync(jarFile, 'utf8')) : []);
const headers = { Cookie: [...jar].map(([k, v]) => `${k}=${v}`).join('; ') };
if (jar.has('hops_csrf')) headers['X-CSRF-Token'] = jar.get('hops_csrf');
let body;
if (how === 'json') {
	headers['Content-Type'] = 'application/json';
	body = rest[0];
} else if (how === 'file') {
	const [file, type, ...fields] = rest;
	body = new FormData();
	body.append('file', new Blob([fs.readFileSync(file)], { type }), path.basename(file));
	for (const f of fields) {
		const i = f.indexOf('=');
		body.append(f.slice(0, i), f.slice(i + 1));
	}
}
let res;
try {
	res = await fetch(`http://127.0.0.1:${port}${where}`, { method, headers, body });
} catch {
	process.exit(2);
}
for (const c of res.headers.getSetCookie()) {
	const kv = c.split(';')[0];
	const i = kv.indexOf('=');
	jar.set(kv.slice(0, i), kv.slice(i + 1));
}
fs.writeFileSync(jarFile, JSON.stringify([...jar]));
const text = await res.text();
if (!res.ok) {
	process.stdout.write(`${res.status} ${text.slice(0, 500)}`);
	process.exit(1);
}
process.stdout.write(text);
