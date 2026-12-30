/**
 * The latest HOPS on GitHub, as this HOPS last heard it: About HOPS's version line and the dot on
 * the ⓘ button (a signed-in admin only). HOPS asks GitHub only when an admin presses Check now
 * (on demand only, backend internal/updatecheck); every other call here only reads what HOPS last
 * found, from its memory.
 *
 * Every outcome is its own state and is said: HOPS not answering is not "no newer version", and a
 * failed check never shows an older answer as fresh (the server marks it stale).
 */
import { writable } from 'svelte/store';
import { getLatestVersion, checkLatestVersionNow, type LatestVersion } from '#lib/utils/api.ts';
import { NO_REASON } from '#lib/utils/errors.ts';
import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
import { formatDate, formatTimeOrDateTime, type DateStyle, hopsNow } from '#lib/utils/dateTime.ts';

export type LatestView =
	| { kind: 'loading' }
	/** HOPS itself didn't answer (or its answer couldn't be read). */
	| { kind: 'unreachable'; message: string }
	| { kind: 'answer'; answer: LatestVersion };

export const latestVersion = writable<LatestView>({ kind: 'loading' });

/** While the server says "checking", ask again this often, at most this many times (its check gives up after 10 s). */
export const POLL_MS = 2000;
export const MAX_POLLS = 10;
export const STILL_CHECKING = "HOPS is still waiting for GitHub's answer. Open About HOPS again in a minute.";

let generation = 0;

const messageOf = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** Ask the server; while it is checking GitHub, ask again until it has the answer. */
export async function refreshLatestVersion(): Promise<void> {
	const gen = ++generation;
	for (let i = 0; ; i++) {
		let answer: LatestVersion;
		try {
			answer = await getLatestVersion();
		} catch (e) {
			if (gen === generation) latestVersion.set({ kind: 'unreachable', message: messageOf(e) });
			return;
		}
		if (gen !== generation) return;
		if (answer.state === 'checking' && i >= MAX_POLLS) {
			latestVersion.set({ kind: 'unreachable', message: STILL_CHECKING });
			return;
		}
		latestVersion.set({ kind: 'answer', answer });
		if (answer.state !== 'checking') return;
		await new Promise((r) => setTimeout(r, POLL_MS));
		if (gen !== generation) return;
	}
}

/** An admin's Check now. Returns the refusal's words (e.g. "try again in 40 seconds"), or null. */
export async function checkLatestNow(): Promise<string | null> {
	const gen = ++generation;
	try {
		const answer = await checkLatestVersionNow();
		if (gen === generation) {
			latestVersion.set({ kind: 'answer', answer });
			if (answer.state === 'checking') void refreshLatestVersion();
		}
		return null;
	} catch (e) {
		return messageOf(e);
	}
}

/** Signed out: forget the answer, so the next admin's page asks afresh. */
export function forgetLatestVersion(): void {
	generation++;
	latestVersion.set({ kind: 'loading' });
}

/** The dot on ⓘ: a signed-in admin only, and only when GitHub has a newer full release. */
export function showsNewerDot(view: LatestView, admin: boolean): boolean {
	return admin && view.kind === 'answer' && view.answer.state === 'newer';
}

// Defined beside the report wording that is built on it (utils/reportWhere.ts, which imports nothing, so the error
// words can use it without an import cycle).
export { ABOUT_LABEL } from '#lib/utils/reportWhere.ts';
export const ABOUT_LABEL_NEWER = 'About HOPS — a newer version is available';

/**
 * The time today ("10:42"), the date and time another day ("12 Nov 2026, 10:42"; always with
 * `dated`): the one date module, in the HOPS time zone, "today" by HOPS's clock.
 */
export function whenChecked(iso: string | undefined, now: Date = new Date(hopsNow()), dated = false, style?: DateStyle): string {
	if (!iso) return '';
	return dated ? formatDate(iso, 'dateTime', style) : formatTimeOrDateTime(iso, now, style);
}

/** About HOPS's version line, in parts the dialog draws (one source for its words). */
export interface LatestLine {
	tone: 'normal' | 'error';
	text: string;
	/** The newer version number, drawn bold after `text`. */
	version?: string;
	link?: { href: string; label: string; newTab: boolean };
	/** After the link: "Checked 10:42". */
	note?: string;
	/** A failed check's older answer, marked as old. */
	lastKnown?: string;
	/** The answer couldn't be saved (drawn in the error look under the line). */
	notKept?: string;
}

export const NEVER_CHECKED =
	"HOPS doesn't check by itself. Check now asks GitHub for the latest version; it sends nothing about you, and GitHub sees this server's IP address.";

/** The shared ending (wording round W10): HOPS couldn't write the answer, so another click may fail the same way. */
export const NOT_KEPT =
	`HOPS couldn't save this answer, so after a restart About HOPS won't show it. To save it: click Check now again; ${IF_IT_KEEPS_HAPPENING}.`;
const ASK_AGAIN = 'To ask GitHub again: click Check now.';
export const UNREAD = `Couldn't read what HOPS's last check for a newer version found. ${ASK_AGAIN}`;

export function latestLine(view: LatestView, now: Date = new Date(hopsNow()), style?: DateStyle): LatestLine {
	const line = answerLine(view, now, style);
	return view.kind === 'answer' && view.answer.notKept && view.answer.state !== 'checking' ? { ...line, notKept: NOT_KEPT } : line;
}

function answerLine(view: LatestView, now: Date, style?: DateStyle): LatestLine {
	if (view.kind === 'loading') return { tone: 'normal', text: 'Loading what HOPS last found…' };
	if (view.kind === 'unreachable') return { tone: 'error', text: `Couldn't ask HOPS about newer versions: ${view.message}` };
	const a = view.answer;
	const checked = whenChecked(a.checkedAt, now, false, style);
	switch (a.state) {
		case 'newer':
			return {
				tone: 'normal',
				text: 'A newer HOPS is available: ',
				version: a.latest,
				...(a.url ? { link: { href: a.url, label: "What's new and how to upgrade →", newTab: true } } : {}),
				note: checked ? `Checked ${checked}` : undefined
			};
		case 'current':
			return { tone: 'normal', text: checked ? `You have the latest HOPS (checked ${checked}).` : 'You have the latest HOPS.' };
		case 'ahead': {
			// A dev build counts as the release it is built from (3.2.0-dev.57.abc is 3.2.0).
			const mine = (a.current ?? '').replace(/-dev.*$/, '');
			return {
				tone: 'normal',
				text: `When HOPS last checked${checked ? ` (${checked})` : ''}, the latest release on GitHub was ${a.latest}. You're running HOPS ${mine}. ${ASK_AGAIN}`
			};
		}
		case 'never':
			return { tone: 'normal', text: NEVER_CHECKED };
		case 'checking':
			return { tone: 'normal', text: 'Checking GitHub…' };
		case 'failed': {
			if (a.unread) return { tone: 'error', text: UNREAD };
			const err = (a.error || NO_REASON).replace(/\.$/, '');
			const failed = whenChecked(a.failedAt, now, false, style);
			return {
				tone: 'error',
				text: `Couldn't check GitHub for a newer HOPS: ${err}.${failed ? ` Tried ${failed}.` : ''}`,
				...(a.stale && a.latest ? { lastKnown: `Last known: ${a.latest}, checked ${whenChecked(a.checkedAt, now, true, style)} (old)` } : {})
			};
		}
	}
}
