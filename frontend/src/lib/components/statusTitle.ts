import type { StatusInfo } from '#lib/stores/status.ts';
import { NOT_CHECKED_LEAD } from '#lib/generated/lists.ts';

/**
 * A tile badge's tooltip. The server's `detail` is plain words (status/shown.go): a lower-case
 * clause follows the badge's word ("Offline: the site didn't answer, as nothing is listening at that address"), a "Not
 * checked: …" sentence stands alone ("Not checked: this tile's address isn't valid…").
 */
export function statusTitle(s: StatusInfo, disabledText: string): string {
  if (s.status === 'disabled') return disabledText;
  if (s.status === 'loading') return 'Checking…';
  const base = s.status === 'up' ? 'Online' :
               s.status === 'down' ? 'Offline' :
               s.status === 'error' ? 'Answering with an error' :
               'Not checked yet';
  const timed = s.status === 'up' && s.responseTime ? `${base} (${s.responseTime} ms)` : base;
  const answered = s.status === 'up' || s.status === 'down' || s.status === 'error';
  if (!s.detail) return timed;
  // A "Not checked: …" sentence says why on its own, answered or not ("Not checked: HOPS doesn't check this tile's
  // address."); any other reason follows the badge's word, even one starting with HOPS's name (b4w B2).
  // Known by the server's own lead (status.NotCheckedLead, generated; R28), never a second copy of the words.
  if (s.detail.startsWith(NOT_CHECKED_LEAD)) return s.detail;
  return answered ? `${timed}: ${s.detail}` : timed;
}
