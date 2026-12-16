import { describe, it, expect } from 'vitest';
import { isHopsPicture, isOutsidePicture, cleanAddress } from './hopsPicture';
import { isDrawableBackground, isSafeBackgroundUrl } from '$lib/components/background/backgroundUrl';

// Task 166 (owner, NE17): only HOPS's own pictures are ever drawn.
describe('isHopsPicture', () => {
	it('is a path on HOPS or a picture inside the page', () => {
		for (const u of ['/pictures/a.png', '/api/icons/dashboard/x.svg', '/pictures/b.jpg', '/presets/p.jpg', 'data:image/png;base64,AA', ' /pictures/a.png ']) {
			expect(isHopsPicture(u)).toBe(true);
		}
	});
	it('is never another site', () => {
		for (const u of ['https://example.com/a.png', 'http://192.0.2.1/a.png', '//example.com/a.png', '/\\example.com/a.png', '/\t/evil.example/x.png', '/\n/evil.example/x.png', '\r//evil.example/x.png', 'data:text/html,x', 'javascript:x', 'pictures/a.png', '', null, undefined, 3]) {
			expect(isHopsPicture(u)).toBe(false);
		}
	});
	// Task 195: every form an outside address is written in is outside (the server's rule); HOPS's own
	// paths, relative ones and pictures inside the page are not.
	it('spots an outside picture in every form', () => {
		for (const u of [' HTTPS://example.com/a.png', '//example.com/a.png', 'https:\\\\example.com\\a.png', 'https:example.com/a.png', '/\\example.com/a.png', 'ftp://example.com/a', 'javascript:x', 'data:text/html,x']) {
			expect(isOutsidePicture(u), u).toBe(true);
		}
		for (const u of ['/pictures/a.png', 'pictures/a.png', 'data:image/png;base64,AA', '', null]) {
			expect(isOutsidePicture(u), String(u)).toBe(false);
		}
	});
	// Review F5: read as a browser reads it, the same as the server's cleanAddr: U+0000–U+0020 dropped at the
	// ends, U+FEFF and U+0085 kept.
	it('drops leading and trailing U+0000–U+0020, and only those', () => {
		for (const u of ['\u0001https://evil.example/x.jpg', '\u001fhttps://evil.example/x.jpg\u0000', '\u000b//evil.example/x.jpg']) {
			expect(isOutsidePicture(u), JSON.stringify(u)).toBe(true);
		}
		expect(isOutsidePicture('\u0001/pictures/a.png\u0002')).toBe(false);
		expect(isHopsPicture('\u0001/pictures/a.png\u0002')).toBe(true);
		expect(cleanAddress('\ufeffx')).toBe('\ufeffx');
		expect(cleanAddress('\u0085x')).toBe('\u0085x');
	});
	it('a web-address background is never drawn', () => {
		expect(isSafeBackgroundUrl('https://example.com/a.jpg')).toBe(true);
		expect(isDrawableBackground('https://example.com/a.jpg')).toBe(false);
		expect(isDrawableBackground('/pictures/a.jpg')).toBe(true);
		// HOPS's old backgrounds folder (Task 3.12 b9): nothing names it since 3.11, so it is never drawn.
		expect(isDrawableBackground('/backgrounds/a.jpg')).toBe(false);
	});
});
