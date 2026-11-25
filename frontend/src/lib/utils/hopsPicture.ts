// Task 166 (owner, NE17): every picture HOPS draws (an icon, a background) is HOPS's own copy. A
// picture HOPS couldn't copy keeps its web address only as text, so Retry can try the copy again: the
// address is NEVER put where the browser would load it (an <img src>, a CSS url(), a preload). In its
// place an icon shows HOPS's generic icon and a background shows no picture. The one exception is an
// address the admin gives to download FROM (From address): the HOPS server fetches that, and the page
// only ever shows the copy it sent back (a data: picture).

/**
 * Whether a stored picture is one HOPS serves itself, so it may be drawn: a path on HOPS
 * ("/icons/…", "/api/icons/dashboard/…", "/backgrounds/…", "/presets/…", never "//host"), or a picture
 * already inside the page (data:image/…, such as a From address preview or a discovered page icon).
 * Anything else (a web address on another site above all) is never drawn.
 */
export function isHopsPicture(url: unknown): url is string {
	if (typeof url !== 'string') return false;
	// The browser's address parser drops tabs and line breaks ("/\t/host" is "//host"): so does this.
	const s = url.replace(/[\t\n\r]/g, '').trim();
	if (s.startsWith('/')) return !s.startsWith('//') && !s.startsWith('/\\');
	return /^data:image\//i.test(s);
}

/** Whether a stored picture is a web address on another site (one HOPS couldn't copy yet). */
export function isWebPictureAddress(url: unknown): boolean {
	return typeof url === 'string' && /^https?:\/\//i.test(url.trim());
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
