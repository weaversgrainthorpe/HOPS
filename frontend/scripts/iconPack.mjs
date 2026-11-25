// @ts-nocheck: a plain Node build helper (its numbers are tested in src/lib/icons/iconPack.test.ts and by the server's own tests).
// HOPS's icon pack (Task 171 fix round): one Iconify set, laid out so the HOPS server can look an
// icon up IN PLACE in its embedded copy, unpacking only the small block that holds it, instead of
// decoding and keeping the whole set. Written by scripts/generate-icon-bundle.mjs; read by
// backend/internal/iconsets (pack.go), which must agree with every number below.
//
// Layout, little-endian:
//   0   "HOPSICN1"                          magic (8 bytes)
//   8   SHA-256 of every byte from 40 on    (32 bytes): the server's start-up check
//   40  u32 version (1)
//   44  u32 default width, u32 default height (0 = the set has none)
//   52  u32 visible icons (what the icon lists count: the set's own icons, not hidden; never an
//       alias, even one stored whole)
//   56  u32 entries, u32 blocks
//   64  u32 prefix offset, u32 prefix length
//   72  u32 names offset, u32 index offset, u32 block table offset
//   84  … the prefix, the names (one blob), the index, the block table, the blocks
// Index: one 12-byte entry per name, sorted by name (byte order):
//   u32 name offset (into the names blob), u8 name length, u8 flags (1 = hidden, 2 = alias),
//   then for an icon: u16 block, u16 offset in the block, u16 length (its Iconify JSON);
//   for an alias: u16 0xFFFF, u32 the entry of the icon it names.
// Block table: per block u32 file offset, u32 packed length, u32 unpacked length. Each block is
// raw deflate of about BLOCK_SIZE bytes of icon JSON, so one lookup unpacks at most that much.
//
// Aliases are resolved here, at build time, to the icon at the end of their chain: the server never
// walks a chain. A chain that ends nowhere is dropped (and said); an alias that changes its icon
// (rotate, flip, a size) is stored as the whole icon it draws.

import { createHash } from 'node:crypto';
import { deflateRawSync, inflateRawSync } from 'node:zlib';

export const MAGIC = 'HOPSICN1';
export const VERSION = 1;
export const BLOCK_SIZE = 32 * 1024;
const HEADER = 84;
const ENTRY = 12;
const ALIAS_BLOCK = 0xffff;
const FLAG_HIDDEN = 1;
const FLAG_ALIAS = 2;
const MAX_CHAIN = 16;

/** Byte-order compare (what the server's binary search uses). */
const byBytes = (a, b) => Buffer.compare(Buffer.from(a, 'utf8'), Buffer.from(b, 'utf8'));

/**
 * The logical content of a set as the pack holds it: every icon's JSON, and every alias resolved to
 * the icon at the end of its chain (or to its own whole icon when it changes it). `dropped` lists the
 * aliases whose chain ends nowhere.
 * @param {{prefix: string, icons?: Record<string, any>, aliases?: Record<string, any>, width?: number, height?: number}} set
 */
export function resolveSet(set) {
	const icons = set.icons ?? {};
	const aliases = set.aliases ?? {};
	/** @type {Map<string, {kind: 'icon', json: string, hidden: boolean} | {kind: 'alias', target: string}>} */
	const out = new Map();
	for (const [name, data] of Object.entries(icons)) out.set(name, { kind: 'icon', json: JSON.stringify(data), hidden: !!data.hidden });
	const dropped = [];
	for (const [name, alias] of Object.entries(aliases)) {
		if (out.has(name)) continue; // an icon of the same name wins, as Iconify reads it
		// Follow the chain; collect any change an alias on the way makes.
		let cur = name;
		let changes = false;
		let root = null;
		const seen = new Set();
		for (let i = 0; i < MAX_CHAIN; i++) {
			const a = aliases[cur];
			if (!a || typeof a.parent !== 'string' || seen.has(cur)) break;
			seen.add(cur);
			if (Object.keys(a).some((k) => k !== 'parent')) changes = true;
			if (icons[a.parent]) {
				root = a.parent;
				break;
			}
			cur = a.parent;
		}
		if (!root) {
			dropped.push(name);
			continue;
		}
		if (!changes) {
			out.set(name, { kind: 'alias', target: root });
			continue;
		}
		// An alias that changes its icon: stored as the icon it draws (Iconify's own merge rules).
		const merged = mergeAliasChain(set, name);
		// fromAlias: not one of the set's own icons, so the visible count (the icon lists', and
		// builtInCounts.ts's) leaves it out (review RR2).
		out.set(name, { kind: 'icon', json: JSON.stringify(merged), hidden: !!alias.hidden, fromAlias: true });
	}
	return { entries: out, dropped };
}

/** Iconify's alias merge: transformations add up (rotate mod 4, flips toggle), sizes override. */
function mergeAliasChain(set, name) {
	const chain = [];
	let cur = name;
	while (set.aliases?.[cur]) {
		chain.push(set.aliases[cur]);
		cur = set.aliases[cur].parent;
	}
	const base = { ...set.icons[cur] };
	for (const a of chain.reverse()) {
		for (const [k, v] of Object.entries(a)) {
			if (k === 'parent') continue;
			if (k === 'rotate') base.rotate = (((base.rotate ?? 0) + v) % 4 + 4) % 4;
			else if (k === 'hFlip' || k === 'vFlip') base[k] = !base[k] !== !v;
			else base[k] = v;
		}
	}
	for (const k of ['rotate', 'hFlip', 'vFlip']) if (!base[k]) delete base[k];
	delete base.hidden;
	return base;
}

/**
 * The pack for one set: a Buffer in the layout above, and the aliases dropped.
 * @param {{prefix: string, icons?: Record<string, any>, aliases?: Record<string, any>, width?: number, height?: number}} set
 */
export function buildPack(set) {
	const { entries, dropped } = resolveSet(set);
	const names = [...entries.keys()].sort(byBytes);
	const indexOf = new Map(names.map((n, i) => [n, i]));

	// Bodies into blocks, in name order.
	const blocks = [];
	let cur = [];
	let curLen = 0;
	const place = new Map();
	for (const n of names) {
		const e = entries.get(n);
		if (e.kind !== 'icon') continue;
		const body = Buffer.from(e.json, 'utf8');
		if (body.length > 0xffff) throw new Error(`icon pack: ${set.prefix}:${n} is too big for the pack (${body.length} bytes)`);
		if (curLen > 0 && curLen + body.length > BLOCK_SIZE) {
			blocks.push(Buffer.concat(cur));
			cur = [];
			curLen = 0;
		}
		if (blocks.length >= ALIAS_BLOCK) throw new Error(`icon pack: ${set.prefix} needs too many blocks`);
		place.set(n, { block: blocks.length, off: curLen, len: body.length });
		cur.push(body);
		curLen += body.length;
	}
	if (curLen > 0) blocks.push(Buffer.concat(cur));

	const prefix = Buffer.from(set.prefix, 'utf8');
	const nameParts = [];
	let namesLen = 0;
	const nameOff = [];
	for (const n of names) {
		const b = Buffer.from(n, 'utf8');
		if (b.length > 255) throw new Error(`icon pack: name too long: ${set.prefix}:${n}`);
		nameOff.push(namesLen);
		nameParts.push(b);
		namesLen += b.length;
	}
	const index = Buffer.alloc(names.length * ENTRY);
	let visible = 0;
	names.forEach((n, i) => {
		const e = entries.get(n);
		const at = i * ENTRY;
		index.writeUInt32LE(nameOff[i], at);
		index.writeUInt8(Buffer.byteLength(n), at + 4);
		if (e.kind === 'icon') {
			index.writeUInt8(e.hidden ? FLAG_HIDDEN : 0, at + 5);
			const p = place.get(n);
			index.writeUInt16LE(p.block, at + 6);
			index.writeUInt16LE(p.off, at + 8);
			index.writeUInt16LE(p.len, at + 10);
			if (!e.hidden && !e.fromAlias) visible++;
		} else {
			index.writeUInt8(FLAG_ALIAS, at + 5);
			index.writeUInt16LE(ALIAS_BLOCK, at + 6);
			index.writeUInt32LE(indexOf.get(e.target), at + 8);
		}
	});
	const packed = blocks.map((b) => deflateRawSync(b, { level: 9 }));

	const prefixOff = HEADER;
	const namesOff = prefixOff + prefix.length;
	const indexOff = namesOff + namesLen;
	const tableOff = indexOff + index.length;
	const table = Buffer.alloc(blocks.length * 12);
	let at = tableOff + table.length;
	packed.forEach((p, i) => {
		table.writeUInt32LE(at, i * 12);
		table.writeUInt32LE(p.length, i * 12 + 4);
		table.writeUInt32LE(blocks[i].length, i * 12 + 8);
		at += p.length;
	});

	const head = Buffer.alloc(HEADER);
	head.write(MAGIC, 0, 'ascii');
	head.writeUInt32LE(VERSION, 40);
	head.writeUInt32LE(set.width ?? 0, 44);
	head.writeUInt32LE(set.height ?? 0, 48);
	head.writeUInt32LE(visible, 52);
	head.writeUInt32LE(names.length, 56);
	head.writeUInt32LE(blocks.length, 60);
	head.writeUInt32LE(prefixOff, 64);
	head.writeUInt32LE(prefix.length, 68);
	head.writeUInt32LE(namesOff, 72);
	head.writeUInt32LE(indexOff, 76);
	head.writeUInt32LE(tableOff, 80);
	const out = Buffer.concat([head, prefix, ...nameParts, index, table, ...packed]);
	createHash('sha256').update(out.subarray(40)).digest().copy(out, 8);
	return { pack: out, dropped };
}

/**
 * Reads a pack back (the generator's --check, and the tests): its header and every entry, aliases as
 * their target's name. Throws on any damage, never a partial answer.
 * @param {Buffer} buf
 */
export function readPack(buf) {
	if (buf.length < HEADER || buf.toString('ascii', 0, 8) !== MAGIC) throw new Error('not an icon pack');
	const sum = createHash('sha256').update(buf.subarray(40)).digest();
	if (!sum.equals(buf.subarray(8, 40))) throw new Error('icon pack checksum mismatch');
	if (buf.readUInt32LE(40) !== VERSION) throw new Error('icon pack version');
	const n = buf.readUInt32LE(56);
	const nb = buf.readUInt32LE(60);
	const prefix = buf.toString('utf8', buf.readUInt32LE(64), buf.readUInt32LE(64) + buf.readUInt32LE(68));
	const namesOff = buf.readUInt32LE(72);
	const indexOff = buf.readUInt32LE(76);
	const tableOff = buf.readUInt32LE(80);
	const blocks = [];
	for (let i = 0; i < nb; i++) {
		const off = buf.readUInt32LE(tableOff + i * 12);
		const len = buf.readUInt32LE(tableOff + i * 12 + 4);
		const raw = inflateRawSync(buf.subarray(off, off + len));
		if (raw.length !== buf.readUInt32LE(tableOff + i * 12 + 8)) throw new Error('icon pack block size');
		blocks.push(raw);
	}
	const name = (i) => {
		const at = indexOff + i * ENTRY;
		const o = namesOff + buf.readUInt32LE(at);
		return buf.toString('utf8', o, o + buf.readUInt8(at + 4));
	};
	/** @type {Map<string, {kind: 'icon', json: string, hidden: boolean} | {kind: 'alias', target: string}>} */
	const entries = new Map();
	for (let i = 0; i < n; i++) {
		const at = indexOff + i * ENTRY;
		const flags = buf.readUInt8(at + 5);
		if (flags & FLAG_ALIAS) entries.set(name(i), { kind: 'alias', target: name(buf.readUInt32LE(at + 8)) });
		else {
			const b = blocks[buf.readUInt16LE(at + 6)];
			const o = buf.readUInt16LE(at + 8);
			entries.set(name(i), { kind: 'icon', json: b.toString('utf8', o, o + buf.readUInt16LE(at + 10)), hidden: !!(flags & FLAG_HIDDEN) });
		}
	}
	return { prefix, width: buf.readUInt32LE(44), height: buf.readUInt32LE(48), visible: buf.readUInt32LE(52), entries };
}

/** How many of a set's own icons are visible (what the header must say, and builtInCounts.ts counts). */
export function visibleCount(set) {
	return Object.values(set.icons ?? {}).filter((d) => !d.hidden).length;
}

/** Whether a pack holds exactly what a set resolves to (compared by content, not by packed bytes). */
export function packMatches(buf, set) {
	let got;
	try {
		got = readPack(buf);
	} catch {
		return false;
	}
	const want = resolveSet(set).entries;
	if (got.prefix !== set.prefix || got.width !== (set.width ?? 0) || got.height !== (set.height ?? 0) || got.entries.size !== want.size) return false;
	if (got.visible !== visibleCount(set)) return false;
	for (const [n, e] of want) {
		const g = got.entries.get(n);
		if (!g || g.kind !== e.kind) return false;
		if (e.kind === 'icon' ? g.json !== e.json || g.hidden !== e.hidden : g.target !== e.target) return false;
	}
	return true;
}
