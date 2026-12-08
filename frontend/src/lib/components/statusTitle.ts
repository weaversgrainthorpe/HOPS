import type { StatusInfo } from '$lib/stores/status';

/**
 * A tile badge's tooltip. The server's `detail` is plain words (status/shown.go): a lower-case
 * clause follows the badge's word ("Offline: the site didn't answer, as nothing is listening at that address"), a sentence that
 * starts with a capital stands alone ("Not checked: this tile's address isn't valid…").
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
  // A sentence of its own says why, answered or not (the look-only preview's "Not checked: … switched off.").
  if (/^[A-Z]/.test(s.detail)) return s.detail;
  return answered ? `${timed}: ${s.detail}` : timed;
}
