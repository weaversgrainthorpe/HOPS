/**
 * Task 195: the pictures HOPS couldn't keep, and so removed (Settings › Database › Removed pictures).
 * When old data arrives (the first start after an update or a restore, or an import), HOPS tries once to
 * copy each icon or background picture at a web address on another site into HOPS; those it couldn't copy
 * were removed, and so were pictures of the admin's own whose file was missing or couldn't be used. This module words the list and builds its downloads (a text file and a
 * CSV). Every time in a file is written as the downloaded log writes it (isoStamp): in the HOPS time zone,
 * with that zone's offset (tenet 13).
 */
import type { RemovedPicture, RemovedRecord } from '#lib/utils/api.ts';
import { iconPlace, pictureBackgroundPlace, type UsagePlace } from '#lib/usage/places.ts';
import { formatCount } from '#lib/utils/formatCount.ts';
import { downloadName } from '#lib/utils/download.ts';
import { isKnownTime, isoStamp } from '#lib/utils/dateTime.ts';
import { UPLOADS_PLACE, BACKGROUND_UPLOADS_PLACE } from '#lib/icons/iconManage.ts';

/** The page, for links and words. */
export const REMOVED_PICTURES_HREF = '/settings/database/removed-pictures';

/**
 * What brought a pass, as its heading begins: "When HOPS was updated", "When "x.json" was imported". A pass whose
 * event this page doesn't know (the database takes only these three, so only a database changed outside HOPS has one)
 * says so in the same shape, rather than giving a reason that may be wrong (its time is still shown); the words read
 * before its time in the heading and before "HOPS removed these pictures" in the Delete button's question (W11, w312b).
 */
export function eventWords(rec: Pick<RemovedRecord, 'event' | 'file'>): string {
	switch (rec.event) {
		case 'upgrade':
			return 'When HOPS was updated';
		case 'restore':
			return 'When a backup was restored';
		case 'import':
			return rec.file ? `When "${rec.file}" was imported` : 'When a file was imported';
		default:
			return "When HOPS did something this list doesn't name";
	}
}

const pictures = (n: number) => (n === 1 ? '1 picture' : `${formatCount(n)} pictures`);

/** One pass's line under its heading: what it copied in (and where it went) and what it removed. */
export function summaryLine(rec: RemovedRecord): string {
	const parts: string[] = [];
	const copied = rec.copiedIcons + rec.copiedBackgrounds;
	if (copied > 0) {
		const where = [rec.copiedIcons > 0 ? UPLOADS_PLACE : '', rec.copiedBackgrounds > 0 ? BACKGROUND_UPLOADS_PLACE : ''].filter(Boolean);
		parts.push(`Copied ${pictures(copied)} into HOPS, to ${where.join(' and ')}.`);
	}
	parts.push(rec.removed > 0 ? `Removed ${pictures(rec.removed)}.` : 'Nothing was removed.');
	if (rec.removed > rec.rows.length) {
		parts.push(`The first ${formatCount(rec.rows.length)} are listed here; HOPS lists at most that many for one pass.`);
	}
	return parts.join(' ');
}

/** A list whose stored rows HOPS can't read (review F8). */
export const DAMAGED_LIST = "This list is damaged, so HOPS can't show which pictures it holds. Delete it if you no longer need it.";

/**
 * What the removal left a picture's places with: a tile got HOPS's plain icon, and anything else (a folder, a tab, a
 * note, a category) was left with no icon. A place since deleted, or a 'tile' that may be a note, is said both ways.
 * Said of when it happened, never of today: the admin may have chosen another since, and the list can't know.
 */
export function afterRemoval(row: RemovedPicture): string {
	if (row.picture === 'background') return "What's behind it showed instead; a slideshow went on with its other backgrounds.";
	const uses = row.uses ?? [];
	if (uses.length > 0 && uses.every((u) => u.now && u.now.kind !== 'tile')) return 'What used it was left with no icon.';
	return "Tiles that used it got HOPS's plain icon, and anything else that did was left with no icon.";
}

/** Where a removed picture was used, as THE places list shows places (Locate where the place is still there). */
export function placesOf(row: RemovedPicture): UsagePlace[] {
	const out: UsagePlace[] = [];
	const today = new Set<string>();
	(row.uses ?? []).forEach((u, i) => {
		// The new tables' lists (owner, 2026-12-10): a place still there is today's place, with Locate (and Edit… on a
		// tile or for a background) as the usage screens show it, once (a slideshow may have held the picture twice);
		// one since deleted is named as it was then.
		if (u.now) {
			const p = row.picture === 'background' ? pictureBackgroundPlace(u.now, i) : iconPlace(u.now, i);
			if (!today.has(p.key)) out.push({ ...p, key: `use:${p.key}` });
			today.add(p.key);
			return;
		}
		out.push({
			key: `use:${i}`,
			kind: 'record',
			name: u.place.charAt(0).toUpperCase() + u.place.slice(1),
			path: u.dashboard ? `On the dashboard "${u.dashboard}", named as it was then` : 'Named as it was then'
		});
	});
	return out;
}

/** One place in words, for the downloads: its name, then what and where it is. One since deleted ('record') is named by
 *  its place as it was then, which holds its own quotes. */
export function whereText(p: UsagePlace): string {
	return p.kind === 'record' ? `${p.name} (${p.path})` : `"${p.name}" (${p.path})`;
}

/** The kind of picture, in words. */
const pictureWord = (row: RemovedPicture) => (row.picture === 'background' ? 'Background' : 'Icon');

/** A moment in a file, as the downloaded log writes it; one that can't be read stays as HOPS sent it. */
const fileTime = (at: string) => (isKnownTime(at) ? isoStamp(at) : at);

/** The text file: one block per pass, newest first, each picture with why and where. */
export function removedText(records: readonly RemovedRecord[], fetchedAt: string): string {
	const lines = [`HOPS: pictures that couldn't be kept. Fetched at ${fileTime(fetchedAt)}.`, ''];
	if (records.length === 0) lines.push('No removed pictures.', '');
	for (const rec of records) {
		if (rec.damaged) {
			lines.push(`${eventWords(rec)}, ${fileTime(rec.at)}`, DAMAGED_LIST, '');
			continue;
		}
		lines.push(`${eventWords(rec)}, ${fileTime(rec.at)}`, summaryLine(rec), ...(rec.notes ?? []), '');
		rec.rows.forEach((row, i) => {
			lines.push(`${i + 1}. ${pictureWord(row)}: ${row.address}`);
			lines.push(`   Why: ${row.why ?? ''}`);
			const places = placesOf(row);
			lines.push(`   Where it was used: ${places.length ? places.map(whereText).join('; ') : 'nowhere'}`);
			lines.push(`   ${afterRemoval(row)}`);
		});
		lines.push('');
	}
	return lines.join('\n');
}

/** A CSV field: quoted when it holds a comma, quote or line break; a leading =, +, - or @ is kept as text. */
function csvField(v: string): string {
	const safe = /^[=+\-@\t\r]/.test(v) ? `'${v}` : v;
	return /[",\r\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
}

/** The CSV: one row per picture, with when (in the HOPS time zone) and what brought the pass. */
export function removedCsv(records: readonly RemovedRecord[]): string {
	const rows = [['When', 'What happened', 'Picture', 'Address', 'Why', 'Where it was used'].map(csvField).join(',')];
	for (const rec of records) {
		if (rec.damaged) {
			rows.push([fileTime(rec.at), eventWords(rec), '', '', DAMAGED_LIST, ''].map(csvField).join(','));
			continue;
		}
		for (const row of rec.rows) {
			rows.push(
				[fileTime(rec.at), eventWords(rec), pictureWord(row), row.address, row.why ?? '', placesOf(row).map(whereText).join('; ')].map(csvField).join(',')
			);
		}
	}
	return rows.join('\r\n') + '\r\n';
}

/** The downloads' names: hops-removed-pictures-<date>.txt / .csv (THE download name rule). */
export function removedFileName(ext: 'txt' | 'csv', now: Date = new Date()): string {
	return downloadName('removed pictures', ext, { now });
}
