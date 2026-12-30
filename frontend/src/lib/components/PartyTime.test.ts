import { describe, it, expect, afterEach, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { readFileSync, existsSync } from 'node:fs';
import { resolve } from 'node:path';
import PartyTime, { PARTY_HINT_KEYS, PARTY_HINT_TOUCH, FLICKER_PERIOD_S, FLICKER_FADE_S, FLICKER_MIN_OPACITY, FLICKER_MAX_LETTERS } from './PartyTime.svelte';
import { PARTY_THEMES, themePictures, areaOnScreen, besideArea, pieceBase, BACKDROP_W, BACKDROP_H, CROSSING_MOVES, type PartyTheme } from './partyThemes';
import { partyActive, partyTheme, startParty, endParty, pickPartyTheme, resetPartyCycleForTests, PARTY_CYCLE_KEY } from '#lib/stores/easterEggs.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { config } from '#lib/stores/config.ts';
import type { Config } from '#lib/types/index.ts';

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
			['disco', 'Party Time! They are playing our song: "At the HOP"'],
			['space', 'In space, no one can hear you HOP.'],
			['underwater', 'HOP in. The water’s lovely'],
			['server-room', 'Have you tried HOPping it off and on again?'],
			['high-seas', 'All HOPS on deck!']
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
			// Never two pieces in step (a convoy shares one crossing, each at its own place in the line).
			expect(new Set(t.hop.at.map((p) => `${p.phase}/${p.behind ?? ''}`)).size, t.id).toBe(t.hop.at.length);
		}
		// The underwater fronds wave along the sea floor.
		const fronds = byId('underwater').extra!;
		expect(fronds.at.length).toBeGreaterThanOrEqual(4);
		for (const p of fronds.at) expect(p.fromBottom).toBe(true);
	});

	it('the disco cones stay overhead in the top third, in varied sizes, either side of the ball', () => {
		const cones = byId('disco').hop.at;
		expect(cones.length).toBeGreaterThanOrEqual(5);
		for (const c of cones) expect(c.y).toBeLessThan(33);
		expect(new Set(cones.map((c) => c.s)).size).toBeGreaterThanOrEqual(5);
		expect(cones.filter((c) => c.side === 'left').length).toBeGreaterThanOrEqual(2);
		expect(cones.filter((c) => c.side === 'right').length).toBeGreaterThanOrEqual(2);
	});

	it('the backdrops are the size the keep-clear geometry assumes', () => {
		// A WebP's size from its header: a plain lossy one (VP8) keeps 14-bit width and height at bytes
		// 26 and 28; an extended one (VP8X) keeps 24-bit width-1 and height-1 at bytes 24 and 27.
		for (const t of PARTY_THEMES) {
			const b = readFileSync(resolve(__dirname, '../../../static', t.backdrop.slice(1)));
			const kind = b.toString('ascii', 12, 16);
			const size = kind === 'VP8X' ? [b.readUIntLE(24, 3) + 1, b.readUIntLE(27, 3) + 1] : [b.readUInt16LE(26) & 0x3fff, b.readUInt16LE(28) & 0x3fff];
			expect(kind, t.id).toMatch(/^VP8[X ]$/);
			expect(size, t.id).toEqual([BACKDROP_W, BACKDROP_H]);
		}
	});

	it('no disco cone ever overlaps the mirror ball, at any point of its swing, at any screen size', () => {
		const t = byId('disco');
		const ball = t.keepClear!;
		// The ball: the middle fifth of the backdrop, its top 35 % (1-disco.png); the keep-clear covers it.
		expect(ball.x0).toBeLessThanOrEqual(0.4);
		expect(ball.x1).toBeGreaterThanOrEqual(0.6);
		expect(ball.y0).toBe(0);
		expect(ball.y1).toBeGreaterThanOrEqual(0.35);
		// The swing in PartyTime.svelte (move-bob): about 50 % 10 %, -7 to 7 degrees, dropping 0 to 12 %.
		const src = readFileSync(resolve(__dirname, 'PartyTime.svelte'), 'utf8');
		const bob = src.slice(src.indexOf('@keyframes move-bob'), src.indexOf('}\n  }', src.indexOf('@keyframes move-bob')));
		expect(bob).toContain('translateY(0) rotate(-7deg)');
		expect(bob).toContain('translateY(12%) rotate(7deg)');
		expect(src).toMatch(/\[data-move='bob'\] img \{\s*transform-origin: 50% 10%;/);
		// What a cone picture draws (its non-see-through part, measured on hop-still.webp, 320 px):
		// x 78-242, y 30-290.
		const drawn = { x0: 78 / 320, x1: 242 / 320, y0: 30 / 320, y1: 290 / 320 };
		const screens = [
			[320, 568], [360, 740], [390, 844], [412, 915], [300, 1000], [600, 1000], [768, 1024], [1024, 768],
			[1024, 400], [1280, 800], [1366, 768], [1440, 900], [1920, 1080], [2560, 1080], [3440, 1440], [800, 300]
		];
		for (const [vw, vh] of screens) {
			const r = areaOnScreen(ball, vw, vh);
			for (const c of t.hop.at) {
				const b = besideArea(c, ball, vw, vh);
				const w = b.width;
				expect(w, `${vw}x${vh} cone big enough to see`).toBeGreaterThanOrEqual(24);
				expect(w, `${vw}x${vh} never bigger than asked`).toBeLessThanOrEqual(pieceBase(vw, vh) * c.s + 0.001);
				// Every corner of the drawn part, at every point of the swing.
				for (let deg = -7; deg <= 7; deg += 0.5) {
					for (const drop of [0, 0.06, 0.12]) {
						const a = (deg * Math.PI) / 180;
						const pts = [
							[drawn.x0, drawn.y0], [drawn.x1, drawn.y0], [drawn.x0, drawn.y1], [drawn.x1, drawn.y1]
						].map(([fx, fy]) => {
							const dx = (fx - 0.5) * w;
							const dy = (fy - 0.1) * w;
							return [b.left + dx * Math.cos(a) - dy * Math.sin(a), b.top + 0.1 * w + dx * Math.sin(a) + dy * Math.cos(a) + drop * w];
						});
						const xs = pts.map((q) => q[0]);
						const ys = pts.map((q) => q[1]);
						const [l, rr, tp, bt] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
						const overlaps = l < r.right && rr > r.left && tp < r.bottom && bt > r.top;
						expect(overlaps, `${vw}x${vh} cone ${c.side} ${c.x} at ${deg} deg`).toBe(false);
						// And on the screen, side to side.
						expect(l, `${vw}x${vh}`).toBeGreaterThanOrEqual(0);
						expect(rr, `${vw}x${vh}`).toBeLessThanOrEqual(vw);
					}
				}
				// On its own side of the ball.
				expect(c.side === 'left' ? b.left < vw / 2 : b.left > vw / 2, `${vw}x${vh}`).toBe(true);
			}
		}
	});

	it('every text colour of every theme is at least 7:1 on its band', () => {
		for (const t of PARTY_THEMES) {
			for (const c of [...t.text.colours, t.text.hint]) expect(contrast(c, t.text.band), `${t.id} ${c}`).toBeGreaterThanOrEqual(7);
			expect(lum(t.text.band), `${t.id} band is dark`).toBeLessThan(0.02);
		}
	});

	it('space: two clearly different metals, silver-white and a cool cyan-steel', () => {
		const c = byId('space').text.colours;
		const rgb = (h: string) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
		const [silver, cyan] = [rgb(c[0]), rgb(c[2])];
		// Silver-white: near white, near grey. Cyan-steel: blue and green well above red.
		expect(Math.min(...silver)).toBeGreaterThanOrEqual(230);
		expect(Math.max(...silver) - Math.min(...silver)).toBeLessThanOrEqual(12);
		expect(cyan[2] - cyan[0]).toBeGreaterThanOrEqual(100);
		expect(cyan[1] - cyan[0]).toBeGreaterThanOrEqual(80);
		// The change is easy to see: far apart (the old pair was 71 apart), each held for two seconds.
		expect(Math.hypot(...silver.map((v, i) => v - cyan[i]))).toBeGreaterThanOrEqual(140);
		expect(c).toEqual([c[0], c[0], c[2], c[2]]);
		// Still 7:1 or more on the band, both of them.
		for (const x of new Set(c)) expect(contrast(x, byId('space').text.band), x).toBeGreaterThanOrEqual(7);
	});

	it('underwater: hop fish swim both ways, at their own speeds and depths', () => {
		const fish = byId('underwater').hop;
		expect(fish.move).toBe('swim');
		expect(fish.at.filter((p) => p.back).length).toBeGreaterThanOrEqual(2);
		expect(fish.at.filter((p) => !p.back).length).toBeGreaterThanOrEqual(2);
		expect(new Set(fish.at.map((p) => p.dur)).size).toBe(fish.at.length);
		expect(new Set(fish.at.map((p) => p.y)).size).toBe(fish.at.length);
	});

	it('server room: the hop servers hop across the floor as a convoy, one after another', () => {
		const servers = byId('server-room').hop;
		expect(servers.move).toBe('convoy');
		expect(servers.at.length).toBeGreaterThanOrEqual(3);
		// One line: the same lane, crossing and timing, each one place further back.
		expect(new Set(servers.at.map((p) => `${p.y}/${p.dur}/${p.phase}/${p.s}/${p.fromBottom}`)).size).toBe(1);
		expect(servers.at.map((p) => p.behind)).toEqual(servers.at.map((_, i) => i));
		// On the floor, under the band and the bunny.
		for (const p of servers.at) expect(p.fromBottom && p.y <= 3).toBe(true);
	});

	it('high seas: bottles drift across, near and far, at their own sizes and speeds', () => {
		const bottles = byId('high-seas').hop;
		expect(bottles.move).toBe('drift');
		expect(bottles.at.length).toBeGreaterThanOrEqual(4);
		expect(new Set(bottles.at.map((p) => p.s)).size).toBe(bottles.at.length);
		expect(new Set(bottles.at.map((p) => p.dur)).size).toBe(bottles.at.length);
		// Far out: small, on the horizon. Close by: bigger, low in front.
		expect(bottles.at.some((p) => !p.fromBottom && p.s <= 0.6)).toBe(true);
		expect(bottles.at.some((p) => p.fromBottom && p.s >= 1.2)).toBe(true);
	});

	it('every theme gives its hops something to do', () => {
		expect(Object.fromEntries(PARTY_THEMES.map((t) => [t.id, t.hop.move]))).toEqual({
			disco: 'bob',
			space: 'float',
			underwater: 'swim',
			'server-room': 'convoy',
			'high-seas': 'drift'
		});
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
		config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], partyCycle: 'yes' } as unknown as Config);
		const rnd = vi.spyOn(Math, 'random').mockReturnValue(0.5);
		expect(pickPartyTheme().id).toBe('underwater');
		expect(rnd).toHaveBeenCalled();
	});

	it("the owner's internal build (partyCycle: true) shows the next theme each party, 1 to 5 and round again", () => {
		config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], partyCycle: true } as Config);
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
		config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], partyCycle: true } as Config);
		sessionStorage.setItem(PARTY_CYCLE_KEY, '2');
		config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] } as Config);
		expect(pickPartyTheme().id).toBe('server-room');
	});

	it('with no sessionStorage the order still moves on', () => {
		config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], partyCycle: true } as Config);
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
		const words = party!.querySelectorAll<HTMLElement>('.letters .word');
		expect(Array.from(words, (w) => Array.from(w.querySelectorAll('.ch'), (c) => c.querySelector('.c')!.textContent).join(''))).toEqual(t.tagline.split(' '));
		const letters = party!.querySelectorAll<HTMLElement>('.letters .ch');
		expect(letters.length).toBe(t.tagline.replaceAll(' ', '').length);
		expect(Array.from(letters[0].querySelectorAll<HTMLElement>('.c'), (c) => c.style.color)).toHaveLength(4);
		// The stagger counts places in the whole line: "space," starts at 3 ("In " is 0-2).
		expect(words[1].querySelector<HTMLElement>('.ch')!.style.getPropertyValue('--i')).toBe('3');
		expect(party!.querySelectorAll('.ch.flicker').length).toBe(0);
	});

	it('disco: the long line keeps its colon and quote marks with their words, every letter in the wave', async () => {
		const t = byId('disco');
		const { party } = await open({}, t);
		const words = party!.querySelectorAll<HTMLElement>('.letters .word');
		const drawn = Array.from(words, (w) => Array.from(w.querySelectorAll('.ch'), (c) => c.querySelector('.c')!.textContent).join(''));
		expect(drawn).toEqual(['Party', 'Time!', 'They', 'are', 'playing', 'our', 'song:', '"At', 'the', 'HOP"']);
		// The song's name, in its quote marks, is one group that never breaks across rows; every other
		// word is a group of its own.
		const groups = Array.from(party!.querySelectorAll<HTMLElement>('.letters > .phrase'), (g) => g.querySelectorAll('.word').length);
		expect(groups).toEqual([1, 1, 1, 1, 1, 1, 1, 3]);
		expect(party!.querySelectorAll('.letters .ch').length).toBe(t.tagline.replaceAll(' ', '').length);
		// The stagger still counts places in the whole line: the opening quote mark starts at 39.
		expect(words[7].querySelector<HTMLElement>('.ch')!.style.getPropertyValue('--i')).toBe(String(t.tagline.indexOf('"')));
		expect(t.tagline.indexOf('"')).toBe(39);
		// A screen reader hears the line once, whole.
		expect(party!.querySelector('[data-testid="party-text"] .sr-only')!.textContent).toBe(t.tagline);
	});

	it('a one-word quote is a group of its own, and a quote mark never closed leaves its words free to wrap', async () => {
		const groupsOf = async (tagline: string) => {
			const { party, unmount } = await open({}, { ...byId('space'), tagline });
			const got = Array.from(party!.querySelectorAll<HTMLElement>('.letters > .phrase'), (g) => g.querySelectorAll('.word').length);
			unmount();
			return got;
		};
		expect(await groupsOf('Say "hi" now')).toEqual([1, 1, 1]);
		expect(await groupsOf('A "b c" d')).toEqual([1, 2, 1]);
		expect(await groupsOf('A "b c d')).toEqual([1, 1, 1, 1]);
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

	it('standing still, the fish, servers and bottles stand spread out at their own places, not piled at the edge', async () => {
		for (const t of PARTY_THEMES.filter((x) => CROSSING_MOVES.includes(x.hop.move))) {
			const { party, unmount } = await open({ motion: false }, t);
			const lefts = Array.from(party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]'), (h) => parseFloat(h.style.left));
			expect(lefts, t.id).toEqual(t.hop.at.map((p) => p.stillX));
			const sorted = [...lefts].sort((a, b) => a - b);
			for (let k = 1; k < sorted.length; k++) expect(sorted[k] - sorted[k - 1], t.id).toBeGreaterThanOrEqual(10);
			expect(sorted[0], t.id).toBeGreaterThanOrEqual(10);
			expect(sorted[sorted.length - 1], t.id).toBeLessThanOrEqual(90);
			endParty();
			unmount();
			// Moving, they cross from just off the screen edge (the crossing does the rest).
			const moving = await open({}, t);
			for (const h of moving.party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]')) {
				expect(parseFloat(h.style.left), t.id).toBe(0);
				expect(h.dataset.move, t.id).toBe(t.hop.move);
			}
			endParty();
			moving.unmount();
		}
	});

	it('the fish swim both ways: a fish going back is drawn mirrored', async () => {
		const t = byId('underwater');
		const { party } = await open({}, t);
		const dirs = Array.from(party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]'), (h) => h.dataset.dir);
		expect(dirs).toEqual(t.hop.at.map((p) => (p.back ? 'back' : 'on')));
		expect(new Set(dirs)).toEqual(new Set(['back', 'on']));
		const src = readFileSync(resolve(__dirname, 'PartyTime.svelte'), 'utf8');
		expect(src).toMatch(/\.piece\[data-dir='back'\] \{\s*animation-name: move-cross-back;/);
		expect(src).toMatch(/\.piece\[data-dir='back'\] img \{\s*scale: -1 1;/);
	});

	it('the convoy moves as one line: each server knows its place, and the line leaves before it comes round', async () => {
		const t = byId('server-room');
		const { party } = await open({}, t);
		const hops = Array.from(party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]'));
		const n = hops.length;
		expect(hops.map((h) => [h.style.getPropertyValue('--behind'), h.style.getPropertyValue('--ahead')])).toEqual(
			hops.map((_, i) => [String(i), String(n - 1 - i)])
		);
	});

	it('the servers and bottles move, and with reduced motion nothing moves at all', async () => {
		const src = readFileSync(resolve(__dirname, 'PartyTime.svelte'), 'utf8');
		// Moving: the piece crosses, and its picture hops (servers) or bobs and tips (bottles).
		expect(src).toMatch(/\.piece\[data-move='convoy'\],\s*\.piece\[data-move='drift'\] \{\s*translate: none;\s*animation: move-cross /);
		expect(src).toMatch(/\[data-move='convoy'\] img \{[^}]*animation: move-hop /);
		expect(src).toMatch(/\[data-move='drift'\] img \{[^}]*animation: move-rock /);
		// Still: every piece and picture stops (the piece's own crossing too).
		const still = src.slice(src.indexOf('/* Reduced motion, or Animations off'));
		expect(still).toMatch(/\.party\.still,\s*\.party\.still \.piece,\s*\.party\.still img,[^{]*\{\s*animation: none;/);
		for (const id of ['server-room', 'high-seas'] as const) {
			const { party, unmount } = await open({ motion: false }, byId(id));
			expect(party!.dataset.motion).toBe('still');
			expect(party!.classList.contains('still')).toBe(true);
			for (const img of party!.querySelectorAll('[data-testid="party-hop"] img')) expect(img.getAttribute('src')).toBe(byId(id).hop.still);
			endParty();
			unmount();
		}
	});

	it('the hops pass behind the bunny and the tagline band, never over them', async () => {
		for (const t of PARTY_THEMES) {
			const { party, unmount } = await open({}, t);
			const stage = party!.querySelector('.stage')!;
			for (const layer of party!.querySelectorAll('.layer')) {
				// Drawn earlier, so the stage (bunny and band) is painted over them.
				expect(layer.compareDocumentPosition(stage) & Node.DOCUMENT_POSITION_FOLLOWING, t.id).toBeTruthy();
			}
			endParty();
			unmount();
		}
		const src = readFileSync(resolve(__dirname, 'PartyTime.svelte'), 'utf8');
		expect(src).not.toMatch(/z-index: [0-9]/);
	});

	it('the disco cones are drawn where the keep-clear layout puts them', async () => {
		const t = byId('disco');
		const { party } = await open({}, t);
		// jsdom lays nothing out (the party measures 0), so the window's size stands in.
		const [vw, vh] = [party!.clientWidth || window.innerWidth, party!.clientHeight || window.innerHeight];
		const hops = Array.from(party!.querySelectorAll<HTMLElement>('[data-testid="party-hop"]'));
		hops.forEach((h, i) => {
			const b = besideArea(t.hop.at[i], t.keepClear!, vw, vh);
			expect(parseFloat(h.style.left)).toBeCloseTo(b.left, 0);
			expect(parseFloat(h.style.top)).toBeCloseTo(b.top, 0);
			expect(parseFloat(h.style.width)).toBeCloseTo(b.width, 0);
		});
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
