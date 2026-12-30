// Settings › HOPS helpers: the computers paired with this HOPS, how each one
// is doing, and the lines that put the HOPS helper on a computer, update it,
// or take it off.
//
// The lines fetch an install script from HOPS (GET /api/helpers/install.sh
// or install.ps1, backend/internal/api/helper_install.go), which downloads
// the helper bundled in HOPS and runs its install. Every value put into a
// line (the address, the code, the folder) is quoted for its shell, so no
// character in a folder name or an address can change what the line does.

import { agoText, isKnownTime, UNKNOWN_TIME } from '#lib/utils/dateTime.ts';
import { named } from '#lib/utils/untitled.ts';

/** The link protocol this HOPS speaks; a helper's hello names its own. */
export const LINK_VERSION = 1;

export type Platform = 'linux' | 'windows' | 'macos';

/** The platforms there are lines for, in the order the chooser lists them. */
export const PLATFORMS: readonly Platform[] = ['linux', 'windows', 'macos'];

export const PLATFORM_LABEL: Record<Platform, string> = { linux: 'Linux', windows: 'Windows', macos: 'macOS' };

/** One computer, as GET /api/helpers lists it. */
export interface Computer {
	id: string;
	name: string;
	account: string;
	os: string;
	arch: string;
	version: string;
	/** The link protocol its last hello named; 0 before its first hello. */
	link: number;
	lastSeen: string | null;
	/** lastSeen is a later time HOPS couldn't save (kept only until HOPS restarts). */
	lastSeenUnsaved?: boolean;
	/** When it said its facts (its system, account and helper version): its last hello, else when it was added. */
	factsAt: string | null;
	/** HOPS shortened the name it sent (too long, or bytes it couldn't read) to keep it. */
	nameShortened: boolean;
	/** Which facts HOPS shortened to keep them. */
	factsShortened: { os: boolean; arch: boolean; version: boolean; account: boolean };
	createdAt: string;
	/** When a pairing code was last used for it: when it was added, and again when it pairs again under the same id. */
	pairedAt: string;
	/** When its helper told HOPS it was being uninstalled; null: it hasn't, or it has connected since. */
	uninstalledAt?: string | null;
	online: boolean;
}

/** GET /api/helpers/install-info. */
export interface InstallInfo {
	hopsVersion: string;
	helperAddress: string;
	downloads: { available: boolean; problem?: string; version?: string; files: Array<{ os: string; arch: string; file: string; size: number; sha256: string }> };
	updateKey: string;
	updateKeyExpiresAt: string;
}

export interface ActionItem {
	name: string;
	file: string;
}
export interface IgnoredFile {
	file: string;
	reason: string;
}
/** A computer's scripts folder as it sent it: its scripts, the files it ignored, and folderError when it couldn't read it. */
export interface ActionsListing {
	folder: string;
	actions: ActionItem[];
	ignored: IgnoredFile[];
	folderError?: string;
}
/**
 * GET /api/helpers/{id}/actions, asked live and never stored: the listing it sent with when HOPS got it, or only
 * why there is none (it couldn't be reached), never both.
 */
export type ActionsView =
	| { listing: ActionsListing; at: string; problem?: undefined }
	| { listing: null; at: null; problem: string };

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const str = (v: unknown): string => (typeof v === 'string' ? v : '');
const strOrNull = (v: unknown): string | null => (typeof v === 'string' && v ? v : null);

function shortenedOf(v: unknown): Computer['factsShortened'] {
	const f = isRecord(v) ? v : {};
	return { os: f.os === true, arch: f.arch === true, version: f.version === true, account: f.account === true };
}

/**
 * The computers from GET /api/helpers. Anything that isn't a list is an error (never an empty
 * list). A row HOPS sends in a shape this page doesn't know is kept, but never shown as online:
 * only `online: true` is online.
 */
export function parseComputers(v: unknown): Computer[] {
	if (!Array.isArray(v)) throw new Error("HOPS's answer isn't a list of computers");
	return v.filter(isRecord).map((r) => ({
		id: str(r.id),
		name: named(str(r.name)),
		account: str(r.account),
		os: str(r.os),
		arch: str(r.arch),
		version: str(r.version),
		link: typeof r.link === 'number' ? r.link : 0,
		lastSeen: strOrNull(r.lastSeen),
		lastSeenUnsaved: r.lastSeenUnsaved === true,
		factsAt: strOrNull(r.factsAt),
		nameShortened: r.nameShortened === true,
		factsShortened: shortenedOf(r.factsShortened),
		createdAt: str(r.createdAt),
		pairedAt: str(r.pairedAt) || str(r.createdAt),
		uninstalledAt: strOrNull(r.uninstalledAt),
		online: r.online === true
	}));
}

/** When its facts were said: "as of its last hello, <time>" (before any hello, as it said when it was added). */
export function factsWhen(c: Pick<Computer, 'factsAt' | 'link'>, when: (iso: string) => string): string {
	if (!c.factsAt) return '';
	return c.link !== 0 ? `as of its last hello, ${when(c.factsAt)}` : `as of when it was added, ${when(c.factsAt)}`;
}

/** What HOPS shortened of what a computer sent, in plain words (none: none). */
export function shortenedNotes(c: Pick<Computer, 'nameShortened' | 'factsShortened'>): string[] {
	const out: string[] = [];
	if (c.nameShortened) out.push('The name it sent was too long or partly unreadable, so HOPS shortened it. To change it, type another name over it above, then click Save.');
	const f = c.factsShortened;
	const what = [f.os || f.arch ? 'system' : '', f.account ? 'account' : '', f.version ? 'helper version' : ''].filter(Boolean);
	if (what.length) {
		const list = what.length === 1 ? what[0] : `${what.slice(0, -1).join(', ')} and ${what[what.length - 1]}`;
		out.push(`What it said about its ${list} was too long or partly unreadable, so HOPS shortened it to keep it. Its scripts aren't affected.`);
	}
	return out;
}

/** The status pill's hover words: when it was last seen, and if HOPS couldn't save that time, says so (Task 162, L9). */
export function lastSeenTitle(c: Pick<Computer, 'lastSeen' | 'lastSeenUnsaved'>, when: (iso: string) => string): string | undefined {
	if (!c.lastSeen) return undefined;
	const base = `Last seen ${when(c.lastSeen)}`;
	return c.lastSeenUnsaved ? `${base} (HOPS couldn't save this time, so it is forgotten if HOPS restarts)` : base;
}

export function parseInstallInfo(v: unknown): InstallInfo {
	if (!isRecord(v) || !isRecord(v.downloads) || typeof v.updateKey !== 'string') {
		throw new Error("HOPS's answer about the HOPS helper downloads isn't readable");
	}
	const d = v.downloads;
	return {
		hopsVersion: str(v.hopsVersion),
		helperAddress: str(v.helperAddress),
		downloads: {
			available: d.available === true,
			problem: str(d.problem) || undefined,
			version: str(d.version) || undefined,
			files: Array.isArray(d.files) ? (d.files as InstallInfo['downloads']['files']) : []
		},
		updateKey: v.updateKey,
		updateKeyExpiresAt: str(v.updateKeyExpiresAt)
	};
}

export type ComputerState = 'online' | 'offline' | 'uninstalled' | 'outdated' | 'removed';

/** Its helper speaks another link protocol, or is another version than HOPS. */
export function needsUpdate(c: Computer, hopsVersion: string): boolean {
	return linkMismatch(c) || (!!c.version && !!hopsVersion && c.version !== hopsVersion);
}

function linkMismatch(c: Computer): boolean {
	return c.link !== 0 && c.link !== LINK_VERSION;
}

/** removed (this page removed it), uninstalled (its helper said so, and isn't linked), offline (not linked now), outdated (linked, but needs an update), online. */
export function computerState(c: Computer, hopsVersion: string, removed = false): ComputerState {
	if (removed) return 'removed';
	if (c.online !== true) return c.uninstalledAt ? 'uninstalled' : 'offline';
	return needsUpdate(c, hopsVersion) ? 'outdated' : 'online';
}

/** "just now", "5 minutes ago", "3 hours ago", "2 days ago": the one relative-time helper (agoText). */
export function ago(iso: string, now: number): string {
	return isKnownTime(iso) ? agoText(now - Date.parse(iso)) : `at ${UNKNOWN_TIME}`;
}

/** The words for a computer's state. */
export function stateText(c: Computer, state: ComputerState, hopsVersion: string, now: number): string {
	switch (state) {
		case 'removed':
			// Only a computer no tile uses can be removed, so there is nothing to say about tiles.
			return c.uninstalledAt && c.online !== true
				? 'Removed from HOPS. Its HOPS helper was already uninstalled, so there is nothing else to do.'
				: 'Removed from HOPS: its helper can no longer reach HOPS.';
		case 'uninstalled':
			return 'Helper uninstalled';
		case 'offline':
			return c.lastSeen ? `Offline · last seen ${ago(c.lastSeen, now)}` : 'Offline · not seen yet';
		case 'outdated':
			return linkMismatch(c)
				? 'Online, but its helper is too old (or too new) for this HOPS, so it gets no runs: update it.'
				: `Online · its helper is ${c.version}, HOPS is ${hopsVersion}: update it.`;
		default:
			return 'Online';
	}
}

/** The short words in a computer's state pill (the long ones, for an update or a removal, show under the computer). */
export function pillText(c: Computer, state: ComputerState, now: number): string {
	switch (state) {
		case 'removed':
			return 'Removed';
		case 'uninstalled':
			return 'Helper uninstalled';
		case 'offline':
			return c.lastSeen ? `Offline · last seen ${ago(c.lastSeen, now)}` : 'Offline · not seen yet';
		case 'outdated':
			return 'Online · update needed';
		default:
			return 'Online';
	}
}

/** How long a computer that has just been added has to connect before HOPS says it hasn't. */
export const FIRST_CONNECT_MS = 2 * 60_000;

/**
 * Its helper has been in touch since the computer was added (or paired again): it is linked now, or has said hello
 * since. When it was last seen isn't used: HOPS closes the old link of a computer that pairs again, which counts as seen.
 */
export function hasConnected(c: Computer): boolean {
	return c.online || (c.link !== 0 && c.factsAt !== null && Date.parse(c.factsAt) >= Date.parse(c.pairedAt));
}

/**
 * The banner on a computer that was added but whose helper has never connected ('' when it has, or is still within
 * its first minutes): an install cut off part way looks just like a computer that is switched off otherwise.
 */
export function neverConnectedNote(c: Computer, now: number): string {
	if (c.online || c.uninstalledAt || c.lastSeen || c.link !== 0) return '';
	const paired = Date.parse(c.pairedAt);
	if (!Number.isNaN(paired) && now - paired < FIRST_CONNECT_MS) return '';
	return `"${c.name}" was added, but its HOPS helper has never connected, so no script can run on it. The install probably didn't finish there. On that computer, look at what the install said, and at its security software's notifications, which can stop an install. Then use Add a computer to get a new command and run it there.`;
}

/** The banner on a computer whose helper needs an update ('' when it doesn't). */
export function updateNote(c: Computer, hopsVersion: string): string {
	if (computerState(c, hopsVersion) === 'uninstalled' || !needsUpdate(c, hopsVersion)) return '';
	const what = c.online === true ? 'Update it.' : "Update it when it's back online.";
	return linkMismatch(c)
		? `Its helper is too old (or too new) for this HOPS, so it gets no runs. ${what}`
		: `Its helper is ${c.version} and HOPS is ${hopsVersion}. ${what}`;
}

/** What to do about a computer whose helper was uninstalled (Settings › HOPS helpers shows it in place of its scripts). */
export function uninstalledText(c: Computer, when: (iso: string) => string): string {
	return `The HOPS helper was uninstalled from "${c.name}" on ${when(c.uninstalledAt ?? '')}, so HOPS can't run its scripts. To take it off this list, click Manage › Remove from HOPS. To use it again, click Add a computer below.`;
}

export function systemText(c: Computer): string {
	const os = c.os === 'linux' ? 'Linux' : c.os === 'windows' ? 'Windows' : c.os === 'darwin' ? 'macOS' : c.os;
	return [os, c.arch].filter(Boolean).join(' · ') || 'not known yet';
}

/** Which platform a computer's lines are for ("" if HOPS doesn't know yet). */
export function platformOf(c: Computer): Platform | '' {
	if (c.os === 'darwin') return 'macos';
	return c.os === 'linux' || c.os === 'windows' ? c.os : '';
}

/**
 * This browser's system, so its line comes first: Windows, Linux, macOS, or another (a phone, a
 * tablet, a Chromebook), for which Linux comes first. An iPad says it is a Mac, but has a touch
 * screen; no Mac has one.
 */
export function detectPlatform(
	nav: { userAgent?: string; platform?: string; userAgentData?: { platform?: string }; maxTouchPoints?: number } | undefined
): Platform | 'other' {
	if (!nav) return 'other';
	const s = `${nav.userAgentData?.platform ?? ''} ${nav.platform ?? ''} ${nav.userAgent ?? ''}`;
	if (/windows|win32|win64/i.test(s)) return 'windows';
	if (/android|iphone|ipad|ipod|cros/i.test(s)) return 'other';
	if (/mac/i.test(s)) return (nav.maxTouchPoints ?? 0) > 1 ? 'other' : 'macos';
	if (/linux|x11/i.test(s)) return 'linux';
	return 'other';
}

/** The platforms in the order their lines are shown: this browser's first. */
export function lineOrder(detected: Platform | 'other'): Platform[] {
	if (detected === 'windows') return ['windows', 'linux', 'macos'];
	if (detected === 'macos') return ['macos', 'linux', 'windows'];
	return ['linux', 'windows', 'macos'];
}

/** A value quoted for sh: inside single quotes nothing is special; a ' is closed, escaped, reopened. */
export function shQuote(s: string): string {
	return `'${s.replace(/'/g, `'\\''`)}'`;
}

/** A value quoted for PowerShell: inside single quotes only quotes matter, and PowerShell takes ‘ ’ ‚ ‛ as quotes too; each is doubled. */
export function psQuote(s: string): string {
	return `'${s.replace(/['\u2018\u2019\u201A\u201B]/g, '$&$&')}'`;
}

/** The address as lines use it: trimmed, without a trailing slash. */
export function cleanAddress(addr: string): string {
	return addr.trim().replace(/\/+$/, '');
}

function scriptLine(platform: Platform, addr: string, query: string, folder: string): string {
	const base = cleanAddress(addr);
	const f = folder.trim();
	if (platform === 'windows') {
		const url = `${base}/api/helpers/install.ps1?${query}`;
		return `& ([scriptblock]::Create((irm ${psQuote(url)})))${f ? ` -Folder ${psQuote(f)}` : ''}`;
	}
	const url = `${base}/api/helpers/install.sh?${query}`;
	const tail = f ? ` -s -- --folder ${shQuote(f)}` : '';
	// Every Mac has curl.
	if (platform === 'macos') return `curl -gsSL ${shQuote(url)} | sh${tail}`;
	// curl where it is, else wget (a minimal Debian has only wget). Refusals come back as a small script
	// that says why, so wget passes error bodies on too (--content-on-error), and -nv keeps its errors visible.
	const q = shQuote(url);
	return `if command -v curl >/dev/null; then curl -gsSL ${q}; else wget -nv --content-on-error -O- ${q}; fi | sh${tail}`;
}

/** The one-time line that installs the helper and pairs it (the folder is optional). */
export function installLine(platform: Platform, addr: string, code: string, folder = ''): string {
	return scriptLine(platform, addr, `code=${encodeURIComponent(code)}`, folder);
}

/** The update line: the install without a code, so the computer keeps its pairing and folder. */
export function updateLine(platform: Platform, addr: string, updateKey: string): string {
	return scriptLine(platform, addr, `update=${encodeURIComponent(updateKey)}`, '');
}

/**
 * The line that takes the helper off a computer (its HOPS actions folder is kept). On macOS the
 * program is in a folder only root may change (it was in /usr/local/bin before 3.2).
 */
export function uninstallLine(platform: Platform, addr = ''): string {
	switch (platform) {
		case 'windows': {
			// HOPS serves the script (like the install line), so this stays short. It is pasted into a PowerShell
			// opened as administrator, and says so in an ordinary one. It needs HOPS's saved
			// address: with none there is no line ('' - the page asks for the address instead of showing a broken line).
			// The try/catch turns PowerShell's red error (HOPS unreachable, a wrong address answering with a page,
			// too many fetches) into one plain sentence with the reason; the direct command is in the note under the line.
			// It adds no variable, so it is safe under Set-StrictMode.
			const base = cleanAddress(addr);
			if (!base) return '';
			return `try { & ([scriptblock]::Create((irm ${psQuote(`${base}/api/helpers/uninstall.ps1`)}))) } catch { "Couldn't get the uninstall from HOPS, so nothing was changed: $($_.Exception.Message)" }`;
		}
		case 'macos':
			return "sudo '/Library/Application Support/HOPS helper/hops-helper' uninstall";
		default:
			return 'sudo /usr/local/bin/hops-helper uninstall';
	}
}

/**
 * Where a command is pasted, and as whom, in whole sentences read before it (Task 5.B1b, U4). Installing, updating and
 * pointing at a new address all make the account that runs the command the one scripts run as.
 */
export function whereToRun(platform: Platform, uninstall = false): string {
	if (platform === 'windows') {
		return uninstall
			? `On that computer, open PowerShell as administrator ${WINDOWS_UNINSTALL_HOW}`
			: `On that computer, signed in to ${SCRIPTS_ACCOUNT}, open PowerShell as administrator (${OPEN_AS_ADMIN}), paste this command and press Enter. If Windows asks for a name and password instead of Yes, that account isn't an administrator: click No, and sign in to one that is.`;
	}
	const where = platform === 'macos' ? 'In Terminal on that Mac' : 'In a terminal on that computer';
	return `${where}${uninstall ? '' : `, signed in as ${SCRIPTS_ACCOUNT}`}, paste this command and press Enter (it asks for your password).`;
}

const SCRIPTS_ACCOUNT = 'the account the scripts should run as';

/** How to open PowerShell as administrator (Windows 10 and 11). */
export const OPEN_AS_ADMIN = 'click Start, type powershell, click Run as administrator on the right, then click Yes';

/** The rest of "open PowerShell as administrator…" for the Windows uninstall line. */
const WINDOWS_UNINSTALL_HOW = `(${OPEN_AS_ADMIN}, or enter an administrator's name and password if it asks), paste this command and press Enter. It fetches the uninstall from HOPS, runs it and says what happened.`;

/** HOPS saved an address with the command, because the command needs one: who saved what, and how to change it. */
export function savedAddressText(address: string): string {
	return `HOPS saved ${address} as the address computers use for it, because the command needs one. To use another, change it below.`;
}

/** The Update panel's first words: what the command does, or, for a helper that is this HOPS's version, that nothing is owed. */
export function updateLead(c: Computer, hopsVersion: string): string {
	const keeps = 'It keeps its pairing and folder.';
	if (c.version && c.version === hopsVersion && !needsUpdate(c, hopsVersion)) {
		return `The HOPS helper on ${c.name} is up to date: it is ${c.version}, the same as this HOPS, so there is nothing to do. This command installs it again, if you ever need to. ${keeps}`;
	}
	return `Update the HOPS helper on ${c.name} to this HOPS's version. ${keeps}`;
}

/** Under the Windows uninstall line: what to do when that computer can't reach HOPS to fetch the uninstall. */
export const WINDOWS_UNINSTALL_OFFLINE =
	"If that computer can't reach HOPS, the command says so. You can still uninstall directly: open PowerShell as administrator there (click Start, type powershell, click Run as administrator on the right, then click Yes) and run: & 'C:\\Program Files\\HOPS helper\\hops-helper.exe' uninstall";

/**
 * How to take the helper off a computer HOPS no longer lists, as ONE sentence that starts with
 * `lead` (e.g. "To take the HOPS helper off that computer (its HOPS actions folder is kept)") and
 * ends before the uninstall line; on Windows, what the line does follows.
 */
export function takeOffText(platform: Platform, lead: string): string {
	if (platform === 'windows') return `${lead}, open PowerShell as administrator on it ${WINDOWS_UNINSTALL_HOW}`;
	if (platform === 'macos') return `${lead}, paste this in Terminal on that Mac (it asks for your password):`;
	return `${lead}, paste this in a terminal on that computer (it asks for your password):`;
}

/** The line's time is up. */
export function expired(expiresAt: string, now: number): boolean {
	const t = Date.parse(expiresAt);
	return Number.isNaN(t) || now >= t;
}

