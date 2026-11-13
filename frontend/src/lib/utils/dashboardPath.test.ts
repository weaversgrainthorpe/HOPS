import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { slugify, suggestDashboardPath, dashboardNameProblem, dashboardPathProblem, RESERVED, MAX_DASHBOARD_NAME } from './dashboardPath';

describe('slugify', () => {
	it('lowercases and hyphenates', () => {
		expect(slugify('Media Room')).toBe('media-room');
		expect(slugify('  Home -- Lab!! ')).toBe('home-lab');
	});
	it('folds accents and drops symbols', () => {
		expect(slugify('Café Été')).toBe('cafe-ete');
		expect(slugify('🎬')).toBe('');
	});
});

describe('suggestDashboardPath', () => {
	it('uses the name', () => {
		expect(suggestDashboardPath('Media Room', [])).toBe('/media-room');
	});
	it('adds -2, -3 when the path is taken (case-insensitively)', () => {
		expect(suggestDashboardPath('Home', ['/home'])).toBe('/home-2');
		expect(suggestDashboardPath('Home', ['/Home', '/home-2'])).toBe('/home-3');
	});
	it('never suggests a reserved path', () => {
		expect(suggestDashboardPath('Settings', [])).toBe('/settings-2');
		expect(suggestDashboardPath('API', [])).toBe('/api-2');
		expect(suggestDashboardPath('Helper', [])).toBe('/helper');
	});
	it('falls back to a timestamped path when the name has no letters or digits', () => {
		expect(suggestDashboardPath('🎬', [], 123)).toBe('/dashboard-123');
	});
});

// The Edit dashboard dialog's checks, in the server's words (dashboardPathProblem, pathClash and
// the name bounds in backend/internal/api).
describe('dashboardNameProblem', () => {
	it('needs a name, at most 200 characters', () => {
		expect(dashboardNameProblem('Home')).toBe('');
		expect(dashboardNameProblem('  ')).toBe('A dashboard name is required');
		expect(dashboardNameProblem('x'.repeat(200))).toBe('');
		expect(dashboardNameProblem('x'.repeat(201))).toBe('Dashboard name is longer than 200 characters');
	});
});

describe('dashboardPathProblem', () => {
	const others = [{ id: 'a', name: 'Alpha', path: '/alpha' }, { id: 'self', name: 'Me', path: '/me' }];
	it('accepts a free path, and the dashboard\'s own', () => {
		expect(dashboardPathProblem('/new', 'self', others)).toBe('');
		expect(dashboardPathProblem('/me', 'self', others)).toBe('');
	});
	it('refuses what the server refuses', () => {
		expect(dashboardPathProblem('/', 'self', others)).toBe('A dashboard path is required');
		expect(dashboardPathProblem(' /x', 'self', others)).toBe('The path starts or ends with whitespace');
		expect(dashboardPathProblem('/Settings/x', 'self', others)).toMatch(/^The path "\/settings" is reserved by HOPS/);
		expect(dashboardPathProblem('/a\\b', 'self', others)).toBe('The path contains a backslash ("\\")');
		expect(dashboardPathProblem('/a\tb', 'self', others)).toBe('The path contains a control character');
		expect(dashboardPathProblem('alpha', 'self', others)).toBe('Path alpha is already used by the dashboard Alpha');
		expect(dashboardPathProblem('//alpha', 'self', others)).toBe('Path //alpha is already used by the dashboard Alpha');
	});
});

// The same table the server's guard test runs (backend/internal/api/dashboard_rules_guard_test.go):
// the client gives exactly the answer the server's dashboard PUT gives, so the two can't drift.
describe('the shared name and address rules (one table, checked against the server too)', () => {
	type RuleCase = { field: 'name' | 'path'; value: string; reserved?: string; want: string };
	const table = JSON.parse(
		readFileSync(resolve(process.cwd(), '../backend/internal/api/testdata/dashboard_name_path_rules.json'), 'utf8')
	) as { cases: RuleCase[] };
	const others = [{ id: 'd1', name: 'First', path: '/d1' }, { id: 'd2', name: 'Second', path: '/d2' }];

	it('has cases', () => expect(table.cases.length).toBeGreaterThan(10));
	for (const c of table.cases) {
		it(`${c.field} ${JSON.stringify(c.value)} → ${c.want || 'accepted'}`, () => {
			const got = c.field === 'name' ? dashboardNameProblem(c.value) : dashboardPathProblem(c.value, 'd2', others);
			expect(got).toBe(c.want);
		});
	}
	it('covers every reserved segment the client knows, and the name limit', () => {
		const inTable = new Set(table.cases.map((c) => c.reserved).filter(Boolean));
		expect([...RESERVED].sort()).toEqual([...inTable].sort());
		expect(table.cases.some((c) => c.want === `Dashboard name is longer than ${MAX_DASHBOARD_NAME} characters`)).toBe(true);
	});
});
