// Which strings may become a CSS background `url()`, and how to quote them.
import { isValidUrl } from '#lib/utils/url.ts';
import { presetUrl } from '#lib/utils/presetUrl.ts';
import { isHopsPicture } from '#lib/utils/hopsPicture.ts';

/**
 * Same-origin folders background images are served from: HOPS's presets, and the admin's own pictures by
 * fingerprint (/pictures/). HOPS's old /backgrounds/ folder isn't one: nothing names it since 3.11.
 */
const ASSET_PREFIXES = ['/presets/', '/pictures/'];

/**
 * True for an http(s) URL (passing the same check as tile URLs) or a
 * same-origin asset path under /presets/ or /pictures/. Everything else —
 * javascript:, data:, ftp:, bare hosts, protocol-relative URLs, other
 * same-origin paths such as /api/… (including via ../ tricks) — is refused.
 * Quotes, brackets and spaces are allowed: cssUrl() escapes them, so the
 * escaping (not this check) is the CSS security boundary.
 */
export function isSafeBackgroundUrl(url: unknown): url is string {
  if (typeof url !== 'string' || url === '' || url !== url.trim() || !isValidUrl(url)) return false;
  if (url.startsWith('/')) {
    if (url.startsWith('//')) return false;
    let path: string;
    try {
      path = new URL(url, 'http://same-origin.invalid').pathname;
    } catch {
      return false;
    }
    let decoded: string;
    try {
      decoded = decodeURIComponent(url);
    } catch {
      return false;
    }
    if (/(^|[/\\])\.\.([/\\]|$)/.test(decoded)) return false;
    return ASSET_PREFIXES.some((p) => url.startsWith(p) && path.startsWith(p));
  }
  try {
    const u = new URL(url);
    return u.protocol === 'http:' || u.protocol === 'https:';
  } catch {
    return false;
  }
}

/**
 * Whether a background picture may be DRAWN: a safe one (above) that is HOPS's own picture (Task 166).
 * A web address HOPS couldn't copy is safe to keep (so Retry can copy it) but is never drawn: the
 * level shows no picture (its colour), and edit mode marks it.
 */
export function isDrawableBackground(url: unknown): url is string {
  return isSafeBackgroundUrl(url) && isHopsPicture(url);
}

/**
 * A CSS `url("…")` for any string (`none` for one that isn't HOPS's own picture, Task 166: a web
 * address is never loaded): `\` and `"` are backslash-escaped and
 * control characters (incl. newlines) are percent-encoded, so the value can
 * never end the string or the declaration. A preset gets this build's version
 * (presetUrl), so a changed preset picture is never taken from an old cache.
 */
export function cssUrl(url: string): string {
  if (!isHopsPicture(url)) return 'none';
  const escaped = presetUrl(url)
    .replace(/\\/g, '\\\\')
    .replace(/"/g, '\\"')
    // eslint-disable-next-line no-control-regex
    .replace(/[\u0000-\u001f\u007f]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0'));
  return `url("${escaped}")`;
}
