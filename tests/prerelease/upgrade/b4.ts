// The upgrade proof's B4 judgment and the layout it is judged against, as pure code (no Playwright, no
// node: upgrade.spec.ts feeds it what the pages drew; frontend/src/lib/layout/upgradeB4.test.ts feeds it
// synthetic rectangles). B4: 3.2 draws every folder at its saved size where 3.1 drew it taller on a
// narrower screen (owner ruling 2026-11-15, Task 38).

import { folderMinCells, isWideNote, tabSpan } from '../../../frontend/src/lib/layout/geometry';

export type Rect = { x: number; y: number; w: number; h: number };

/** Boxes served at these sizes (3.1's 24-column cells), by node id: the below-one-item test. */
export type ServedSizes = Record<string, { w: number; h: number }>;
/** Tab-level placements served instead of the stored ones, by `path|tab name|index` (48-column cells): B3's. */
export type ServedPlaces = Record<string, { x: number; y: number; w: number; h: number }>;

/**
 * THE served layout: changes a config response (the index or one dashboard) in place into what the page is
 * served, in the form that build serves (never one rebuilt as the other). The route that serves the page and B4's
 * expected sizes (servedFolders) both go through this one function, so what B4 expects can never drift from what
 * was drawn (Task 38 review 3, N1).
 * - `sizes`: the listed boxes at these sizes, to either build: in 3.1.0's layout document (a tab's `root.children`,
 *   its 24-column cells) as they are; in the candidate's wire form (a tab's `items`, 48 columns) doubled;
 * - `places`: the listed tab-level items at these placements (48-column cells), by dashboard path, tab name and
 *   index: the candidate's restored pass only, so its wire form only. An item that keeps a box of its own (a folder,
 *   a wide note) is served the whole box; a tile, whose box is its Size's square, only its corner, and the box asked
 *   for must be that square (B3 pushes such an item down, never resizes it), or this throws.
 */
export function applyServed(json: unknown, sizes?: ServedSizes, places?: ServedPlaces): void {
	const walk = (o: any): void => {
		if (Array.isArray(o)) return o.forEach(walk);
		if (!o || typeof o !== 'object') return;
		if (sizes && Array.isArray(o.tabs)) {
			for (const t of o.tabs) {
				if (Array.isArray(t?.items)) {
					// The wire form: a tab's grid is 48 columns, so 3.1's 24-column sizes are doubled.
					for (const n of t.items) if (sizes[n?.id] && n.placement) n.placement = { ...n.placement, w: sizes[n.id].w * 2, h: sizes[n.id].h * 2 };
				} else if (Array.isArray(t?.root?.children)) {
					// 3.1.0's layout document: its own 24-column cells, as they are.
					if (t.root.columns !== 24) throw new Error(`applyServed: tab ${t.id} has ${t.root.columns} columns, not 3.1's 24`);
					for (const n of t.root.children) if (sizes[n?.id] && n.placement) n.placement = { ...n.placement, w: sizes[n.id].w, h: sizes[n.id].h };
				}
			}
		}
		if (places && typeof o.path === 'string' && Array.isArray(o.tabs)) {
			for (const t of o.tabs) {
				if (!Array.isArray(t?.items)) {
					if (t?.root) throw new Error(`applyServed: B3's places are served to the candidate's wire form only, not to tab ${t.id}'s layout document`);
					continue;
				}
				t.items.forEach((n: any, i: number) => {
					const p = places[`${o.path}|${t.name}|${i}`];
					if (!p || !n?.placement) return;
					if (n.kind === 'folder' || isWideNote(n)) {
						n.placement = { ...n.placement, x: p.x, y: p.y, w: p.w, h: p.h };
						return;
					}
					const own = tabSpan(n);
					if (own.w !== p.w || own.h !== p.h) throw new Error(`applyServed: ${o.path}|${t.name}|${i} (${n.id}) is a tile ${own.w}x${own.h}, but is to be served ${p.w}x${p.h}`);
					n.placement = { ...n.placement, x: p.x, y: p.y };
				});
			}
		}
		Object.values(o).forEach(walk);
	};
	walk(json);
}

/** A tab-level open folder as served: its box (cells), its items in order, and every name inside it. */
export interface ServedFolder {
	w: number;
	h: number;
	/** Its own items, in order. */
	kids: string[];
	/** The name of every item in it, at any depth, as a note says it ("Untitled" for none). */
	names: Record<string, string>;
	/** By own item: the ids inside it, at any depth (a folder's contents). */
	under: Record<string, string[]>;
	/** Served below its smallest open box (the product's storedBelowMin): only such a folder may draw no page bar. */
	belowMin: boolean;
}

/** As folderNotes.scaledNames says a name. */
const said = (name: unknown) => (typeof name === 'string' && name.trim() ? name : 'Untitled');

/** The tab-level open folders of these tabs (already through applyServed), by id, added to `out`. */
export function servedFolders(tabs: unknown, out: Map<string, ServedFolder>): void {
	for (const t of Array.isArray(tabs) ? tabs : []) for (const n of (t as any)?.items ?? []) {
		const p = n?.placement;
		if (n?.kind !== 'folder' || n.folder?.open !== true || !p || typeof p.w !== 'number' || typeof p.h !== 'number') continue;
		const m = folderMinCells(n);
		const f: ServedFolder = { w: p.w, h: p.h, kids: [], names: {}, under: {}, belowMin: p.w < m.w || p.h < m.h };
		const inside = (nodes: any[], into: string[]) => {
			for (const k of nodes ?? []) {
				if (!k || typeof k.id !== 'string') continue;
				f.names[k.id] = said(k.name);
				into.push(k.id);
				if (k.kind === 'folder') inside(k.folder?.items, into);
			}
		};
		for (const k of n.folder?.items ?? []) {
			if (!k || typeof k.id !== 'string') continue;
			f.kids.push(k.id);
			f.names[k.id] = said(k.name);
			f.under[k.id] = [];
			if (k.kind === 'folder') inside(k.folder?.items, f.under[k.id]);
		}
		out.set(n.id, f);
	}
}

/** An item of a tab-level folder's page as drawn, relative to its folder (px). */
export interface KidBox extends Rect {
	/** A folder open in place (it draws items of its own). */
	open?: boolean;
	/** It draws a page bar of its own. */
	paged?: boolean;
}

/** A tab-level item as drawn (canvas px); a folder also has what B4 proves about its inside. */
export interface B4Box extends Rect {
	/** The ids drawn on its page, in order. */
	kids?: string[];
	/** Its own page bar's box. */
	barBox?: Rect;
	/** From its top edge down to the top of its page's content: its title-bar strip's height. */
	head?: number;
	/** Each item on its page, relative to its top-left corner. */
	inside?: Record<string, KidBox>;
	/** Its notes' words: its strip's and its title-bar marker's. */
	notes?: string;
	/** Its title-bar notes marker as drawn (canvas px), when it has one. */
	marker?: Rect;
	/** Its name in its title bar (its h3) as drawn (canvas px). */
	name?: Rect;
}

/** The pixel comparisons the judgment asks for (the spec: the two captures; the unit test: synthetic ones). */
export interface Pixels {
	/**
	 * Is `region` of the baseline (canvas px) the same picture in the candidate, `up` px higher (0: in
	 * place)? Returns why not, or null.
	 */
	same(what: string, region: Rect, up: number, aa?: boolean): Promise<string | null> | string | null;
}

const near = (p: number, q: number) => Math.abs(p - q) < 0.5;
const px1 = (v: number) => v.toFixed(1);

/** What a folder's notes say: "first" (and N more) shown smaller; "first" (and N more) not shown. */
export function parseNotes(text: string): { smaller: { name: string; count: number } | null; hidden: { name: string; count: number } | null } {
	// The words of folderNotes (layout/barNoteTexts NOTE_TEXT.shownSmaller / notShown).
	const part = (verb: string) => {
		const m = new RegExp(`"([^"]*)"(?: and (\\d+) more)? ${verb}`).exec(text);
		return m ? { name: m[1], count: 1 + Number(m[2] ?? 0) } : null;
	};
	return { smaller: part("can't be shown at (?:its|their) full size"), hidden: part("(?:isn't|aren't) shown") };
}

export interface B4Verdict {
	/** Why this shot is not B4 (none: it is). */
	why: string[];
	/** The folders drawn at their saved size, shorter than 3.1 drew them. */
	shorter: { id: string; shrank: number }[];
}

/**
 * B4 for one shot: `a` is what 3.1 drew, `b` what the candidate drew (tab-level items by id), `saved` the
 * tab-level folders as the candidate was SERVED them. Every item must be one of:
 * - unchanged: the same box, the same picture;
 * - a folder drawn shorter than 3.1 drew it (same left and width) at exactly its saved height (its served
 *   rows at this screen's cell, ±1.5 px), with its inside proved (judgeInside);
 * and it must be exactly as much higher than 3.1 drew it as 3.1's own rule pushed it down: the most any
 * item above it in its columns shrank or moved up, transitively (±1 px; nothing above it: in place). A
 * moved item is the same picture, moved. Anything else is a reason in `why`.
 */
export async function judgeB4(a: Record<string, B4Box>, b: Record<string, B4Box>, saved: Map<string, ServedFolder>, px: Pixels): Promise<B4Verdict> {
	const why: string[] = [];
	const shorter: { id: string; shrank: number }[] = [];
	const ids = [...new Set([...Object.keys(a), ...Object.keys(b)])];
	for (const id of ids) if (!a[id] || !b[id]) why.push(`${id} drawn in one build only`);
	// 3.1 pushed top-down, and what was above an item in its columns stayed above it as drawn (screenGrowth's
	// no-new-overlap proof): walk 3.1's boxes top-down (never the candidate's, which are what is being judged).
	const both = ids.filter((id) => a[id] && b[id]).sort((p, q) => a[p].y - a[q].y || a[p].x - a[q].x);
	/** Each item walked: its 3.1 box, and how much it gives what is below it (its move up plus its shrink). */
	const done: { r: Rect; gave: number }[] = [];
	for (const id of both) {
		const ra = a[id], rb = b[id];
		const up = ra.y - rb.y, shrank = ra.h - rb.h;
		const above = done.filter((t) => t.r.x < ra.x + ra.w - 0.5 && ra.x < t.r.x + t.r.w - 0.5 && t.r.y + t.r.h <= ra.y + 0.5);
		const want = Math.max(0, ...above.map((t) => t.gave));
		done.push({ r: ra, gave: up + Math.max(0, shrank) });
		const change = `${px1(ra.x)},${px1(ra.y)} ${px1(ra.w)}x${px1(ra.h)} -> ${px1(rb.x)},${px1(rb.y)} ${px1(rb.w)}x${px1(rb.h)}`;
		if (!near(ra.x, rb.x) || !near(ra.w, rb.w)) { why.push(`${id} ${change}: neither a folder at its saved size nor moved up below one`); continue; }
		const moved = want >= 0.5;
		if (moved ? Math.abs(up - want) > 1 : !near(up, 0)) {
			why.push(`${id} ${change}: ${px1(up)} px higher than 3.1 drew it, but what is above it in its columns shrank or moved up by ${px1(want)} px (it must move by exactly that, ±1 px)`);
			continue;
		}
		// In place: whole pixels (each build's own rounding); moved: by what was measured (a sub-pixel move is a resample).
		const shift = moved ? up : Math.round(ra.y) - Math.round(rb.y);
		if (near(shrank, 0)) {
			const bad = await px.same(id, ra, shift);
			if (bad) why.push(bad);
			continue;
		}
		const sv = saved.get(id);
		if (!(shrank > 0) || !sv) { why.push(`${id} ${change}: neither a folder at its saved size nor moved up below one`); continue; }
		// At exactly its saved height: its served rows at this screen's (square) cell.
		const tall = (rb.w / sv.w) * sv.h;
		if (Math.abs(rb.h - tall) > 1.5) why.push(`${id} drawn ${px1(rb.h)} px tall, not its saved ${sv.h} rows (${px1(tall)} px)`);
		shorter.push({ id, shrank });
		await judgeInside(id, ra, rb, shift, sv, px, why);
	}
	if (!shorter.length) why.push('no folder 3.1 drew taller is drawn at its saved size here');
	return { why, shorter };
}

/**
 * The inside of a folder accepted as "at its saved size" (Task 38 review 3, N2), `up` px higher than 3.1 drew it:
 * - its title-bar strip (its top edge down to the top of its page's content, its whole width) is the same
 *   picture — but for its title-bar notes marker's own rectangle, when its notes are said there, and then its
 *   name, which gives way to the marker (from where it starts to the marker's right edge; Task 107);
 * - its page is a first run of the items 3.1 showed, in order, and never no item;
 * - each item drawn at 3.1's size is at 3.1's place in the folder and the same picture;
 * - each item drawn smaller is inside the folder, and its notes say so: they name one of them (or an item
 *   inside a folder open on the page) and count them all. A folder open in place may instead page its own
 *   items (its own page bar);
 * - with fewer items than 3.1 showed it has its page bar, or its notes name what is not shown and count them.
 */
async function judgeInside(id: string, ra: B4Box, rb: B4Box, up: number, sv: ServedFolder, px: Pixels, why: string[]): Promise<void> {
	// Its title bar.
	if (ra.head === undefined || rb.head === undefined || !ra.inside || !rb.inside) { why.push(`${id} at its saved size: its inside was not captured, so it is not proved`); return; }
	if (!near(ra.head, rb.head)) why.push(`${id} at its saved size: its title bar is ${px1(rb.head)} px tall, 3.1's ${px1(ra.head)} px`);
	else {
		const strip = { x: ra.x, y: ra.y, w: ra.w, h: Math.min(ra.head, rb.h) };
		// The marker is the candidate's: where it would be on the baseline, grown by 1 px for its anti-aliased edge.
		let hole = rb.marker ? { x: rb.marker.x - 1, y: rb.marker.y + up - 1, w: rb.marker.w + 2, h: rb.marker.h + 2 } : null;
		// The name gives way to the marker (Task 107, coordinator ruling: the intended 3.2 warning; a folder at its 3.1
		// size below its 3.2 minimum only in the restored pass, which B3 makes bigger anyway): from where the name
		// starts (either build's) to the marker's right edge, over the name's and the marker's rows. Nothing else.
		if (hole && ra.name && rb.name) {
			const x = Math.min(ra.name.x, rb.name.x) - 1;
			const y = Math.min(hole.y, ra.name.y - 1, rb.name.y + up - 1);
			const bottom = Math.max(hole.y + hole.h, ra.name.y + ra.name.h + 1, rb.name.y + up + rb.name.h + 1);
			hole = { x, y, w: hole.x + hole.w - x, h: bottom - y };
		}
		for (const part of around(strip, hole)) {
			// With a marker the bar's content changed, and Chromium anti-aliases the folder's rounded top corners
			// up to 2 levels differently (as B5's page bars): the anti-aliasing allowance there (`aa`), nowhere else.
			const bad = await px.same(`${id}'s title bar`, part, up, !!hole);
			if (bad) { why.push(`${id} at its saved size: ${bad}`); break; }
		}
	}
	// Its page: a first run of 3.1's.
	const ka = ra.kids ?? [], kb = rb.kids ?? [];
	if (JSON.stringify(kb) !== JSON.stringify(ka.slice(0, kb.length))) { why.push(`${id} at its saved size shows ${JSON.stringify(kb)} on its page, not a first run of 3.1's ${JSON.stringify(ka)}`); return; }
	if (kb.length === 0 && ka.length > 0) why.push(`${id} at its saved size shows no item`);
	const notes = parseNotes(rb.notes ?? '');
	const name = (k: string) => sv.names[k] ?? k;
	// Its items.
	const smaller: string[] = [];
	for (const k of kb) {
		const ia = ra.inside[k], ib = rb.inside[k];
		if (!ia || !ib) { why.push(`${id} at its saved size: its item ${k} was not captured, so it is not proved`); continue; }
		const at = `${px1(ia.x)},${px1(ia.y)} ${px1(ia.w)}x${px1(ia.h)} -> ${px1(ib.x)},${px1(ib.y)} ${px1(ib.w)}x${px1(ib.h)}`;
		if (near(ia.w, ib.w) && near(ia.h, ib.h)) {
			if (!near(ia.x, ib.x) || !near(ia.y, ib.y)) { why.push(`${id} at its saved size: its item ${k} is at its size but not where 3.1 drew it (${at})`); continue; }
			const bad = await px.same(`${id}'s item ${k}`, { x: ra.x + ia.x, y: ra.y + ia.y, w: ia.w, h: ia.h }, up);
			if (bad) why.push(`${id} at its saved size: ${bad}`);
			continue;
		}
		if (ib.w > ia.w + 0.5 || ib.h > ia.h + 0.5) { why.push(`${id} at its saved size: its item ${k} is drawn bigger than 3.1 drew it (${at})`); continue; }
		if (ib.x < -0.5 || ib.y < -0.5 || ib.x + ib.w > rb.w + 0.5 || ib.y + ib.h > rb.h + 0.5) { why.push(`${id} at its saved size: its item ${k}, drawn smaller, is not inside it (${at})`); continue; }
		// A folder open in place that pages its own items is its contents paged, every one reachable.
		if (ib.open && ib.paged) continue;
		smaller.push(k);
	}
	if (smaller.length) {
		const s = notes.smaller;
		// The note names the first item drawn smaller in page order, as folderNotes.scaledNames does: the first
		// smaller item itself, or an item inside an open folder up to and including it (never one after it).
		const may = new Set<string>();
		for (const k of kb) {
			if (rb.inside![k]?.open) for (const u of sv.under[k] ?? []) may.add(name(u));
			if (smaller.includes(k)) { may.add(name(k)); break; }
		}
		const list = smaller.map((k) => `"${name(k)}"`).join(', ');
		if (!s) why.push(`${id} at its saved size draws ${list} smaller than 3.1 did, and its notes don't say so (its notes: ${JSON.stringify(rb.notes ?? '')})`);
		else if (!may.has(s.name) || s.count < smaller.length) why.push(`${id} at its saved size draws ${list} smaller than 3.1 did, but its notes name "${s.name}" and ${s.count - 1} more`);
	}
	// Fewer than 3.1 showed: on its next pages (its page bar), or named as not shown.
	if (kb.length < ka.length && !rb.barBox) {
		// The product draws no page bar only for a box stored below its smallest open box.
		if (!sv.belowMin) why.push(`${id} at its saved size shows ${kb.length} of 3.1's ${ka.length} items with no page bar, but it is not stored below its smallest open box`);
		const missing = ka.slice(kb.length);
		const h = notes.hidden;
		const undrawn = new Set(sv.kids.filter((k) => !kb.includes(k)).map(name));
		if (!h) why.push(`${id} at its saved size shows ${kb.length} of 3.1's ${ka.length} items with no page bar, and its notes don't name what is not shown (its notes: ${JSON.stringify(rb.notes ?? '')})`);
		else if (!undrawn.has(h.name) || h.count < missing.length) why.push(`${id} at its saved size does not show ${missing.length} of 3.1's items and has no page bar, but its notes name "${h.name}" and ${h.count - 1} more as not shown`);
	}
}

/** `r` without `hole`: the parts of it left, right, above and below the hole (none: all of it). */
export function around(r: Rect, hole: Rect | null): Rect[] {
	if (!hole) return [r];
	const x0 = Math.max(r.x, hole.x), x1 = Math.min(r.x + r.w, hole.x + hole.w);
	const y0 = Math.max(r.y, hole.y), y1 = Math.min(r.y + r.h, hole.y + hole.h);
	if (x1 <= x0 || y1 <= y0) return [r];
	return [
		{ x: r.x, y: r.y, w: x0 - r.x, h: r.h },
		{ x: x1, y: r.y, w: r.x + r.w - x1, h: r.h },
		{ x: x0, y: r.y, w: x1 - x0, h: y0 - r.y },
		{ x: x0, y: y1, w: x1 - x0, h: r.y + r.h - y1 }
	].filter((p) => p.w >= 1 && p.h >= 1);
}
