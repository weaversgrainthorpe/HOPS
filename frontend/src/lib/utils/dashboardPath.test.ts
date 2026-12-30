import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import addressCases from '../../../../backend/internal/configdoc/testdata/address_from_name_cases.json';
import { addressFromName, suggestDashboardPath, dashboardNameProblem, dashboardPathProblem, RESERVED, MAX_DASHBOARD_NAME } from './dashboardPath';
import { ADDRESS_LETTER_FOLDS, ADDRESS_FROM_NAME_MAX_CHARS } from '#lib/generated/addresses.ts';

// The address made from a new dashboard's name: the same cases as the server's copy (configdoc.AddressFromName,
// backend/internal/configdoc/address_from_name_test.go), so the New dashboard dialog suggests what the server makes.
describe('addressFromName: the shared cases (address_from_name_cases.json)', () => {
	it('holds the cases (never passes over nothing)', () => {
		expect(addressCases.cases.length).toBeGreaterThanOrEqual(40);
	});
	it.each(addressCases.cases)('$why: $name', (c) => {
		expect(addressFromName(c.name)).toBe(c.want);
	});
	it.each(addressCases.cases)('with nothing in the way, $name is suggested at $free', (c) => {
		expect(suggestDashboardPath(c.name, [])).toBe(c.free);
	});
	// A taken address is compared case-exact, in its one form, as the server's clash rule compares it (sampleplace's
	// FreeAddress; the owner's ruling of 2026-12-17: beside /Lab a new /lab is free; beside /lab the next is /lab-2).
	it('holds the taken cases', () => {
		expect(addressCases.takenCases.length).toBeGreaterThanOrEqual(5);
	});
	it.each(addressCases.takenCases)('$why: $name beside $taken is suggested at $free', (c) => {
		expect(suggestDashboardPath(c.name, c.taken)).toBe(c.free);
	});
});

// The generated table (ADDRESS_LETTER_FOLDS, from configdoc.AddressLetterFolds) folds each accented letter the way
// the browser's own accent removal (NFKD) does wherever that gives plain letters, so the dialog's suggestions for
// names it already handled don't change. ß, Æ, Ø, Ł, Þ, Đ and the like have no such form; the table spells them.
describe('the accent table', () => {
	it('agrees with NFKD wherever NFKD gives plain letters', () => {
		let checked = 0;
		for (const [to, letters] of Object.entries(ADDRESS_LETTER_FOLDS)) {
			for (const ch of letters) {
				const nfkd = ch.normalize('NFKD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
				if (/^[a-z]+$/.test(nfkd)) {
					checked++;
					expect(`${ch} ${to}`).toBe(`${ch} ${nfkd}`);
				}
			}
		}
		expect(checked).toBeGreaterThan(150);
	});
	it('caps an address at the generated length', () => {
		expect(ADDRESS_FROM_NAME_MAX_CHARS).toBe(60);
		expect(addressFromName('x'.repeat(200))).toBe('/' + 'x'.repeat(ADDRESS_FROM_NAME_MAX_CHARS));
	});
});

describe('suggestDashboardPath', () => {
	it('uses the name', () => {
		expect(suggestDashboardPath('Media Room', [])).toBe('/media-room');
	});
	it('adds -2, -3 when the path is taken (case-exact, as the server compares it)', () => {
		expect(suggestDashboardPath('Home', ['/home'])).toBe('/home-2');
		expect(suggestDashboardPath('Home', ['/home', '/home-2'])).toBe('/home-3');
		expect(suggestDashboardPath('Home', ['/Home', '/home-2'])).toBe('/home');
	});
	it('never suggests a reserved path', () => {
		expect(suggestDashboardPath('Settings', [])).toBe('/settings-2');
		expect(suggestDashboardPath('API', [])).toBe('/api-2');
		expect(suggestDashboardPath('Helper', [])).toBe('/helper');
	});
	it('numbers /dashboard, as the server does, when the name has no letters or digits', () => {
		expect(suggestDashboardPath('🎬', [])).toBe('/dashboard');
		expect(suggestDashboardPath('🎬', ['/dashboard'])).toBe('/dashboard-2');
	});
});

// The Edit dashboard dialog's checks, in the server's words (DashboardAddressProblem in
// backend/internal/store; pathClash and the name bounds in backend/internal/api).
describe('dashboardNameProblem', () => {
	it('needs a name, at most 200 characters', () => {
		expect(dashboardNameProblem('Home')).toBe('');
		expect(dashboardNameProblem('  ')).toBe('A dashboard needs a name.');
		expect(dashboardNameProblem('x'.repeat(200))).toBe('');
		expect(dashboardNameProblem('x'.repeat(201))).toBe(
			'Its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer'
		);
	});
});

describe('dashboardPathProblem', () => {
	const others = [{ id: 'a', name: 'Alpha', path: '/alpha' }, { id: 'self', name: 'Me', path: '/me' }];
	it('accepts a free path, and the dashboard\'s own', () => {
		expect(dashboardPathProblem('/new', 'self', others)).toBe('');
		expect(dashboardPathProblem('/me', 'self', others)).toBe('');
	});
	it('refuses what the server refuses', () => {
		expect(dashboardPathProblem('/', 'self', others)).toBe('Give the dashboard an address, e.g. /home');
		expect(dashboardPathProblem(' /x', 'self', others)).toBe('Remove the spaces at the start or end of the address');
		expect(dashboardPathProblem('/Settings/x', 'self', others)).toMatch(/^\/settings is one of HOPS's own pages/);
		expect(dashboardPathProblem('/a\\b', 'self', others)).toBe('The address has a backslash ("\\") in it');
		expect(dashboardPathProblem('/a\tb', 'self', others)).toBe("The address has a character that can't be used");
		expect(dashboardPathProblem('alpha', 'self', others)).toBe('/alpha is already the address of "Alpha"; choose another');
		expect(dashboardPathProblem('//alpha', 'self', others)).toBe('/alpha is already the address of "Alpha"; choose another');
		expect(dashboardPathProblem('/alpha/', 'self', others)).toBe('/alpha is already the address of "Alpha"; choose another');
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
		expect(
			table.cases.some(
				(c) =>
					c.want ===
					`Its name is longer than ${MAX_DASHBOARD_NAME} characters, the most HOPS allows; shorten it to ${MAX_DASHBOARD_NAME} characters or fewer`
			)
		).toBe(true);
	});
});
