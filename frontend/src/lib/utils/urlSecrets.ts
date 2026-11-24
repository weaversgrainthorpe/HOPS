// Task 166: a password or key is never quoted in a message. An address shown in one (a picture HOPS
// couldn't copy, kept from an older import) loses its `user:password@` and each query parameter named
// for a key, token or password, as the server's configdoc.StripURLSecrets does (same names: compared in
// lower case with "-" and "_" left out). Only for showing: the stored address is unchanged.

const SECRET_PARAMS = new Set(['apikey', 'key', 'token', 'accesstoken', 'auth', 'password', 'pass', 'secret', 'sig', 'signature']);

function isSecretParam(raw: string): boolean {
	let name = raw;
	try {
		name = decodeURIComponent(raw.replace(/\+/g, ' '));
	} catch {
		/* shown as written */
	}
	return SECRET_PARAMS.has(name.trim().toLowerCase().replace(/[-_]/g, ''));
}

function stripParams(q: string): string {
	return q
		.split('&')
		.filter((p) => {
			const name = p.split('=')[0];
			return !(name && isSecretParam(name));
		})
		.join('&');
}

/** The address with any password or key taken out, for showing in a message. */
export function maskUrlSecrets(raw: string): string {
	const hash = raw.indexOf('#');
	let base = hash >= 0 ? raw.slice(0, hash) : raw;
	let frag = hash >= 0 ? raw.slice(hash + 1) : null;
	if (frag !== null) {
		const q = frag.indexOf('?');
		if (q >= 0) {
			const kept = stripParams(frag.slice(q + 1));
			frag = frag.slice(0, q) + (kept ? `?${kept}` : '');
		} else if (frag.includes('=')) {
			frag = stripParams(frag);
		}
	}
	const qi = base.indexOf('?');
	let query: string | null = null;
	if (qi >= 0) {
		query = stripParams(base.slice(qi + 1));
		base = base.slice(0, qi);
	}
	const scheme = base.indexOf('://');
	if (scheme >= 0) {
		const rest = base.slice(scheme + 3);
		const slash = rest.search(/[/\\]/);
		const end = slash >= 0 ? slash : rest.length;
		const authority = rest.slice(0, end);
		const at = authority.lastIndexOf('@');
		if (at >= 0 && authority.slice(0, at).includes(':')) base = base.slice(0, scheme + 3) + authority.slice(at + 1) + rest.slice(end);
	}
	return base + (query ? `?${query}` : '') + (frag ? `#${frag}` : '');
}
