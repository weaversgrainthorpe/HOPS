// The one list's answers as the server sends them (generated wire types, rework 3.4), for the component tests
// that draw PictureList (Settings › Icons, › Backgrounds, the icon and background pickers). Made-up names only.
import type { ListCategory, PictureList, PictureRow, PictureUsage, UsePlace } from '$lib/generated/wire';

/** One row: one of yours (an upload in Uploads) unless told otherwise. */
export function pictureRow(ref: string, name: string, extra: Partial<PictureRow> = {}): PictureRow {
	const yours = ref.startsWith('yours:');
	return {
		entry: { ref, name, address: yours ? `/pictures/${ref.slice(6)}.png` : undefined },
		name,
		builtIn: !yours,
		source: yours ? 'yours' : 'mdi',
		addedBy: yours ? 'upload' : undefined,
		category: yours ? 'uploads' : 'other',
		categoryName: yours ? 'Uploads' : 'Other',
		uses: 0,
		...extra
	};
}

/** A category of the list (built-in unless its ref is yours:<id>). */
export function listCategory(ref: string, name: string, count = 0): ListCategory {
	return { ref, name, builtIn: !ref.startsWith('yours:'), icon: { ref: '' }, count };
}

/** One page of the list holding exactly `rows` (total and all as given, else the rows' count). */
export function pictureList(rows: PictureRow[], extra: Partial<PictureList> = {}): PictureList {
	return {
		rows,
		total: rows.length,
		all: rows.length,
		page: 1,
		size: 50,
		sources: [
			{ key: '', label: 'Both', count: rows.length },
			{ key: 'yours', label: 'Yours', count: rows.filter((r) => !r.builtIn).length }
		],
		categories: [listCategory('uploads', 'Uploads')],
		setOnly: 0,
		overlap: 0,
		...extra
	};
}

/** Where each is used: `uses` maps a ref to its places (a ref not given is used nowhere). */
export function pictureUsage(uses: Record<string, UsePlace[]> = {}): PictureUsage {
	return { fetchedAt: '2026-12-03T10:00:00Z', uses: Object.entries(uses).map(([ref, places]) => ({ ref, places })) };
}

/**
 * A fake server's narrowing of `rows` by what the toolbar asked (the real one is store.ListIcons, tested in Go):
 * Search is the name, the category's name or a built-in's key; Source is Both (''), 'yours', 'builtin' (All built-in) or a set;
 * Category is the row's category ref. Nothing here sorts, counts or pages.
 */
export function narrowRows(rows: PictureRow[], ask: { q?: string; source?: string; category?: string } = {}): PictureRow[] {
	const q = (ask.q ?? '').trim().toLowerCase();
	return rows.filter(
		(r) =>
			(!q || r.name.toLowerCase().includes(q) || r.categoryName.toLowerCase().includes(q) || (r.builtIn && r.entry.ref.toLowerCase().includes(q))) &&
			(!ask.source || (ask.source === 'yours' ? !r.builtIn : ask.source === 'builtin' ? r.builtIn : r.source === ask.source)) &&
			(!ask.category || r.category === ask.category)
	);
}
