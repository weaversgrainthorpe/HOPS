// SSH tile preset: an ssh:// tile is an ordinary link tile whose URL is built
// from Host / Port / User fields. The browser hands ssh:// to the computer's
// own SSH app; HOPS stores no credentials and runs no terminal.

import { isValidUrl } from './url';

export interface SshFields {
	host: string;
	/** Blank means 22. */
	port: string;
	/** Optional. */
	user: string;
}

export type SshErrors = Partial<Record<keyof SshFields, string>>;

export const SSH_DEFAULT_PORT = '22';

export function isSshUrl(url: string | undefined | null): boolean {
	return typeof url === 'string' && url.trim().toLowerCase().startsWith('ssh://');
}

const LABEL = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i;
const IPV4 = /^\d{1,3}(?:\.\d{1,3}){3}$/;
const USER = /^[a-z0-9._-]+$/i;

function validHostname(h: string): boolean {
	if (h.length > 253) return false;
	return h.split('.').every((l) => LABEL.test(l));
}

function validIPv4(h: string): boolean {
	return IPV4.test(h) && h.split('.').every((o) => Number(o) <= 255);
}

function validIPv6Bracketed(h: string): boolean {
	if (!/^\[[0-9a-f:.]+\]$/i.test(h) || !h.includes(':')) return false;
	try {
		// The URL parser is the authority on what an IPv6 literal is.
		return new URL(`http://${h}`).hostname.length > 2;
	} catch {
		return false;
	}
}

/** Field-by-field errors; an empty object means valid. */
export function validateSsh(f: SshFields): SshErrors {
	const errors: SshErrors = {};
	const host = f.host.trim();
	const port = f.port.trim();
	const user = f.user.trim();
	if (!host) {
		errors.host = 'Host is required.';
	} else if (/[\s/@?#]/.test(host)) {
		errors.host = 'Host cannot contain spaces or / @ ? #.';
	} else if (host.startsWith('[')) {
		if (!validIPv6Bracketed(host)) errors.host = 'Not a valid IPv6 address (write it in brackets, e.g. [fd00::1]).';
	} else if (host.includes(':')) {
		errors.host = 'Put an IPv6 address in brackets, e.g. [fd00::1]; put the port in the Port field.';
	} else if (/^[\d.]+$/.test(host)) {
		if (!validIPv4(host)) errors.host = 'Not a valid IPv4 address.';
	} else if (!validHostname(host)) {
		errors.host = 'Not a valid hostname (letters, digits, dots and hyphens).';
	}
	if (port && !(/^\d{1,5}$/.test(port) && Number(port) >= 1 && Number(port) <= 65535)) {
		errors.port = 'Port must be a whole number from 1 to 65535.';
	}
	if (user && !USER.test(user)) {
		errors.user = 'User may contain only letters, digits, dot, hyphen and underscore.';
	}
	return errors;
}

/** ssh://[user@]host[:port], with :22 left out. Assumes validated fields. */
export function buildSshUrl(f: SshFields): string {
	const host = f.host.trim();
	const port = f.port.trim();
	const user = f.user.trim();
	const p = port && port !== SSH_DEFAULT_PORT ? `:${Number(port)}` : '';
	return `ssh://${user ? `${user}@` : ''}${host}${p}`;
}

// user[:password]@, host, :port. Read here, not with URL: browsers older than Chrome 130 find no host in ssh://.
const SSH_ADDRESS = /^ssh:\/\/(?:([^:@/?#]*)(?::[^@/?#]*)?@)?(\[[^\]/?#]+\]|[^:@/?#[\]\s]+)(?::(\d*))?(?=$|[/?#])/i;

/** The fields behind an ssh:// URL, or null when it isn't one (or can't be read). */
export function parseSshUrl(url: string): SshFields | null {
	const m = SSH_ADDRESS.exec(url.trim());
	if (!m) return null;
	try {
		return { host: m[2], port: m[3] || SSH_DEFAULT_PORT, user: decodeURIComponent(m[1] ?? '') };
	} catch {
		return null;
	}
}

/**
 * The fields behind an ssh:// URL that says nothing more than they do (no password, path, ? or #) and holds nothing
 * they refuse (validateSsh), or null.
 */
function wholeSshFields(url: string): SshFields | null {
	const f = parseSshUrl(url);
	if (!f || Object.keys(validateSsh(f)).length > 0) return null;
	return /^ssh:\/\/([^:@/?#]*@)?[^@/?#]*\/?$/i.test(url.trim()) ? f : null;
}

/**
 * True when the tile dialog's SSH fields (a host and port at home, a host and port away, one user) hold a tile's
 * addresses in full, so that saving the fields loses nothing.
 */
export function sshFieldsHold(url: string | undefined, awayUrl: string | undefined): boolean {
	const home = wholeSshFields(url ?? '');
	return home !== null && sshAwayFieldsHold(awayUrl, home.user);
}

/** The same for the away address alone, on an SSH tile that signs in as `user`. */
export function sshAwayFieldsHold(awayUrl: string | undefined, user: string): boolean {
	if (!awayUrl || awayUrl.trim() === '') return true;
	return wholeSshFields(awayUrl)?.user === user.trim();
}

/**
 * Opens an ssh:// URL in place, without a new tab: the current window
 * navigates to it and the browser hands it to the OS's SSH app, so the
 * dashboard stays loaded (checked in Chromium). A hidden iframe does not
 * work: Chromium blocks subframe URLs carrying a user@ and the CSP's
 * frame-src allows only http(s).
 */
export function openSshInPlace(url: string): boolean {
	// Only an allow-listed ssh:// address ever reaches location.
	if (!isSshUrl(url) || !isValidUrl(url)) return false;
	window.location.href = url.trim();
	return true;
}
