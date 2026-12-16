import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Task 154: the app icons' HOPS categories are the server's (backend/internal/builtinicons/dashboard_categories.go puts
// every Dashboard Icons logo in one; a light or dark copy goes with its logo). Since rework 3.4 the server's list is
// the one list, so these check the server's table against its own data (one source: dashboard_icon_categories.json);
// what each built-in shows (a copy in its logo's category, every built-in in a category, the counts adding up) is
// tested where the list is made: backend/internal/store catalogue_test.go and picture_list_test.go. The old
// "Symbols" and "Brands" groups went with the one Source list (controller ruling 1, 2026-12-03).
import { familyBase } from './iconVariant';

const BACKEND = resolve(__dirname, '../../../../backend/internal/builtinicons');
const dashboardData = (JSON.parse(readFileSync(resolve(BACKEND, 'dashboard_icon_categories.json'), 'utf8')) as { categories: Record<string, string[]> }).categories;
const SEED_IDS = [...readFileSync(resolve(BACKEND, 'icon_seeds.go'), 'utf8').matchAll(/^\s*\{"([a-z]+)", "[^"]+", "mdi:[^"]+", \d+\},/gm)].map((m) => m[1]);
const GO_SRC = readFileSync(resolve(BACKEND, 'dashboard_categories.go'), 'utf8');
/** The server's table, read from its Go source: [Dashboard Icons category, HOPS id] in order. */
const GO_TABLE = [...GO_SRC.slice(GO_SRC.indexOf('var dashboardToHOPS'), GO_SRC.indexOf('var unmappedDashboardCategories')).matchAll(/\{"([^"]+)", "([a-z-]+)"\}/g)].map((m) => [m[1], m[2]] as const);

describe("the server's mapping table and data (one place: backend/internal/builtinicons)", () => {
	it('every key is a real tidied Dashboard Icons category, every value a real HOPS built-in category id', () => {
		expect(GO_TABLE.length).toBeGreaterThan(20);
		expect(SEED_IDS).toEqual(expect.arrayContaining(['media', 'automation', 'monitoring', 'networking', 'virtualization']));
		for (const [k, v] of GO_TABLE) {
			expect(Object.keys(dashboardData), k).toContain(k);
			expect(SEED_IDS, `${k} → ${v}`).toContain(v);
			expect(['uploads', 'found']).not.toContain(v);
		}
		expect(new Set(GO_TABLE.map(([k]) => k)).size).toBe(GO_TABLE.length);
	});

	it('the Task 153 review: Database, bare Monitoring and Smart home (and Home automation) are not mapped', () => {
		// (proxmox → Virtualization, not Operating systems, is the server's: its own app names come first; Go tests.)
		const keys = GO_TABLE.map(([k]) => k);
		for (const k of ['Database', 'Monitoring', 'Smart home', 'Home automation']) expect(keys).not.toContain(k);
	});
});

describe('light and dark copies go with their logo', () => {
	it('familyBase: the logo for a -light / -dark name, else null', () => {
		expect(familyBase('plex-dark')).toBe('plex');
		expect(familyBase('netbox-full-dark')).toBe('netbox-full');
		expect(familyBase('plex')).toBeNull();
		expect(familyBase('-dark')).toBeNull();
	});
});

