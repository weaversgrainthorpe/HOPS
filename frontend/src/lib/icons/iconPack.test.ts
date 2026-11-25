import { describe, it, expect } from 'vitest';
import { createHash } from 'node:crypto';
// @ts-ignore - a plain .mjs build helper
import { buildPack, readPack, packMatches, resolveSet, visibleCount, BLOCK_SIZE } from '../../../scripts/iconPack.mjs';

// Task 171 fix round (review M4, N5): HOPS's icon pack. Alias chains are resolved when the pack is
// built, so the server never walks one: a chain ends at its icon, or the alias is left out.
const body = (d: string) => ({ body: `<path d="${d}"/>` });
const set = {
	prefix: 'demo',
	width: 24,
	height: 24,
	icons: { home: body('M1'), house: body('M2'), secret: { ...body('M3'), hidden: true } },
	aliases: {
		'home-alt': { parent: 'home' }, // one step
		'home-old': { parent: 'home-alt' }, // two steps: resolved to home
		'home-older': { parent: 'home-old' }, // three steps
		lost: { parent: 'gone' }, // ends nowhere: left out
		'lost-too': { parent: 'lost' }, // ends nowhere through another alias: left out
		loop: { parent: 'loop-b' },
		'loop-b': { parent: 'loop' }, // a loop: left out
		'house-turned': { parent: 'house', rotate: 1 }, // changes its icon: stored whole
		'house-turned-flipped': { parent: 'house-turned', hFlip: true, rotate: 1 }
	}
};

describe('icon pack', () => {
	it('resolves every alias chain to its icon, and leaves out the ones that end nowhere', () => {
		const { entries, dropped } = resolveSet(set);
		for (const a of ['home-alt', 'home-old', 'home-older']) expect(entries.get(a)).toEqual({ kind: 'alias', target: 'home' });
		expect(dropped.sort()).toEqual(['loop', 'loop-b', 'lost', 'lost-too']);
		const turned = JSON.parse((entries.get('house-turned') as { json: string }).json);
		expect(turned).toEqual({ body: '<path d="M2"/>', rotate: 1 });
		const both = JSON.parse((entries.get('house-turned-flipped') as { json: string }).json);
		expect(both).toEqual({ body: '<path d="M2"/>', rotate: 2, hFlip: true });
	});

	it('reads back exactly what it was built from, sorted, with the header counts', () => {
		const { pack } = buildPack(set);
		const back = readPack(pack);
		expect(back.prefix).toBe('demo');
		expect([back.width, back.height]).toEqual([24, 24]);
		// The set's own icons only: home and house (secret is hidden). Aliases are never counted, not even
		// house-turned and house-turned-flipped, which are stored as whole icons (review RR2).
		expect(back.visible).toBe(2);
		expect(back.visible).toBe(visibleCount(set));
		expect(back.entries.get('house-turned')).toMatchObject({ kind: 'icon' });
		expect([...back.entries.keys()]).toEqual([...back.entries.keys()].sort((a, b) => Buffer.compare(Buffer.from(a), Buffer.from(b))));
		expect(back.entries.get('home-older')).toEqual({ kind: 'alias', target: 'home' });
		expect(back.entries.get('secret')).toMatchObject({ kind: 'icon', hidden: true });
		expect(packMatches(pack, set)).toBe(true);
		expect(packMatches(pack, { ...set, icons: { ...set.icons, home: body('changed') } })).toBe(false);
	});

	it('a pack whose visible count drifts from the set\'s is out of date (review RR2)', () => {
		const { pack } = buildPack(set);
		const drifted = Buffer.from(pack);
		drifted.writeUInt32LE(4, 52); // what counting the alias-made icons would say
		// Re-sealed, so only the count differs (a broken checksum is a different refusal).
		createHash('sha256').update(drifted.subarray(40)).digest().copy(drifted, 8);
		expect(readPack(drifted).visible).toBe(4);
		expect(packMatches(drifted, set)).toBe(false);
		expect(packMatches(pack, set)).toBe(true);
	});

	it('refuses a damaged pack (the checksum), never a partial read', () => {
		const { pack } = buildPack(set);
		const bad = Buffer.from(pack);
		bad[bad.length - 3] ^= 0xff;
		expect(() => readPack(bad)).toThrow(/checksum/);
		expect(packMatches(bad, set)).toBe(false);
	});

	it('splits a big set into blocks of about BLOCK_SIZE', () => {
		const icons: Record<string, { body: string }> = {};
		for (let i = 0; i < 400; i++) icons[`i${String(i).padStart(4, '0')}`] = body('x'.repeat(400) + i);
		const big = { prefix: 'big', icons };
		const { pack } = buildPack(big);
		const blocks = pack.readUInt32LE(60);
		expect(blocks).toBeGreaterThanOrEqual(Math.floor((400 * 420) / BLOCK_SIZE));
		expect(readPack(pack).entries.size).toBe(400);
	});
});
