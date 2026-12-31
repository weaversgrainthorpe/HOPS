import { describe, it, expect } from 'vitest';
import QRCode from 'qrcode';
import { buildQrSvg, withNameLabel, QR_ERROR_CORRECTION, LOGO_FRACTION, BACKING_FRACTION, BACKING_COLOUR } from './qrLogo';

// The dashboard QR code carries a small HOPS bunny in its centre, on a white rounded
// square, inside the generated SVG (so the download has it), at error-correction level H.

const URL_ = 'http://172.16.0.50:8080/d/home-lab';

function parse(svg: string): Document {
	return new DOMParser().parseFromString(svg, 'image/svg+xml');
}

function viewBoxSize(doc: Document): number {
	const vb = doc.documentElement.getAttribute('viewBox')!.split(/\s+/).map(Number);
	expect(vb[0]).toBe(0);
	expect(vb[1]).toBe(0);
	expect(vb[2]).toBe(vb[3]);
	return vb[2];
}

describe('buildQrSvg', () => {
	it('uses error-correction level H', async () => {
		expect(QR_ERROR_CORRECTION).toBe('H');
		const svg = await buildQrSvg(URL_);
		// Its modules are exactly the level-H code for the URL (and not the level-M one).
		const h = await QRCode.toString(URL_, { type: 'svg', width: 320, margin: 1, errorCorrectionLevel: 'H' });
		const m = await QRCode.toString(URL_, { type: 'svg', width: 320, margin: 1, errorCorrectionLevel: 'M' });
		const modules = (s: string) => parse(s).querySelector('path[stroke]')!.getAttribute('d');
		expect(modules(svg)).toBe(modules(h));
		expect(modules(svg)).not.toBe(modules(m));
	});

	it('centres the bunny, no wider than 20% of the code, on a dark rounded backing behind it', async () => {
		const doc = parse(await buildQrSvg(URL_));
		const n = viewBoxSize(doc);
		const logo = doc.querySelector('svg[data-qr-logo]')!;
		const backing = doc.querySelector('rect[data-qr-backing]')!;
		expect(logo, 'the logo is inside the QR SVG').not.toBeNull();
		expect(backing, 'the backing is inside the QR SVG').not.toBeNull();

		const box = (el: Element) => ['x', 'y', 'width', 'height'].map((a) => Number(el.getAttribute(a)));
		const [lx, ly, lw, lh] = box(logo);
		const [bx, by, bw, bh] = box(backing);
		// Centred.
		expect(lx + lw / 2).toBeCloseTo(n / 2, 6);
		expect(ly + lh / 2).toBeCloseTo(n / 2, 6);
		expect(bx + bw / 2).toBeCloseTo(n / 2, 6);
		expect(by + bh / 2).toBeCloseTo(n / 2, 6);
		// Small: the logo ≤ 20% of the width, and the backing (all it hides) ≤ 20% too, so at most 4% of the area.
		expect(lw).toBeLessThanOrEqual(0.2 * n);
		expect(lh).toBe(lw);
		expect(bw).toBeLessThanOrEqual(0.2 * n + 1e-9);
		expect(bw * bh).toBeLessThanOrEqual(0.04 * n * n + 1e-9);
		expect(LOGO_FRACTION).toBeLessThan(BACKING_FRACTION);
		// The backing is dark blue, rounded, and leaves a quiet margin round the logo.
		expect(backing.getAttribute('fill')).toBe(BACKING_COLOUR);
		expect(BACKING_COLOUR).toBe('#1e293b'); // the theme's --bg-secondary (dark HOPS blue)
		expect(Number(backing.getAttribute('rx'))).toBeGreaterThan(0);
		expect(lx).toBeGreaterThan(bx);
		expect(lx + lw).toBeLessThan(bx + bw);
		// Behind it: the backing comes before the logo in document order (painted first),
		// and both come after the modules.
		const all = Array.from(doc.querySelectorAll('*'));
		const modules = doc.querySelector('path[stroke]')!;
		expect(all.indexOf(modules)).toBeLessThan(all.indexOf(backing));
		expect(all.indexOf(backing)).toBeLessThan(all.indexOf(logo));
	});

	it('the logo is the HOPS bunny, still (no animation), with ids that cannot clash with the page', async () => {
		const svg = await buildQrSvg(URL_);
		const doc = parse(svg);
		const logo = doc.querySelector('svg[data-qr-logo]')!;
		expect(logo.getAttribute('viewBox')).toBe('0 0 64 64');
		expect(logo.querySelector('#hopsqr-bunnyGradient')).not.toBeNull();
		expect(svg).not.toMatch(/url\(#bunnyGradient\)/);
		expect(svg).not.toMatch(/<animate/);
		expect(doc.querySelector('parsererror')).toBeNull();
	});

	it('every internal reference in the logo (url(#…) and href="#…") points at one of its own prefixed ids', async () => {
		const svg = await buildQrSvg(URL_);
		const logo = parse(svg).querySelector('svg[data-qr-logo]')!;
		const ids = new Set(Array.from(logo.querySelectorAll('[id]')).map((e) => e.id));
		expect(ids.size).toBeGreaterThan(0);
		for (const id of ids) expect(id.startsWith('hopsqr-')).toBe(true);
		const markup = logo.outerHTML;
		const refs = [...markup.matchAll(/url\(#([^)]+)\)|href="#([^"]+)"/g)].map((m) => m[1] ?? m[2]);
		expect(refs.length).toBeGreaterThan(0);
		for (const r of refs) expect(ids.has(r), `#${r} is one of the logo's ids`).toBe(true);
	});

	it('the logo has exactly three hop cones', async () => {
		const logo = parse(await buildQrSvg(URL_)).querySelector('svg[data-qr-logo]')!;
		expect(logo.querySelectorAll('use[href="#hopsqr-hopcone"]').length).toBe(3);
	});

	it('the bunny stands out: its fur has at least 3:1 contrast on the blue tile (WCAG non-text)', () => {
		const lum = (hex: string) => {
			const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
				.map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
			return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
		};
		const ratio = (a: string, b: string) => {
			const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
			return (hi + 0.05) / (lo + 0.05);
		};
		// static/logo.svg: the fur runs #ffffff to #eef2f7, the tile #3b82f6 to #2563eb.
		for (const fur of ['#ffffff', '#eef2f7']) {
			for (const tile of ['#3b82f6', '#2563eb']) {
				expect(ratio(fur, tile)).toBeGreaterThanOrEqual(3);
			}
		}
		// And the backing round the tile is the dark HOPS blue.
		expect(lum(BACKING_COLOUR)).toBeLessThan(0.05);
	});
});

// A downloaded (printed) code is labelled with its dashboard's name above it.
describe('withNameLabel', () => {
	it('puts the name above the code on white, the code itself unchanged below it', async () => {
		const qr = await buildQrSvg(URL_);
		const doc = parse(withNameLabel(qr, 'Home Lab'));
		const root = doc.documentElement;
		expect(root.querySelector('parsererror')).toBeNull();
		const [, , w, h] = root.getAttribute('viewBox')!.split(' ').map(Number);
		expect(h).toBeGreaterThan(w); // room for the label on top
		const text = root.querySelector('text[data-qr-name]')!;
		expect(text.textContent).toBe('Home Lab');
		expect(text.getAttribute('text-anchor')).toBe('middle');
		const inner = root.querySelector('svg[data-qr-code]')!;
		expect(Number(inner.getAttribute('y'))).toBeGreaterThan(Number(text.getAttribute('y')));
		expect(inner.querySelector('svg[data-qr-logo]')).not.toBeNull(); // the bunny is kept
		expect(root.querySelector('rect[data-qr-label-bg]')!.getAttribute('fill')).toBe('#ffffff');
	});

	// Task 5.A4b §6: the QR code is the one {@html} in HOPS (QRCodeModal shows the picture inline). Its address is
	// only ever drawn as the code's squares, never as text or markup, so nothing a dashboard's path holds reaches the
	// page as markup.
	it('draws the address only as squares: no text, script or handler from it reaches the picture', async () => {
		const nasty = 'http://192.168.1.10:8080/<script>alert(1)</script>"onload="alert(2)';
		const qr = await buildQrSvg(nasty);
		expect(qr).not.toContain('<script');
		expect(qr).not.toContain('alert(');
		expect(qr).not.toContain('onload');
		const doc = parse(qr);
		expect(doc.documentElement.querySelector('parsererror')).toBeNull();
		expect(doc.documentElement.querySelectorAll('script, foreignObject, text, a').length).toBe(0);
		for (const el of Array.from(doc.documentElement.querySelectorAll('*'))) {
			for (const attr of Array.from(el.attributes)) {
				expect(attr.name.toLowerCase().startsWith('on')).toBe(false);
			}
		}
	});

	it('escapes the name (it is text, never markup)', async () => {
		const qr = await buildQrSvg(URL_);
		const doc = parse(withNameLabel(qr, '<script>&"x"</script>'));
		expect(doc.documentElement.querySelector('parsererror')).toBeNull();
		expect(doc.documentElement.querySelector('script')).toBeNull();
		expect(doc.documentElement.querySelector('text[data-qr-name]')!.textContent).toBe('<script>&"x"</script>');
	});

	it('shrinks a long name to fit the code width', async () => {
		const qr = await buildQrSvg(URL_);
		const size = (name: string) =>
			Number(parse(withNameLabel(qr, name)).documentElement.querySelector('text[data-qr-name]')!.getAttribute('font-size'));
		expect(size('A very long dashboard name for the downstairs wall tablet')).toBeLessThan(size('Home'));
	});

	// Task 9.31 (A31-5) and 9.31b (R31-2): the font is the reader's. Each name with its width in ems, measured in the
	// widest of the usual ones (DejaVu Sans Bold; Chinese letters are 1em in any font): it fits there, so it fits in
	// the narrower ones, and it is never stretched or squeezed (no textLength).
	it('a name of any length and any script fits the code width, in its natural shape', async () => {
		const qr = await buildQrSvg(URL_);
		const label = (name: string) => {
			const root = parse(withNameLabel(qr, name)).documentElement;
			const text = root.querySelector('text[data-qr-name]')!;
			const width = Number(root.getAttribute('viewBox')!.split(' ')[2]);
			expect(text.hasAttribute('textLength'), name).toBe(false);
			return Number(text.getAttribute('font-size')) / width;
		};
		const ems: Record<string, number> = {
			'HOME NETWORK DASHBOARD': 16.88, 'MEDIA AND DOWNLOADS': 14.16, 'MEDIA SERVER': 8.4, WWWWWWWWW: 9.93,
			'Home network and servers': 15.21, 'Modem backup': 8.54, 'Homework hub': 8.5, 'Living room lights': 10.19,
			'Little utilities': 7.62, 'Домашняя сеть': 8.94, 'הבית והמשפחה של': 8.88, '家庭网络服务器面板': 9,
			// Tamil's vowel signs stand beside the letter, with room of their own (DejaVu has no Tamil: FreeSerif Bold).
			'வீட்டு ஊடக சேவையகம்': 9.81
		};
		for (const [name, wide] of Object.entries(ems)) {
			expect(label(name) * wide, name).toBeLessThan(0.98);
			expect(label(name) * wide, `${name}: not needlessly small`).toBeGreaterThan(0.7);
		}
		// A short name has the full size, whatever it is made of: a family emoji is one picture, not 3.
		for (const name of ['Home', 'HOME', 'Living room', 'Kids \u{1F468}\u200D\u{1F469}\u200D\u{1F467}']) expect(label(name), name).toBeCloseTo(0.12);
		// A letter of another script counts as a small letter does, not as a Chinese one.
		expect(label('הביתוהמשפחהשלי')).toBeCloseTo(label('aaaaaaaaaaaaaa'));
	});
});
