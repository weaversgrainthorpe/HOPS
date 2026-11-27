// Task 166 (owner, NE17): every picture HOPS draws (an icon, a background) is HOPS's own copy. A
// picture at an outside address is never kept by HOPS (Task 195: copied in or removed when old data
// arrives); one put in by hand is NEVER put where the browser would load it (an <img src>, a CSS url(), a preload). In its
// place an icon shows HOPS's generic icon and a background shows no picture. The one exception is an
// address the admin gives to download FROM (From address): the HOPS server fetches that, and the page
// only ever shows the copy it sent back (a data: picture).

/**
 * An address as a browser reads it (the WHATWG URL rule; the server's cleanAddr does exactly the same):
 * tabs and line breaks dropped anywhere ("/\t/host" is "//host"), and U+0000–U+0020 dropped at both ends.
 * Nothing else is trimmed: U+FEFF and U+0085 are kept, as a browser keeps them (never String.trim()).
 */
export function cleanAddress(url: string): string {
	// eslint-disable-next-line no-control-regex
	return url.replace(/[\t\n\r]/g, '').replace(/^[\u0000-\u0020]+|[\u0000-\u0020]+$/g, '');
}

/**
 * Whether a stored picture is one HOPS serves itself, so it may be drawn: a path on HOPS
 * ("/icons/…", "/api/icons/dashboard/…", "/backgrounds/…", "/presets/…", never "//host"), or a picture
 * already inside the page (data:image/…, such as a From address preview or a discovered page icon).
 * Anything else (a web address on another site above all) is never drawn.
 */
export function isHopsPicture(url: unknown): url is string {
	if (typeof url !== 'string') return false;
	const s = cleanAddress(url);
	if (s.startsWith('/')) return !s.startsWith('//') && !s.startsWith('/\\');
	return /^data:image\//i.test(s);
}

/**
 * Whether a stored picture points outside HOPS (Task 195; the server's isOutsidePicture): written with a
 * scheme other than a picture inside the page (http:, HTTPS:, https:host, javascript:, …), or starting
 * like a host (//host, /\host). HOPS copies these in or removes them when old data arrives; one left was
 * put in by hand, and a save refuses it.
 */
export function isOutsidePicture(url: unknown): boolean {
	if (typeof url !== 'string') return false;
	const s = cleanAddress(url);
	if (s === '') return false;
	if (/^(\/\/|\/\\|\\\\|\\\/)/.test(s)) return true;
	return /^[A-Za-z][A-Za-z0-9+.-]*:/.test(s) && !/^data:image\//i.test(s);
}

/**
 * HOPS's generic icon (the one a tile with no icon shows, mdi:application), as a picture inside the
 * page: drawn in place of an icon that isn't HOPS's own copy. A mid grey that reads on light and dark.
 */
export const GENERIC_ICON_PICTURE =
	'data:image/svg+xml,' +
	encodeURIComponent(
		'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#8a8f98" d="M21 2H3c-1.1 0-2 .9-2 2v16c0 1.1.9 2 2 2h18c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2m0 5H3V4h18z"/></svg>'
	);
