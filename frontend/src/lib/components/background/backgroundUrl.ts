// Which strings may become a CSS background `url()`, and how to quote them.
import { presetUrl } from '#lib/utils/presetUrl.ts';
import { isHopsPicture } from '#lib/utils/hopsPicture.ts';

/**
 * Same-origin folders background images are served from: HOPS's presets, and the admin's own pictures by
 * fingerprint (/pictures/). HOPS's old /backgrounds/ folder isn't one: nothing names it since 3.11.
 */
const ASSET_PREFIXES = ['/presets/', '/pictures/'];

/**
 * Whether a background's picture may be drawn: a same-origin asset path under /presets/ or /pictures/, the only
 * addresses HOPS sends. Everything else — a web address, javascript:, data:, other same-origin paths such as /api/…
 * (including via ../ tricks) — is refused. Quotes, brackets and spaces are allowed: cssUrl() escapes them, so the
 * escaping (not this check) is the CSS security boundary.
 */
export function isSafeBackgroundUrl(url: unknown): url is string {
  if (typeof url !== 'string' || url !== url.trim()) return false;
  let path: string;
  let decoded: string;
  try {
    path = new URL(url, 'http://same-origin.invalid').pathname;
    decoded = decodeURIComponent(url);
  } catch {
    return false;
  }
  if (/(^|[/\\])\.\.([/\\]|$)/.test(decoded)) return false;
  return ASSET_PREFIXES.some((p) => url.startsWith(p) && path.startsWith(p));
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
