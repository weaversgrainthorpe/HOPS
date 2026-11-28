// Task 166: a password or key is never quoted in a message. An address shown in one (a picture HOPS
// couldn't copy, kept from an older import) loses its `user:password@` and each query parameter that
// carries a key, token or password, as the server's configdoc.StripURLSecrets does (the same rule:
// isSensitiveParam below). Only for showing: the stored address is unchanged.

// THE parameter rule, the server's logbuf.IsSensitiveParam. Its lists are the server's, generated
// ($lib/generated/secrets.ts); the rule itself is two copies that both pass one shared file of cases,
// backend/internal/logbuf/testdata/sensitive_params.json (urlSecrets.test.ts; decision 16).
import { SENSITIVE_LAST_WORDS, SENSITIVE_PARAMS, SENSITIVE_PARTS, SENSITIVE_SUFFIXES, SENSITIVE_WORDS } from '$lib/generated/secrets';

export { SENSITIVE_LAST_WORDS, SENSITIVE_PARAMS, SENSITIVE_PARTS, SENSITIVE_SUFFIXES, SENSITIVE_WORDS };

/** A name's lower-case words, split at punctuation and at lower→upper camelCase (logbuf.keyWords). */
function keyWords(key: string): string[] {
	const words: string[] = [];
	let cur = '';
	let prev = '';
	const isAlnum = (c: string) => /[\p{L}\p{N}]/u.test(c);
	const isUpper = (c: string) => /\p{Lu}/u.test(c);
	const isLowerOrDigit = (c: string) => /[\p{Ll}\p{N}]/u.test(c);
	for (const c of key) {
		if (!isAlnum(c)) {
			if (cur) words.push(cur.toLowerCase());
			cur = '';
		} else if (isUpper(c) && prev && isLowerOrDigit(prev)) {
			if (cur) words.push(cur.toLowerCase());
			cur = c;
		} else {
			cur += c;
		}
		prev = c;
	}
	if (cur) words.push(cur.toLowerCase());
	return words;
}

/**
 * Whether a web address's parameter carries a secret. Twin of the server's logbuf.IsSensitiveParam;
 * shared cases: backend/internal/logbuf/testdata/sensitive_params.json.
 */
export function isSensitiveParam(name: string): boolean {
	const k = name.toLowerCase().replace(/[^\p{L}\p{N}]/gu, '');
	if (SENSITIVE_PARTS.some((p) => k.includes(p))) return true;
	if (SENSITIVE_SUFFIXES.some((s) => k.endsWith(s))) return true;
	const words = keyWords(name);
	if (words.some((w) => SENSITIVE_WORDS.includes(w))) return true;
	if (SENSITIVE_PARAMS.includes(name.toLowerCase())) return true;
	return words.length > 0 && SENSITIVE_LAST_WORDS.includes(words[words.length - 1]);
}

function isSecretParam(raw: string): boolean {
	let name = raw;
	try {
		name = decodeURIComponent(raw.replace(/\+/g, ' '));
	} catch {
		/* nsf: allow A name that can't be decoded is shown to the user as written. */
	}
	return isSensitiveParam(name.trim());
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
