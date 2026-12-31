import { errorReasonShort } from '#lib/utils/errors.ts';
import { DISCOVERED_PLACE } from '#lib/icons/iconManage.ts';
/**
 * The tile dialog's "fill in Name and Icon from the Address" (batch T). The server looks the address
 * up (POST /api/lookup); this module decides what the dialog does with the answer:
 *
 * - It never overwrites what the admin typed or picked. Name is filled only when it is empty or still
 *   holds HOPS's previous suggestion; the icon likewise (a recognised app's icon, or a shipped icon
 *   named after a public site such as google.com, or the page's own); when the new address's site has no icon, one HOPS
 *   put there for the address before goes, as in Add to HOPS (settleAddLookup).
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
  /** For a host name: the full DNS name it was made from ("nas.home.lan" for "nas (port 80)"). */
  nameDetail?: string;
  app?: string;
  icon?: string;
  iconUrl?: string;
  /**
   * Where the icon came from: a recognised app's, a shipped icon named after a public site, or the
   * page's own (a data: address). A page's own icon is offered as it is (foundIcon), never as a pointer: it
   * becomes one of your icons (`yours:<id>`, POST /api/icons/found) only when the tile is saved.
   */
  iconSource?: 'app' | 'site' | 'page';
  /**
   * The icon as the pointer a tile holds, as the server sends it (discovery.LookupResult.IconRef): a set icon's
   * name, a shipped icon's "app:<file>", or absent when the only icon is the page's own.
   */
  iconRef?: string;
  /**
   * Why the site's own icon isn't there (backend discovery.LookupResult.IconProblem): 'unfetched' (it
   * couldn't be fetched) or 'unreadable' (there is one, but HOPS couldn't read it). Absent when the site
   * has no icon, or its icon was read fine: "couldn't get it" is never said as "it has none".
   */
  iconProblem?: 'unfetched' | 'unreadable';
  error?: string;
  /** The address's host with its port as typed ("127.0.0.1:5000"; discovery.LookupResult.Address). */
  address?: string;
  /**
   * Not reached, but the address answered (discovery.LookupResult.Answered): it sends visitors to a place that
   * doesn't answer, or answers plain http:// where https:// was asked. `error` is then a sentence of its own,
   * never said as "Couldn't reach".
   */
  answered?: boolean;
  warnings?: string[];
}

/**
 * Said when the site's icon couldn't be got or read (LookupResult.iconProblem 'unfetched' or
 * 'unreadable') and the Icon field is empty, so the message points at the Icon section (its button says Choose an icon or Edit icon, so it names neither). Not said when an
 * icon (or No icon) is already set: there is nothing to choose. Said too when the icon HOPS had put there for another
 * address went (Filled.iconCleared).
 */
export const ICON_NONE_USABLE = 'This site has no icon HOPS can use. Pick one under Icon below.';

/** The start of the server's warning for a reverse-DNS lookup it couldn't do (discovery.ReverseDNSWarning). */
export const REVERSE_DNS_WARNING = "The address's host name couldn't be looked up";

/**
 * Said in a Discovery result's Edit… when the looked-up address's page has an icon of its own and the Icon field is
 * empty: that dialog never takes it (Add uses only the icon of the page the scan found), so it says what to do instead.
 */
export const PAGE_ICON_NOT_FOR_ROW =
  "HOPS can only use the icon of the page the scan found, not this address's own icon. Pick one under Icon below.";

/**
 * Where the dialog's lookup may put a page's own picture: `takesPageIcon` false for a Discovery result's Edit…, which
 * never offers it (its own "page" icon is the scanned page's).
 */
export interface LookupOptions {
  takesPageIcon?: boolean;
}

/** Where a page's own icon goes when the tile is saved (said wherever it is offered). */
export const FOUND_ICON_NOTE = `the page's own icon, added to ${DISCOVERED_PLACE} when the tile is saved`;

/**
 * The icon a lookup offers, as the pointer a tile holds, as the server sent it (its iconRef); '' when it offers
 * none a tile can hold (none at all, or only the page's own icon: foundIcon).
 */
export function lookupIcon(res: LookupResult): string {
  return res.reached ? (res.iconRef ?? '') : '';
}

/**
 * The page's own icon the lookup offers (a data:image address the server read from the page), or ''. It is not a
 * pointer: the dialog holds it beside the empty pointer and saves it as one of your icons when the tile is saved.
 */
export function foundIcon(res: LookupResult): string {
  if (!res.reached || lookupIcon(res) !== '' || res.iconSource !== 'page') return '';
  return /^data:image\//i.test(res.iconUrl ?? '') ? res.iconUrl! : '';
}

/** Reached, the site has an icon, but none a tile can use (not a pointer, and not a page's own picture). */
function pageIconOnly(res: LookupResult): boolean {
  return res.reached && !!(res.icon || res.iconUrl) && lookupIcon(res) === '' && foundIcon(res) === '';
}

/**
 * The fields a lookup may fill: the name, the icon pointer ('' = none chosen) and, with an empty pointer, the page's
 * own icon it offers (`found`, foundIcon; absent when none).
 */
export interface LookupFields {
  name: string;
  icon: string;
  found?: string;
}

/** What HOPS filled in last (so a later lookup may replace its own suggestion, never the admin's). */
export interface Suggested {
  name?: string;
  icon?: string;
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
 * What a lookup did to the fields. `iconCleared`: it took away the icon HOPS had put there for another address, as this
 * site was reached and has none (the line then says to pick one).
 */
interface Filled {
  name: boolean;
  icon: boolean;
  iconCleared?: true;
}

/**
 * Applies a lookup to the dialog's fields under the overwrite rule. Returns the new fields, what was
 * filled, and what now counts as HOPS's own suggestion.
 */
export function applyLookup(
  fields: LookupFields,
  prev: Suggested | null,
  res: LookupResult,
  opts: LookupOptions = {}
): { fields: LookupFields; filled: Filled; suggested: Suggested } {
  const out = { ...fields };
  const nameIsOurs = blank(fields.name) || (prev?.name !== undefined && fields.name === prev.name);
  const hadSuggestedIcon = !!prev?.icon;
  const iconIsOurs = blank(fields.icon) || (hadSuggestedIcon && fields.icon === prev!.icon);
  const newName = res.reached ? (res.name ?? '').trim() : '';
  const newIcon = lookupIcon(res);
  const newFound = opts.takesPageIcon === false ? '' : foundIcon(res);
  const fillName = nameIsOurs && newName !== '';
  const fillIcon = iconIsOurs && (newIcon !== '' || newFound !== '');
  if (fillName) out.name = newName;
  if (fillIcon) {
    out.icon = newIcon;
    if (newIcon) delete out.found;
    else out.found = newFound;
  }
  // The site was reached and has no icon: the one HOPS put there for another address isn't this site's.
  const clearIcon = res.reached && iconIsOurs && !fillIcon && (!blank(fields.icon) || !!fields.found);
  if (clearIcon) {
    out.icon = '';
    delete out.found;
  }
  const suggested: Suggested = {};
  if (fillName) suggested.name = newName;
  else if (prev?.name !== undefined && fields.name === prev.name) suggested.name = prev.name;
  if (fillIcon && newIcon) suggested.icon = out.icon;
  else if (hadSuggestedIcon && iconIsOurs && !clearIcon) suggested.icon = prev!.icon;
  return { fields: out, filled: { name: fillName, icon: fillIcon, ...(clearIcon ? { iconCleared: true } : {}) }, suggested };
}

/** The status line for a finished lookup. */
export function lookupMessage(
  res: LookupResult,
  filled: Filled & { iconSet?: boolean },
  opts: LookupOptions = {}
): string {
  const host = res.host;
  let msg: string;
  if (!res.reached && res.answered && res.error) {
    msg = `${res.error} — fill in the name and icon yourself.`;
  } else if (!res.reached) {
    msg = `Couldn't reach ${res.address || host} — fill in the name and icon yourself.`;
    if (res.error) msg += ` (${res.error})`;
  } else if (res.nameSource === 'app') {
    const app = res.app ?? res.name;
    if (filled.name && filled.icon) msg = `Name and icon filled in from ${host}`;
    else if (filled.iconCleared) {
      msg = filled.name ? `Name filled in from ${host} (${app})` : `${app} recognised at ${host}; your name was kept`;
      msg += `. ${ICON_NONE_USABLE}`;
    } else if (filled.name) msg = `Name filled in from ${host} (${app}); your icon was kept`;
    else if (filled.icon) msg = `Icon filled in from ${host} (${app}); your name was kept`;
    else msg = `${app} recognised at ${host}; your name and icon were kept`;
  } else {
    // The icon here is a shipped icon named after a public site (photos.google.com → Google Photos), or the page's
    // own icon (saved as one of your icons when the tile is saved).
    const found = foundIcon(res) !== '';
    const hasIcon = lookupIcon(res) !== '' || found;
    const filledWhat = found ? `; icon: ${FOUND_ICON_NOTE}` : '; icon filled in';
    // An icon that couldn't be got or read (or one HOPS can't use) is said as that, never as "no icon" (a
    // sentence of its own). Only when the Icon field is still empty (filled.iconSet: an icon, or No icon, is set).
    // A Discovery result's Edit… doesn't take the page's own picture: said as that, never as "kept" or "added".
    const empty = !filled.icon && !filled.iconSet;
    const notTaken = opts.takesPageIcon === false && found && lookupIcon(res) === '' && empty;
    const problem = notTaken
      ? PAGE_ICON_NOT_FOR_ROW
      : (res.iconProblem || pageIconOnly(res) || filled.iconCleared) && empty ? ICON_NONE_USABLE : '';
    const kept = !filled.icon && hasIcon && !notTaken;
    const iconPart = (filled.icon ? filledWhat : kept ? '; your icon was kept' : '') + (problem ? `. ${problem}` : '');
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
 * page icon becomes: saved as one of your icons, in Discovered, when the tile is added), or none (the default icon).
 * Not reached: nothing changes and the line says why. The bookmark's icon is never linked to.
 */
export function settleAddLookup(
  fields: LookupFields,
  prev: LookupFields,
  res: LookupResult,
  noIcon = false
): { fields: LookupFields; suggested: LookupFields; message: string; failed: boolean } {
  if (!res.reached) {
    const why = (res.error || `${res.address || res.host} could not be reached`).replace(/[.\s]+$/, '');
    return {
      fields,
      suggested: prev,
      failed: true,
      message: res.answered ? `${why}. Choose a name and icon yourself.` : `Couldn't look up this address: ${why}. Choose a name and icon yourself.`
    };
  }
  const out = { ...fields };
  const newName = (res.name ?? '').trim();
  const nameIsOurs = blank(fields.name) || fields.name === prev.name;
  const iconIsOurs = !noIcon && fields.icon === prev.icon;
  const fillName = nameIsOurs && newName !== '';
  if (fillName) out.name = newName;
  const lookedIcon = lookupIcon(res);
  const found = foundIcon(res);
  const hasIcon = lookedIcon !== '' || found !== '';
  if (iconIsOurs) {
    out.icon = lookedIcon;
    if (found) out.found = found;
    else delete out.found;
  }
  const suggested: LookupFields = {
    name: fillName ? newName : prev.name,
    icon: iconIsOurs ? out.icon : prev.icon
  };
  // An empty icon here is said by the sentence below, with where to choose one.
  let message = lookupMessage(res, { name: fillName, icon: iconIsOurs && hasIcon, iconSet: true });
  if (iconIsOurs && !hasIcon) {
    message += pageIconOnly(res)
      ? `. ${ICON_NONE_USABLE}`
      : ". HOPS knows no icon for it and couldn't fetch one from the page, so the tile gets the default icon: choose one with Edit icon";
  }
  return { fields: out, suggested, message, failed: false };
}

/** Add to HOPS: the line when HOPS itself could not do the lookup (the request failed). */
export function addLookupFailedMessage(err: unknown): string {
  const why = errorReasonShort(err);
  if (why === 'SESSION_EXPIRED') return "Couldn't look up this address: you are signed out. Sign in again, then click in the Address field and click outside it to look it up again, or choose a name and icon yourself.";
  return `Couldn't look up this address: ${why}. Choose a name and icon yourself.`;
}
