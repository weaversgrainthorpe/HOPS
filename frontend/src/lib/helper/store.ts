// The per-browser connection to the HOPS helper: the token the helper gave
// this browser when Allow was chosen, plus the port it was given on and the
// helper's instanceId for this HOPS address. HOPS sends the token only to a
// helper on that port whose untokened hello gives that same instanceId, so it
// never hands the token to some other program on a HOPS helper port.
//
// It is kept in localStorage under a key naming the HOPS address (origin), so
// two HOPS servers opened in one browser never share a connection.
//
// Storage can be missing or throw (private windows, blocked site data, a full
// quota). That is never treated as "not connected": every read and write
// throws HelperError('storage-unavailable') instead, so the page can say why.
import { HelperError } from './errors';

const PREFIX = 'hops-helper-token:';
const PROBE_PREFIX = 'hops-helper-probe:';

export function tokenKey(origin: string): string {
	return PREFIX + origin;
}

export interface HelperConnection {
	token: string;
	port: number;
	instanceId: string;
}

export interface TokenStore {
	/** The kept connection, or null when this browser isn't connected. */
	get(): HelperConnection | null;
	set(c: HelperConnection): void;
	clear(): void;
	/** Throws storage-unavailable unless a write and a removal both work. */
	check(): void;
}

function defaultStorage(): Storage | undefined {
	return typeof localStorage === 'undefined' ? undefined : localStorage;
}

function parse(raw: string | null): HelperConnection | null {
	if (!raw) return null;
	try {
		const v = JSON.parse(raw) as Partial<HelperConnection>;
		if (
			typeof v.token === 'string' &&
			v.token !== '' &&
			typeof v.port === 'number' &&
			typeof v.instanceId === 'string' &&
			v.instanceId !== ''
		) {
			return { token: v.token, port: v.port, instanceId: v.instanceId };
		}
	} catch {
		// Fall through: not a connection this HOPS can use.
	}
	// Not in the current shape (e.g. a bare token from a pre-release build):
	// it can't be checked against a helper, so it counts as no connection and
	// the page shows "not connected", which is true. Connect replaces it.
	return null;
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
		get: () => use((s) => parse(s.getItem(key))),
		set: (c) => use((s) => s.setItem(key, JSON.stringify(c))),
		clear: () => use((s) => s.removeItem(key)),
		check: () =>
			use((s) => {
				const k = PROBE_PREFIX + origin;
				s.setItem(k, '1');
				s.removeItem(k);
			})
	};
}
