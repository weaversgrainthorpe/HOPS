// Task 150: the Dashboard Icons categories generator (build time, scripts/generate-dashboard-icon-categories.mjs).
import { describe, it, expect } from 'vitest';
import { tidyCategory, buildCategories, renderBackend } from '../../../scripts/generate-dashboard-icon-categories.mjs';

describe('tidyCategory: dashes to spaces, sentence case, acronyms kept', () => {
	it.each([
		['Developer-Tools', 'Developer tools'],
		['File-Sharing-&-Sync', 'File sharing & sync'],
		['AI-&-LLM-Platforms', 'AI & LLM platforms'],
		['home-automation', 'Home automation'],
		['Home-Automation', 'Home automation'],
		['media', 'Media'],
		['VPN', 'VPN'],
		['DevOps', 'DevOps'],
		['E-Commerce', 'E-commerce'],
		['E-commerce-Platforms', 'E-commerce platforms'],
		['Note-taking-Apps', 'Note taking apps'],
		['Finance-&-Banking', 'Finance & banking']
	])('%s → %s', (raw, tidy) => {
		expect(tidyCategory(raw)).toBe(tidy);
	});
});

describe('buildCategories', () => {
	const shipped = new Set(['plex', 'plex-dark', 'jellyfin', 'emby', 'sonarr-light']);
	const meta = {
		plex: { base: 'svg', categories: ['Media', 'media'], update: { author: { name: 'someone@example.com' } } },
		jellyfin: { base: 'svg', categories: ['media', 'Media-Servers'] },
		emby: { base: 'svg', categories: [] },
		sonarr: { base: 'svg', categories: ['Media'], colors: { light: 'sonarr-light' } },
		notshipped: { base: 'svg', categories: ['Finance'] },
		other: { base: 'svg', categories: ['Finance-&-Banking'] }
	};

	it('merges names that differ only in case or dashes, keeps near-synonyms apart, ships only shipped icons', () => {
		expect(buildCategories(meta, shipped)).toEqual({
			Media: ['jellyfin', 'plex', 'plex-dark', 'sonarr-light'],
			'Media servers': ['jellyfin']
		});
	});

	it('carries nothing but category and icon names', () => {
		expect(JSON.stringify(buildCategories(meta, shipped))).not.toMatch(/@|author/);
	});
});

describe("renderBackend: the server's copy (Task 154)", () => {
	it('the same categories and names as JSON, with where they came from', () => {
		const cats = { 'Media servers': ['plex', 'plex-dark'], Wiki: ['bookstack'] };
		const out = JSON.parse(renderBackend(cats, 'abc123', '2026-11-23'));
		expect(out.categories).toEqual(cats);
		expect(out.upstream).toContain('abc123 (2026-11-23)');
		expect(out.generatedBy).toBe('frontend/scripts/generate-dashboard-icon-categories.mjs');
	});
});
