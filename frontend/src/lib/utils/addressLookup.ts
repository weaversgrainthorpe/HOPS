import { errorReasonInline } from '$lib/utils/errors';
/**
 * The tile dialog's "fill in Name and Icon from the Address" (batch T). The server looks the address
 * up (POST /api/lookup); this module decides what the dialog does with the answer:
 *
 * - It never overwrites what the admin typed or picked. Name is filled only when it is empty or still
 *   holds HOPS's previous suggestion; the icon likewise (a recognised app's icon, or a shipped icon
 *   named after a public site such as google.com).
 * - It always says what happened, in a status line under the Address: never silent, and "couldn't
 *   reach" is never mixed up with "reached, nothing recognised".
 */

/**
 * Where the name came from, in the one name order of every "new tile from an address" route: a
 * recognised app, the page's title, a host name (the address's DNS name, its reverse-DNS name or a
 * certificate name), and only then the address itself.
 */
export type NameSource = 'app' | 'title' | 'host' | 'address';

/** The server's answer (backend discovery.LookupResult). */
export interface LookupResult {
  host: string;
  reached: boolean;
  name?: string;
  nameSource?: NameSource;
  /** For a host name: the full DNS name it was made from ("nas.home.lan" for "Nas"). */
  nameDetail?: string;
  app?: string;
  icon?: string;
  iconUrl?: string;
  /**
   * Where the icon came from: a recognised app's, an app recognised only by how its favicon looks
   * ('looks': less sure than a detector), a shipped icon named after a public site, or the page's own
   * (a data: address, saved to the icon library when the tile is made).
   */
  iconSource?: 'app' | 'looks' | 'site' | 'page';
  /**
   * What comparing the page's favicon with HOPS's icons found (backend discovery.Looks*); absent when
   * a detector or icon fingerprint recognised the app first.
   */
  iconCheck?: IconCheck;
  error?: string;
  warnings?: string[];
}

/** What comparing a favicon with the icons HOPS ships found (the scan's rows carry it as rawFingerprint.icon_looks). */
export type IconCheck = 'matched' | 'no-match' | 'unreadable' | 'unfetched' | 'no-icon' | 'unavailable';

/** The words for an app recognised only by how its favicon looks (the lookup line and Discovery's rows). */
export const MATCHED_BY_ICON = 'Matched by its icon';

/** Why it says so: an appearance match is less sure than a recognised app. */
export const MATCHED_BY_ICON_HINT =
  "HOPS didn't recognise the page itself; its icon looks like this app's icon, so check the name and icon are right";

/** The words for a page whose icon couldn't be compared (an SVG, or a picture HOPS can't read). */
export const ICON_NOT_COMPARED = "its icon couldn't be read, so it wasn't compared with HOPS's icons";

/** The words for a page whose icon couldn't be fetched (no answer, or an error answer): not "it has none". */
export const ICON_NOT_FETCHED = "its icon couldn't be fetched, so it wasn't compared with HOPS's icons";

/** The start of the server's warning for a reverse-DNS lookup it couldn't do (discovery.ReverseDNSWarning). */
export const REVERSE_DNS_WARNING = "The address's host name couldn't be looked up";

/** Where a page's own icon goes when the tile is made (said wherever it is offered). */
export const FOUND_ICON_NOTE = "the page's own icon, added to Settings › Icons › Discovered when the tile is made";

/** True for a page's own icon still to be saved to the icon library (a data:image address). */
export function isFoundIconCandidate(iconUrl: string | undefined): boolean {
  return /^data:image\//i.test(iconUrl ?? '');
}

/** The fields a lookup may fill. */
export interface LookupFields {
  name: string;
  icon: string;
  iconUrl: string;
}

/** What HOPS filled in last (so a later lookup may replace its own suggestion, never the admin's). */
export interface Suggested {
  name?: string;
  icon?: string;
  iconUrl?: string;
}

/** The address to look up, or null: an absolute http(s) address with a host. */
export function lookupTarget(url: string | undefined): { url: string; host: string } | null {
  const s = (url ?? '').trim();
  if (!s) return null;
  try {
    const u = new URL(s);
    if ((u.protocol !== 'http:' && u.protocol !== 'https:') || !u.hostname) return null;
    return { url: s, host: u.hostname.replace(/^\[|\]$/g, '') };
  } catch {
    return null;
  }
}

/**
 * A bare address typed without a scheme ("nas.example.lan", "nas.example.lan:5000/admin") with
 * https:// put in front, so it can be looked up and opened; null when it is left as typed: empty,
 * or it has a scheme (http://, ssh://, javascript: … are judged by the field's own check). A host
 * and port ("localhost:8080") looks like a scheme but isn't: everything after the first colon, up
 * to an optional /path, is digits. A scheme typed without its colon ("http//nas.example.lan") and
 * a value starting with // or \\ are left as typed too, so the field says what is wrong with them
 * (tileUrl's "A colon is missing", "Use forward slashes") instead of hiding it behind https://.
 */
export function withHttps(value: string | undefined): string | null {
  const s = (value ?? '').trim();
  if (!s) return null;
  if (/^[a-z][a-z0-9+.-]*\/\//i.test(s) || /^(\/\/|\\)/.test(s)) return null;
  if (/^[a-z][a-z0-9+.-]*:/i.test(s) && !/^[^:]*:\d+(\/.*)?$/.test(s)) return null;
  return `https://${s}`;
}

/** True when the address is one to look up and differs from the one looked up last. */
export function shouldLookUp(url: string | undefined, lastLookedUp: string): boolean {
  const t = lookupTarget(url);
  return !!t && t.url !== lastLookedUp.trim();
}

/**
 * True when a finished lookup of `lookedUp` still applies: the tile is still a link and its Address
 * still targets the same address. Otherwise its answer is dropped (the admin moved on).
 */
export function lookupStillApplies(kind: string, url: string | undefined, lookedUp: string): boolean {
  return kind === 'link' && lookupTarget(url)?.url === lookedUp;
}

const blank = (s: string | undefined) => !(s ?? '').trim();

/**
 * Applies a lookup to the dialog's fields under the overwrite rule. Returns the new fields, what was
 * filled, and what now counts as HOPS's own suggestion.
 */
export function applyLookup(
  fields: LookupFields,
  prev: Suggested | null,
  res: LookupResult
): { fields: LookupFields; filled: { name: boolean; icon: boolean }; suggested: Suggested } {
  const out = { ...fields };
  const nameIsOurs = blank(fields.name) || (prev?.name !== undefined && fields.name === prev.name);
  const hadSuggestedIcon = !!(prev && (prev.icon || prev.iconUrl));
  const iconIsOurs =
    (blank(fields.icon) && blank(fields.iconUrl)) ||
    (hadSuggestedIcon && fields.icon === (prev!.icon ?? '') && fields.iconUrl === (prev!.iconUrl ?? ''));
  const newName = res.reached ? (res.name ?? '').trim() : '';
  const newIcon = res.reached ? { icon: res.icon ?? '', iconUrl: res.iconUrl ?? '' } : null;
  const fillName = nameIsOurs && newName !== '';
  const fillIcon = iconIsOurs && !!newIcon && !!(newIcon.icon || newIcon.iconUrl);
  if (fillName) out.name = newName;
  if (fillIcon) {
    out.icon = newIcon!.icon;
    out.iconUrl = newIcon!.iconUrl;
  }
  const suggested: Suggested = {};
  if (fillName) suggested.name = newName;
  else if (prev?.name !== undefined && fields.name === prev.name) suggested.name = prev.name;
  if (fillIcon) {
    suggested.icon = out.icon;
    suggested.iconUrl = out.iconUrl;
  } else if (hadSuggestedIcon && iconIsOurs) {
    suggested.icon = prev!.icon;
    suggested.iconUrl = prev!.iconUrl;
  }
  return { fields: out, filled: { name: fillName, icon: fillIcon }, suggested };
}

/** The status line for a finished lookup. */
export function lookupMessage(res: LookupResult, filled: { name: boolean; icon: boolean }): string {
  const host = res.host;
  let msg: string;
  if (!res.reached) {
    msg = `Couldn't reach ${host} — fill in the name and icon yourself.`;
    if (res.error) msg += ` (${res.error})`;
  } else if (res.nameSource === 'app') {
    const app = res.app ?? res.name;
    if (res.iconSource === 'looks') {
      // Recognised only by how its favicon looks: said, with how sure that is.
      const what =
        filled.name && filled.icon ? `name and icon filled in from ${host}`
        : filled.name ? `name filled in from ${host}; your icon was kept`
        : filled.icon ? `icon filled in from ${host}; your name was kept`
        : `your name and icon were kept`;
      msg = `${MATCHED_BY_ICON} (${app}): ${what}. ${MATCHED_BY_ICON_HINT}`;
    } else if (filled.name && filled.icon) msg = `Name and icon filled in from ${host}`;
    else if (filled.name) msg = `Name filled in from ${host} (${app}); your icon was kept`;
    else if (filled.icon) msg = `Icon filled in from ${host} (${app}); your name was kept`;
    else msg = `${app} recognised at ${host}; your name and icon were kept`;
  } else {
    const hasIcon = !!(res.icon || res.iconUrl);
    // The icon here is a shipped icon named after a public site (photos.google.com → Google Photos),
    // or the page's own icon (saved to the icon library when the tile is made).
    const filledWhat = res.iconSource === 'page' ? `; icon: ${FOUND_ICON_NOTE}` : '; icon filled in';
    // An icon that couldn't be compared is said as that, never as "not recognised" alone.
    const notCompared =
      res.iconCheck === 'unreadable' ? `; ${ICON_NOT_COMPARED}` : res.iconCheck === 'unfetched' ? `; ${ICON_NOT_FETCHED}` : '';
    const iconPart = (filled.icon ? filledWhat : hasIcon ? '; your icon was kept' : '') + notCompared;
    if (res.nameSource === 'title') {
      msg = filled.name
        ? `Name filled in from the page title${iconPart}`
        : `Page title found ("${res.name}"); your name was kept${iconPart}`;
    } else if (res.nameSource === 'host') {
      const from = res.nameDetail ? `its host name, ${res.nameDetail}` : 'its host name';
      msg = filled.name
        ? `Reached ${host} but didn't recognise it — name filled in from ${from}${iconPart}`
        : `Reached ${host} but didn't recognise it (host name ${res.nameDetail ?? res.name})${iconPart}`;
    } else {
      // "No host name" only when HOPS could ask: a reverse lookup that failed is a warning (below), not "none".
      const couldNotAsk = !!res.warnings?.some((w) => w.startsWith(REVERSE_DNS_WARNING));
      const found = couldNotAsk ? 'found no title' : 'found no title or host name';
      msg = filled.name
        ? `Reached ${host} but didn't recognise it, and ${found} — name filled in from the address${iconPart}`
        : `Reached ${host} but didn't recognise it${iconPart}`;
    }
  }
  if (res.warnings?.length) msg += ` (Not every check could run: ${res.warnings.join('; ')})`;
  return msg;
}

/** The status line when HOPS itself could not do the lookup (the request failed). */
export function lookupFailedMessage(host: string, err: unknown): string {
  const why = err instanceof Error ? err.message : String(err);
  if (why === 'SESSION_EXPIRED') return `Couldn't look up ${host}: you are signed out. Sign in again to look it up.`;
  return `Couldn't look up ${host}: ${why}`;
}

/**
 * Add to HOPS (one lookup for every "new tile from an address" route): the lookup's answer decides
 * the name and icon, as in the tile dialog, so the same address gets the same name and icon by every
 * route. `prev` is what HOPS put in the fields last (at first the bookmark's page title): only that is
 * replaced, never what the admin typed or picked (nor their No icon). Reached, the icon is the lookup's
 * (a recognised app's, a shipped one named after a public site, or the page's own, which the bookmark's
 * page icon becomes: saved to the icon library when the tile is added), or none (the default icon).
 * Not reached: nothing changes and the line says why. The bookmark's icon is never linked to.
 */
export function settleAddLookup(
  fields: LookupFields,
  prev: LookupFields,
  res: LookupResult,
  noIcon = false
): { fields: LookupFields; suggested: LookupFields; message: string; failed: boolean } {
  if (!res.reached) {
    return {
      fields,
      suggested: prev,
      failed: true,
      message: `Couldn't look up this address: ${(res.error || `${res.host} could not be reached`).replace(/[.\s]+$/, '')}. Choose a name and icon yourself.`
    };
  }
  const out = { ...fields };
  const newName = (res.name ?? '').trim();
  const nameIsOurs = blank(fields.name) || fields.name === prev.name;
  const iconIsOurs = !noIcon && fields.icon === prev.icon && fields.iconUrl === prev.iconUrl;
  const fillName = nameIsOurs && newName !== '';
  if (fillName) out.name = newName;
  const lookedIcon = { icon: res.icon ?? '', iconUrl: res.iconUrl ?? '' };
  const hasIcon = !!(lookedIcon.icon || lookedIcon.iconUrl);
  if (iconIsOurs) {
    out.icon = lookedIcon.icon;
    out.iconUrl = lookedIcon.iconUrl;
  }
  const suggested: LookupFields = {
    name: fillName ? newName : prev.name,
    icon: iconIsOurs ? out.icon : prev.icon,
    iconUrl: iconIsOurs ? out.iconUrl : prev.iconUrl
  };
  let message = lookupMessage(res, { name: fillName, icon: iconIsOurs && hasIcon });
  if (iconIsOurs && !hasIcon) message += ". HOPS knows no icon for it and couldn't fetch one from the page, so the tile gets the default icon: choose one with Edit icon";
  return { fields: out, suggested, message, failed: false };
}

/** Add to HOPS: the line when HOPS itself could not do the lookup (the request failed). */
export function addLookupFailedMessage(err: unknown): string {
  const why = (err instanceof Error ? err.message : String(err)).replace(/[.\s]+$/, '');
  if (why === 'SESSION_EXPIRED') return "Couldn't look up this address: you are signed out. Sign in again, then click in the Address field and click outside it to look it up again, or choose a name and icon yourself.";
  return `Couldn't look up this address: ${why || errorReasonInline(undefined)}. Choose a name and icon yourself.`;
}
