// The per-browser connection to the HOPS helper: the token the helper gave
// this browser when Allow was chosen, kept in localStorage under a key that
// names the HOPS address (origin), so two HOPS servers opened in one browser
// never share a token.
//
// Storage can be missing or throw (private windows, blocked site data, a full
// quota). That is never treated as "not connected": every read and write
// throws HelperError('storage-unavailable') instead, so the page can say why.
import { HelperError } from './errors';

const PREFIX = 'hops-helper-token:';

export function tokenKey(origin: string): string {
	return PREFIX + origin;
}

export interface TokenStore {
	/** The kept token, or null when this browser isn't connected. */
	get(): string | null;
	set(token: string): void;
	clear(): void;
}

function defaultStorage(): Storage | undefined {
	return typeof localStorage === 'undefined' ? undefined : localStorage;
}

export function createTokenStore(
	origin: string,
	storage: () => Storage | undefined = defaultStorage
): TokenStore {
	const key = tokenKey(origin);
	function use<T>(fn: (s: Storage) => T): T {
		let s: Storage | undefined;
		try {
			s = storage();
			if (!s) throw new Error('no localStorage in this browser');
			return fn(s);
		} catch (e) {
			throw new HelperError('storage-unavailable', e instanceof Error ? e.message : String(e));
		}
	}
	return {
		get: () => use((s) => s.getItem(key) || null),
		set: (token) => use((s) => s.setItem(key, token)),
		clear: () => use((s) => s.removeItem(key))
	};
}
