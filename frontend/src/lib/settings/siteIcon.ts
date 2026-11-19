import type { SiteIconAnswer } from '$lib/utils/api';
import { NO_REASON } from '$lib/utils/errors';

/**
 * Site icons (Task 89): HOPS recognises a site by its icon. The icon's internal key (its number) is
 * never shown or typed: Settings shows the picture, and Get icon reads it from the site's address.
 */

/** Said on a scan row (Diagnostics, a scan's results) whose site icon couldn't be read. */
export const SITE_ICON_UNREAD = "This site's icon couldn't be read, so it can't be recognised by its icon.";

/** Said under the picture when the address typed had a path. */
export const SITE_ICON_USED_ROOT = "HOPS uses the site's main page icon, as a scan does.";

/** A stored fingerprint's site icon picture (admin-only; loaded only when shown). */
export const fingerprintSiteIconUrl = (hash: number) => `/api/discovery/fingerprints/${hash}/site-icon`;

/** A stored picture of one of a detector's site icons. */
export const detectorSiteIconUrl = (id: string, hash: number) =>
  `/api/discovery/detectors/${id.split('/').map(encodeURIComponent).join('/')}/site-icons/${hash}`;

/** Why Get icon gave no icon, in words (what happened, then what to do); '' when it has one. */
export function siteIconProblemText(a: SiteIconAnswer): string {
  switch (a.problem) {
    case 'no-answer':
      return `Couldn't get the site's icon: no answer from that address${a.error ? ` (${a.error})` : ''}. Check the address, then click Get icon again.`;
    case 'no-icon':
      return "That site has no icon, so HOPS can't recognise it by its icon. Use a detector instead (Settings › Discovery › Detectors).";
    case 'elsewhere':
      return `That site sends visitors to another address (${a.elsewhere ?? 'another host or port'}). Type that address instead.`;
    case 'unreadable':
      return `${SITE_ICON_UNREAD.replace("This site's", "That site's")} Click Get icon again later.`;
  }
  if (typeof a.hash !== 'number') return `Couldn't get the site's icon: ${NO_REASON}`;
  return '';
}
