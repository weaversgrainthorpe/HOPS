/**
 * Whether a tile set to open Inside HOPS can be shown there: the words for HOPS's answer (POST /api/frame-check in
 * the tile dialog, and Check all links now's Inside HOPS groups). Some sites don't let other pages show them; the
 * window then stays blank, and the page can't tell, so HOPS asks the site and reads its answer. Three answers, never
 * collapsed: it opens (as far as HOPS can tell), it doesn't, or HOPS couldn't check (and why). Pure, so unit-tested.
 */
import type { FrameVerdict, LinkCheckInside } from './api';
import { countWords, formatCount } from './formatCount';
import { named } from './untitled';
import { NO_REASON_SHORT } from './errors';

/** What to do when a site won't open inside HOPS: the dialog's own choices. */
const FIX = 'choose In a new tab or In this tab';

/** A line of the tile dialog, under "When clicked, open": its words, and whether it needs the admin's attention. */
export interface FrameLine {
  text: string;
  warn: boolean;
}

export const FRAME_CHECKING = 'Checking whether this site opens inside HOPS…';

/** The dialog's line for HOPS's answer. */
export function frameLine(v: FrameVerdict): FrameLine {
  switch (v.state) {
    case 'opens':
      return { text: 'As far as HOPS can tell, this site opens inside HOPS.', warn: false };
    case 'refuses':
      return { text: `This site doesn't let other pages show it, so Inside HOPS shows a blank window. To open it, ${FIX}.`, warn: true };
  }
  return { text: `Couldn't check whether this site opens inside HOPS: ${v.reason || NO_REASON_SHORT}. If its window stays blank, ${FIX}.`, warn: true };
}

/** A failed request's reason, as a clause (signed out is said in words). */
const askWhy = (why: string) => (why === 'SESSION_EXPIRED' ? 'you are signed out. Sign in again to check it' : why.trim().replace(/\.+$/, '') || NO_REASON_SHORT);

/** The dialog's line when HOPS couldn't be asked at all (signed out, HOPS unreachable…): `why` is the plain reason. */
export function frameAskFailed(why: string): FrameLine {
  return { text: `Couldn't check whether this site opens inside HOPS: ${askWhy(why)}. If its window stays blank, ${FIX}.`, warn: true };
}

/**
 * After Save, when the dialog has closed before HOPS answered: the notice for an answer that needs attention, or ''
 * when the site opens inside HOPS.
 */
export function frameNotice(name: string, v: FrameVerdict): string {
  const tile = `"${named(name)}"`;
  const edit = 'edit the tile and set "When clicked, open" to In a new tab or In this tab';
  if (v.state === 'opens') return '';
  if (v.state === 'refuses') {
    return `${tile} won't open inside HOPS: its site doesn't let other pages show it, so its window stays blank. To fix it, ${edit}.`;
  }
  return `Couldn't check whether ${tile} opens inside HOPS: ${v.reason || NO_REASON_SHORT}. If its window stays blank, ${edit}.`;
}

/** The notice when HOPS couldn't be asked after Save. */
export function frameAskFailedNotice(name: string, why: string): string {
  return `Couldn't check whether "${named(name)}" opens inside HOPS: ${askWhy(why)}. If its window stays blank, edit the tile and set "When clicked, open" to In a new tab or In this tab.`;
}

/** Check all links now: the group of tiles whose site won't open inside HOPS, its explanation. */
export function insideRefusedText(n: number): string {
  const they = n === 1 ? 'This tile is' : 'These tiles are';
  const its = n === 1 ? 'its site doesn’t' : 'their sites don’t';
  const window = n === 1 ? 'its window stays' : 'their windows stay';
  return `${they} set to open Inside HOPS, but ${its} let other pages show ${n === 1 ? 'it' : 'them'}, so ${window} blank. Click Edit… and set "When clicked, open" to In a new tab or In this tab.`;
}

/** Check all links now: the group whose answer couldn't be read. */
export function insideUnknownText(n: number): string {
  return `HOPS couldn't tell whether ${n === 1 ? 'this tile opens' : 'these tiles open'} inside HOPS (the reason is under each). If a window stays blank, click Edit… and set "When clicked, open" to In a new tab or In this tab.`;
}

/**
 * Check all links now: one line about the tiles set to open Inside HOPS beyond the two groups: how many didn't answer
 * (they are in the list above) and, when nothing needs attention, that the rest open. '' when there are none.
 */
export function insideSummaryText(i: LinkCheckInside): string {
  const parts: string[] = [];
  const fine = i.checked - i.refused.length - i.unknown.length;
  if (fine > 0 && i.refused.length + i.unknown.length === 0) {
    parts.push(
      fine === 1
        ? 'As far as HOPS can tell, the 1 tile set to open Inside HOPS opens there.'
        : `As far as HOPS can tell, all ${formatCount(fine)} tiles set to open Inside HOPS open there.`
    );
  }
  if (i.unanswered > 0) {
    parts.push(
      `${countWords(i.unanswered, 'tile')} set to open Inside HOPS didn't answer (listed above), so HOPS couldn't check whether ${i.unanswered === 1 ? 'it opens' : 'they open'} there.`
    );
  }
  return parts.join(' ');
}

/** The click-time line in the Inside HOPS window. */
export const FRAME_BLANK_HINT = 'Blank? This site may not allow being shown inside HOPS.';
