/**
 * Task 195: the pictures HOPS removed because it couldn't copy them in (Settings › Database › Removed
 * pictures). When old data arrives (the first start after an update or a restore, or an import), HOPS
 * tries once to copy each icon or background picture at a web address on another site into HOPS; those
 * it couldn't copy were removed. This module words the list and builds its downloads (a text file and a
 * CSV). Every time in a file is the server's own UTC moment, marked with a Z (tenet 13); on screen the
 * page shows it through the shared formatter.
 */
import type { RemovedPicture, RemovedRecord } from '$lib/utils/api';
import { iconPlace, backgroundPlace, pictureBackgroundPlace, type UsagePlace } from '$lib/usage/places';
import { formatCount } from '$lib/utils/formatCount';
import { named } from '$lib/utils/untitled';
import { downloadName } from '$lib/utils/download';
import { UPLOADS_PLACE, BACKGROUND_UPLOADS_PLACE } from '$lib/icons/iconManage';

/** The page, for links and words. */
export const REMOVED_PICTURES_PLACE = 'Settings › Database › Removed pictures';
export const REMOVED_PICTURES_HREF = '/settings/database/removed-pictures';

/** What brought a pass, as its heading begins: "When HOPS was updated", "When "x.json" was imported". */
export function eventWords(rec: Pick<RemovedRecord, 'event' | 'file'>): string {
	switch (rec.event) {
		case 'restore':
			return 'When a backup was restored';
		case 'import':
			return rec.file ? `When "${rec.file}" was imported` : 'When a file was imported';
		case 'check':
			return 'With Remove them in Check database';
		default:
			return 'When HOPS was updated';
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

/** What a removed picture shows now. */
export function nowShows(row: RemovedPicture): string {
	return row.picture === 'background' ? "It shows what's behind it now." : "It shows HOPS's plain icon now.";
}

/** Where a removed picture was used, as THE places list shows places (Locate where the place is still there). */
export function placesOf(row: RemovedPicture): UsagePlace[] {
	const out: UsagePlace[] = [];
	(row.iconUses ?? []).forEach((u, i) => {
		const kind = u.kind as string;
		if (kind === 'discovery-result') {
			// A Discovery scan's result: its scan id travels in dashboardId; Locate opens that scan's results.
			out.push({
				key: `discovery-result:${u.id ?? i}`,
				kind: 'discovery-result',
				name: named(u.name),
				path: "Its icon in a Discovery scan's results (Edit… on that row)",
				...(u.dashboardId ? { settingsHref: `/settings/discovery/${encodeURIComponent(u.dashboardId)}` } : {})
			});
		} else if (kind === 'icon-library') {
			out.push({ key: `icon-library:${u.id ?? i}`, kind: 'icon-library', name: named(u.name), path: 'One of Your icons (removed from Settings › Icons)' });
		} else {
			out.push(iconPlace(u, i));
		}
	});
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
	(row.backgroundUses ?? []).forEach((u, i) => {
		const kind = u.kind as string;
		if (kind === 'background-list') {
			out.push({ key: `background-list:${u.id ?? i}`, kind: 'background-list', name: named(u.name), path: 'One of Your backgrounds (removed from Settings › Backgrounds)' });
		} else {
			out.push(backgroundPlace(u, i));
		}
	});
	return out;
}

/** One place in words, for the downloads: its name, then what and where it is. */
export function whereText(p: UsagePlace): string {
	return `"${p.name}" (${p.path})`;
}

/** The kind of picture, in words. */
const pictureWord = (row: RemovedPicture) => (row.picture === 'background' ? 'Background' : 'Icon');

/** The text file: one block per pass, newest first, each picture with why and where. */
export function removedText(records: readonly RemovedRecord[], fetchedAt: string): string {
	const lines = [`HOPS: pictures removed because HOPS couldn't copy them in. Fetched at ${fetchedAt} (UTC).`, ''];
	if (records.length === 0) lines.push('No removed pictures.', '');
	for (const rec of records) {
		if (rec.damaged) {
			lines.push(`${eventWords(rec)}, ${rec.at} (UTC)`, DAMAGED_LIST, '');
			continue;
		}
		lines.push(`${eventWords(rec)}, ${rec.at} (UTC)`, summaryLine(rec), ...(rec.notes ?? []), '');
		rec.rows.forEach((row, i) => {
			lines.push(`${i + 1}. ${pictureWord(row)}: ${row.address}`);
			lines.push(`   Why: ${row.why ?? ''}`);
			const places = placesOf(row);
			lines.push(`   Where it was used: ${places.length ? places.map(whereText).join('; ') : 'nowhere'}`);
			lines.push(`   ${nowShows(row)}`);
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

/** The CSV: one row per picture, with when (UTC, Z) and what brought the pass. */
export function removedCsv(records: readonly RemovedRecord[]): string {
	const rows = [['When (UTC)', 'What happened', 'Picture', 'Address', 'Why', 'Where it was used'].map(csvField).join(',')];
	for (const rec of records) {
		if (rec.damaged) {
			rows.push([rec.at, eventWords(rec), '', '', DAMAGED_LIST, ''].map(csvField).join(','));
			continue;
		}
		for (const row of rec.rows) {
			rows.push(
				[rec.at, eventWords(rec), pictureWord(row), row.address, row.why ?? '', placesOf(row).map(whereText).join('; ')].map(csvField).join(',')
			);
		}
	}
	return rows.join('\r\n') + '\r\n';
}

/** The downloads' names: hops-removed-pictures-<date>.txt / .csv (THE download name rule). */
export function removedFileName(ext: 'txt' | 'csv', now: Date = new Date()): string {
	return downloadName('removed pictures', ext, { now });
}
