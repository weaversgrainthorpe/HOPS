import { describe, it, expect, afterEach, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { readFileSync, existsSync } from 'node:fs';
import { resolve } from 'node:path';
import PartyTime, { PARTY_HINT_KEYS, PARTY_HINT_TOUCH, FLICKER_PERIOD_S, FLICKER_FADE_S, FLICKER_MIN_OPACITY, FLICKER_MAX_LETTERS } from './PartyTime.svelte';
import { PARTY_THEMES, themePictures, type PartyTheme } from './partyThemes';
import { partyActive, partyTheme, startParty, endParty, pickPartyTheme, resetPartyCycleForTests, PARTY_CYCLE_KEY } from '$lib/stores/easterEggs';
import { editMode } from '$lib/stores/editMode';
import { config } from '$lib/stores/config';
import type { Config } from '$lib/types';

// The party (triple-click the HOPS logo while editing): one of five themes, each a backdrop, the
// owner's bunny in the middle, hops placed and moving to suit the scene, and the theme's tagline on
// its own dark band with "Escape to cancel" (or "tap to cancel") under it. It runs until Escape, a
// click or tap, leaving edit mode or leaving the dashboard.

const realMatchMedia = window.matchMedia;
afterEach(() => {
	endParty();
	editMode.set(false);
	config.set(null);
	resetPartyCycleForTests();
	vi.restoreAllMocks();
	window.matchMedia = realMatchMedia;
});

const byId = (id: PartyTheme['id']) => PARTY_THEMES.find((t) => t.id === id)!;

/** Opens a party showing the given theme (the theme is picked as it starts; then set for the test). */
async function open(props: { motion?: boolean } = {}, theme: PartyTheme = PARTY_THEMES[0]) {
	const r = render(PartyTime, { props });
	editMode.set(true);
	startParty();
	partyTheme.set(theme);
	await tick();
	const party = r.container.querySelector<HTMLElement>('[data-testid="party-time"]');
	return { ...r, party };
}

const lum = (hex: string) => {
	const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a: string, b: string) => {
	const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
	return (x + 0.05) / (y + 0.05);
};

describe('party themes (data)', () => {
	it('five themes, in the owner order, with the owner taglines word for word', () => {
		expect(PARTY_THEMES.map((t) => [t.id, t.tagline])).toEqual([
			['disco', 'Party Time!'],
			['space', 'In space, no one can hear you HOP.'],
			['underwater', 'Keep calm and carry prawn.'],
			['server-room', 'Have you tried hopping it off and on again?'],
			['high-seas', 'All hops on deck!']
		]);
	});

	it('every theme has the same shape, and its pictures are its own, served by HOPS, and present', () => {
		for (const t of PARTY_THEMES) {
			expect(t.text.colours, t.id).toHaveLength(4);
			expect(t.hop.at.length, t.id).toBeGreaterThanOrEqual(4);
			expect(t.bunny.alt, t.id).toMatch(/^The HOPS bunny/);
			for (const p of themePictures(t)) {
				expect(p, t.id).toMatch(new RegExp(`^/party/${t.id}/[a-z-]+\\.webp$`));
				expect(existsSync(resolve(__dirname, '../../../static', p.slice(1))), p).toBe(true);
			}
			// A still is the first frame of its animation, kept beside it.
			for (const pic of [t.bunny, t.hop, ...(t.extra ? [t.extra] : [])]) expect(pic.still).toBe(pic.anim.replace('.webp', '-still.webp'));
			// Never two pieces in step.
			expect(new Set(t.hop.at.map((p) => p.phase)).size, t.id).toBe(t.hop.at.length);
		}
		// The underwater fronds wave along the sea floor.
		const fronds = byId('underwater').extra!;
		expect(fronds.at.length).toBeGreaterThanOrEqual(4);
		for (const p of fronds.at) expect(p.fromBottom).toBe(true);
	});

	it('the disco cones stay overhead in the top third, in varied sizes', () => {
		const cones = byId('disco').hop.at;
		expect(cones.length).toBeGreaterThanOrEqual(5);
		for (const c of cones) expect(c.y).toBeLessThan(33);
		expect(new Set(cones.map((c) => c.s)).size).toBeGreaterThanOrEqual(5);
	});

	it('every text colour of every theme is at least 7:1 on its band', () => {
		for (const t of PARTY_THEMES) {
			for (const c of [...t.text.colours, t.text.hint]) expect(contrast(c, t.text.band), `${t.id} ${c}`).toBeGreaterThanOrEqual(7);
			expect(lum(t.text.band), `${t.id} band is dark`).toBeLessThan(0.02);
		}
	});

	it('server room: status-light green with the cable cyan, a flicker, and a calm grey hint', () => {
		const t = byId('server-room');
		expect(new Set(t.text.colours)).toEqual(new Set(['#39ff7a', '#4df5ff']));
		expect(t.text.flicker).toBe(true);
		expect(PARTY_THEMES.filter((x) => x.text.flicker).map((x) => x.id)).toEqual(['server-room']);
	});

	it('high seas: treasure gold with a thin rope-brown edge', () => {
		expect(byId('high-seas').text.shadow).toMatch(/1px 1px 0 #8b5a2b/);
	});
});

describe('picking a theme', () => {
	it('a release build (no partyCycle from HOPS) picks at random', () => {
		const rnd = vi.spyOn(Math, 'random');
		for (const [r, id] of [[0, 'disco'], [0.25, 'space'], [0.5, 'underwater'], [0.7, 'server-room'], [0.9999, 'high-seas']] as const) {
			rnd.mockReturnValueOnce(r);
			expect(pickPartyTheme().id).toBe(id);
		}
		expect(rnd).toHaveBeenCalledTimes(5);
	});

	it('a partyCycle flag that is not exactly true changes nothing', () => {
		config.set({ schemaVersion: 3, dashboards: [], partyCycle: 'yes' } as unknown as Config);
		const rnd = vi.spyOn(Math, 'random').mockReturnValue(0.5);
		expect(pickPartyTheme().id).toBe('underwater');
		expect(rnd).toHaveBeenCalled();
	});

	it("the owner's internal build (partyCycle: true) shows the next theme each party, 1 to 5 and round again", () => {
		config.set({ schemaVersion: 3, dashboards: [], partyCycle: true } as Config);
		const rnd = vi.spyOn(Math, 'random');
		const seen = Array.from({ length: 7 }, () => {
			startParty();
			endParty();
			return get(partyTheme).id;
		});
		expect(seen).toEqual(['disco', 'space', 'underwater', 'server-room', 'high-seas', 'disco', 'space']);
		expect(rnd).not.toHaveBeenCalled();
		expect(sessionStorage.getItem(PARTY_CYCLE_KEY)).toBe('1');
	});

	it('the place in the order is kept per browser tab, and a later config without the flag keeps cycling', () => {
		config.set({ schemaVersion: 3, dashboards: [], partyCycle: true } as Config);
		sessionStorage.setItem(PARTY_CYCLE_KEY, '2');
		config.set({ schemaVersion: 3, dashboards: [] } as Config);
		expect(pickPartyTheme().id).toBe('server-room');
	});

	it('with no sessionStorage the order still moves on', () => {
		config.set({ schemaVersion: 3, dashboards: [], partyCycle: true } as Config);
		vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
			throw new Error('blocked');
		});
		vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
			throw new Error('blocked');
		});
		expect([pickPartyTheme().id, pickPartyTheme().id]).toEqual(['disco', 'space']);
	});
});

describe('PartyTime', () => {
	it('shows nothing, and loads no picture, until the party starts', () => {
		const { container } = render(PartyTime);
		expect(container.querySelector('[data-testid="party-time"]')).toBeNull();
		expect(container.querySelector('img')).toBeNull();
	});

	it('is a dialog with the backdrop, the bunny, the hops, the tagline and the hint, for every theme', async () => {
		for (const t of PARTY_THEMES) {
			const { party, unmount } = await open({}, t);
			expect(party).not.toBeNull();
			expect(party!.getAttribute('role')).toBe('dialog');
			expect(party!.getAttribute('aria-label')).toBe('Party time');
			expect(party!.getAttribute('aria-modal')).toBe('true');
			expect(party!.dataset.theme).toBe(t.id);
			expect(party!.querySelector('[data-testid="party-backdrop"]')!.getAttribute('src')).toBe(t.backdrop);
			const bunny = party!.querySelector<HTMLImageElement>('[data-testid="party-bunny"]')!;
			expect(bunny.getAttribute('src')).toBe(t.bunny.anim);
			expect(bunny.getAttribute('alt')).toBe(t.bunny.alt);
			const hops = party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]');
			expect(hops.length).toBe(t.hop.at.length);
			for (const h of hops) {
				expect(h.querySelector('img')!.getAttribute('src')).toBe(t.hop.anim);
				expect(h.dataset.move).toBe(t.hop.move);
			}
			expect(party!.querySelectorAll('[data-testid="party-extra"]').length).toBe(t.extra?.at.length ?? 0);
			expect(party!.querySelector('[data-testid="party-text"]')!.textContent).toContain(t.tagline);
			expect(party!.querySelector('[data-testid="party-hint"]')!.textContent).toBe(PARTY_HINT_KEYS);
			// Every picture is the theme's own: no other theme's picture downloads.
			for (const img of party!.querySelectorAll('img')) expect(img.getAttribute('src')!.startsWith(`/party/${t.id}/`)).toBe(true);
			endParty();
			unmount();
		}
	});

	it('takes focus while open and gives it back after', async () => {
		const logo = document.createElement('a');
		logo.href = '/';
		document.body.appendChild(logo);
		logo.focus();
		const { party } = await open();
		expect(document.activeElement).toBe(party);
		endParty();
		await tick();
		expect(document.activeElement).toBe(logo);
		logo.remove();
	});

	it('Escape ends it, and the key goes no further (the editor never sees it)', async () => {
		const { party } = await open();
		const outer = vi.fn();
		window.addEventListener('keydown', outer);
		try {
			await fireEvent.keyDown(party!, { key: 'Escape' });
			expect(get(partyActive)).toBe(false);
			expect(outer).not.toHaveBeenCalled();
		} finally {
			window.removeEventListener('keydown', outer);
		}
	});

	it('other keys keep it going', async () => {
		const { party } = await open();
		await fireEvent.keyDown(party!, { key: 'a' });
		await fireEvent.keyDown(party!, { key: 'Tab' });
		expect(get(partyActive)).toBe(true);
	});

	it('a click or tap anywhere ends it', async () => {
		const { party, container } = await open();
		await fireEvent.click(party!.querySelector('[data-testid="party-bunny"]')!);
		expect(get(partyActive)).toBe(false);
		await tick();
		expect(container.querySelector('[data-testid="party-time"]')).toBeNull();
		expect(container.querySelector('img')).toBeNull(); // pictures gone with it
	});

	it('leaving edit mode ends it', async () => {
		await open();
		editMode.set(false);
		expect(get(partyActive)).toBe(false);
	});

	it('the tagline cycles every letter through its four colours, staggered, word by word', async () => {
		const t = byId('space');
		const { party } = await open({}, t);
		const words = party!.querySelectorAll<HTMLElement>('.letters > .word');
		expect(Array.from(words, (w) => Array.from(w.querySelectorAll('.ch'), (c) => c.querySelector('.c')!.textContent).join(''))).toEqual(t.tagline.split(' '));
		const letters = party!.querySelectorAll<HTMLElement>('.letters .ch');
		expect(letters.length).toBe(t.tagline.replaceAll(' ', '').length);
		expect(Array.from(letters[0].querySelectorAll<HTMLElement>('.c'), (c) => c.style.color)).toHaveLength(4);
		// The stagger counts places in the whole line: "space," starts at 3 ("In " is 0-2).
		expect(words[1].querySelector<HTMLElement>('.ch')!.style.getPropertyValue('--i')).toBe('3');
		expect(party!.querySelectorAll('.ch.flicker').length).toBe(0);
	});

	it('server room: now and then a letter flickers; never with reduced motion', async () => {
		const t = byId('server-room');
		const { party, unmount } = await open({}, t);
		expect(party!.querySelectorAll('.ch.flicker').length).toBeGreaterThanOrEqual(3);
		endParty();
		unmount();
		const still = await open({ motion: false }, t);
		expect(still.party!.querySelectorAll('.ch.flicker').length).toBe(0);
	});

	it('the flicker is gentle: soft fades, a second apart at least, and a dimmed letter still 7:1', async () => {
		const t = byId('server-room');
		expect(FLICKER_FADE_S).toBeGreaterThanOrEqual(0.4);
		// A dimmed letter is its colour at FLICKER_MIN_OPACITY over the band.
		const mix = (c: string, a: number) =>
			'#' + [1, 3, 5].map((i) => Math.round(parseInt(t.text.band.slice(i, i + 2), 16) + a * (parseInt(c.slice(i, i + 2), 16) - parseInt(t.text.band.slice(i, i + 2), 16))).toString(16).padStart(2, '0')).join('');
		for (const c of t.text.colours) expect(contrast(mix(c, FLICKER_MIN_OPACITY), t.text.band), c).toBeGreaterThanOrEqual(7);
		// The keyframes are those numbers: down by FLICKER_FADE_S, back up by twice that, in a FLICKER_PERIOD_S cycle.
		const src = readFileSync(resolve(__dirname, 'PartyTime.svelte'), 'utf8');
		expect(src).toContain(`animation: flicker ${FLICKER_PERIOD_S}s`);
		const kf = src.slice(src.indexOf('@keyframes flicker'), src.indexOf('.failed {'));
		const down = ((FLICKER_FADE_S / FLICKER_PERIOD_S) * 100).toFixed(4);
		const up = (((2 * FLICKER_FADE_S) / FLICKER_PERIOD_S) * 100).toFixed(4);
		expect(kf).toMatch(new RegExp(`${down}% \\{\\s*opacity: ${FLICKER_MIN_OPACITY};`));
		expect(kf).toContain(`${up}%,`);
		expect(kf.match(/opacity: ([0-9.]+)/g)!.map((m) => Number(m.split(': ')[1])).every((o) => o >= FLICKER_MIN_OPACITY)).toBe(true);
		// The letters take turns, evenly spread: between one dip's end and the next's start, at least a second.
		const { party } = await open({}, t);
		const delays = Array.from(party!.querySelectorAll<HTMLElement>('.ch.flicker'), (el) => Number(el.style.getPropertyValue('--fd').replace('s', '')));
		expect(delays.length).toBeLessThanOrEqual(FLICKER_MAX_LETTERS);
		const starts = delays.map((d) => (((-d % FLICKER_PERIOD_S) + FLICKER_PERIOD_S) % FLICKER_PERIOD_S)).sort((a, b) => a - b);
		const gaps = starts.map((s, k) => (k === 0 ? starts[0] + FLICKER_PERIOD_S - starts[starts.length - 1] : s - starts[k - 1]));
		for (const g of gaps) expect(g - 2 * FLICKER_FADE_S).toBeGreaterThanOrEqual(1);
	});

	it('standing still, the underwater fish stand spread out at their own places, not piled at the edge', async () => {
		const t = byId('underwater');
		const { party } = await open({ motion: false }, t);
		const lefts = Array.from(party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]'), (h) => parseFloat(h.style.left));
		expect(lefts).toEqual(t.hop.at.map((p) => p.stillX));
		const sorted = [...lefts].sort((a, b) => a - b);
		for (let k = 1; k < sorted.length; k++) expect(sorted[k] - sorted[k - 1]).toBeGreaterThanOrEqual(10);
		expect(sorted[0]).toBeGreaterThanOrEqual(10);
		expect(sorted[sorted.length - 1]).toBeLessThanOrEqual(90);
		// Moving, they swim from the left edge.
		endParty();
		const moving = await open({}, t);
		for (const h of moving.party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]')) expect(parseFloat(h.style.left)).toBe(0);
	});

	it('Escape ends it even when focus has wandered off the party', async () => {
		const other = document.createElement('button');
		document.body.appendChild(other);
		await open();
		other.focus();
		await fireEvent.keyDown(other, { key: 'Escape' });
		expect(get(partyActive)).toBe(false);
		other.remove();
	});

	it('once ended, keys reach the page again', async () => {
		await open();
		endParty();
		await tick();
		const outer = vi.fn();
		window.addEventListener('keydown', outer);
		try {
			await fireEvent.keyDown(document.body, { key: 'Escape' });
			expect(outer).toHaveBeenCalled();
		} finally {
			window.removeEventListener('keydown', outer);
		}
	});

	it('without motion: every theme shows its stills, and one fixed colour per letter', async () => {
		for (const t of PARTY_THEMES) {
			const { party, unmount } = await open({ motion: false }, t);
			expect(party!.dataset.motion).toBe('still');
			expect(party!.querySelector('[data-testid="party-bunny"]')!.getAttribute('src')).toBe(t.bunny.still);
			for (const c of party!.querySelectorAll('[data-testid="party-hop"] img')) expect(c.getAttribute('src')).toBe(t.hop.still);
			for (const c of party!.querySelectorAll('[data-testid="party-extra"] img')) expect(c.getAttribute('src')).toBe(t.extra!.still);
			for (const ch of party!.querySelectorAll('.letters .ch')) expect(ch.querySelectorAll('.c').length).toBe(1);
			endParty();
			unmount();
		}
	});

	it('on a touch-only device the hint says tap, not Escape', async () => {
		window.matchMedia = ((q: string) => ({ matches: q.includes('pointer: coarse'), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
		const { party } = await open();
		// Right from the first drawing: no keyboard wording first.
		expect(party!.querySelector('[data-testid="party-hint"]')!.textContent).toBe(PARTY_HINT_TOUCH);
		expect(party!.textContent).not.toContain('Escape');
	});

	it('a picture that fails to load says so', async () => {
		const { party } = await open();
		expect(party!.querySelector('[role="alert"]')).toBeNull();
		await fireEvent.error(party!.querySelector('[data-testid="party-bunny"]')!);
		expect(party!.querySelector('[role="alert"]')!.textContent).toMatch(/didn't load/);
	});

	it('a backdrop that fails goes, leaving the dark overlay, and says so', async () => {
		const { party } = await open({}, byId('high-seas'));
		await fireEvent.error(party!.querySelector('[data-testid="party-backdrop"]')!);
		await tick();
		expect(party!.querySelector('[data-testid="party-backdrop"]')).toBeNull();
		expect(party!.querySelector('[role="alert"]')!.textContent).toMatch(/didn't load/);
		expect(get(partyActive)).toBe(true); // the party itself goes on
	});

	it('the backdrop fades in only once it has loaded', async () => {
		const { party } = await open();
		const bd = party!.querySelector<HTMLImageElement>('[data-testid="party-backdrop"]')!;
		expect(bd.classList.contains('loaded')).toBe(false);
		await fireEvent.load(bd);
		expect(bd.classList.contains('loaded')).toBe(true);
	});

	it('never names a theme picture in the page source outside the theme list', () => {
		// Only partyThemes.ts names the pictures; the component draws whatever the theme says.
		const src = readFileSync(resolve(__dirname, 'PartyTime.svelte'), 'utf8');
		expect(src).not.toMatch(/\/party\//);
	});
});
