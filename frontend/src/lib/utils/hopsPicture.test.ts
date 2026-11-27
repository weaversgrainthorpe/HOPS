import { describe, it, expect } from 'vitest';
import { isHopsPicture, isOutsidePicture } from './hopsPicture';
import { isDrawableBackground, isSafeBackgroundUrl } from '$lib/components/background/backgroundUrl';

// Task 166 (owner, NE17): only HOPS's own pictures are ever drawn.
describe('isHopsPicture', () => {
	it('is a path on HOPS or a picture inside the page', () => {
		for (const u of ['/icons/a.png', '/api/icons/dashboard/x.svg', '/backgrounds/b.jpg', '/presets/p.jpg', 'data:image/png;base64,AA', ' /icons/a.png ']) {
			expect(isHopsPicture(u)).toBe(true);
		}
	});
	it('is never another site', () => {
		for (const u of ['https://example.com/a.png', 'http://192.0.2.1/a.png', '//example.com/a.png', '/\\example.com/a.png', '/\t/evil.example/x.png', '/\n/evil.example/x.png', '\r//evil.example/x.png', 'data:text/html,x', 'javascript:x', 'icons/a.png', '', null, undefined, 3]) {
			expect(isHopsPicture(u)).toBe(false);
		}
	});
	// Task 195: every form an outside address is written in is outside (the server's rule); HOPS's own
	// paths, relative ones and pictures inside the page are not.
	it('spots an outside picture in every form', () => {
		for (const u of [' HTTPS://example.com/a.png', '//example.com/a.png', 'https:\\\\example.com\\a.png', 'https:example.com/a.png', '/\\example.com/a.png', 'ftp://example.com/a', 'javascript:x', 'data:text/html,x']) {
			expect(isOutsidePicture(u), u).toBe(true);
		}
		for (const u of ['/icons/a.png', 'icons/a.png', 'data:image/png;base64,AA', '', null]) {
			expect(isOutsidePicture(u), String(u)).toBe(false);
		}
	});
	it('a web-address background is never drawn', () => {
		expect(isSafeBackgroundUrl('https://example.com/a.jpg')).toBe(true);
		expect(isDrawableBackground('https://example.com/a.jpg')).toBe(false);
		expect(isDrawableBackground('/backgrounds/a.jpg')).toBe(true);
	});
});
