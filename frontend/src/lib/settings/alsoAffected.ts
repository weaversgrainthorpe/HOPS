/**
 * "Also affected": one short line in the Restart HOPS, Restore and Factory reset questions, saying who
 * else it reaches, from what HOPS already keeps (GET /api/also-affected: the other sign-ins with when
 * each was last used, and the dashboards being edited). Viewers are never tracked: the line always
 * ends with what anyone viewing a dashboard sees. Never silent: when the server can't say, the line
 * says so (the admin can still go ahead).
 *
 * Relative times use linkCheck's agoText, the one "N minutes ago" helper (Task 71 unifies the rest).
 */
import { getAlsoAffected, type AlsoAffected } from '$lib/utils/api';
import { agoText } from '$lib/utils/linkCheck';

export const VIEWERS_TEXT = 'Anyone viewing a dashboard will see it reload.';
export const UNKNOWN_TEXT = "HOPS couldn't tell who else is signed in.";

const quoted = (names: string[]) =>
  names.length <= 1 ? `"${names[0] ?? ''}"` : `${names.slice(0, -1).map((n) => `"${n}"`).join(', ')} and "${names[names.length - 1]}"`;

/** The line, in words, for what the server said (null: it couldn't say). `now` in ms. */
export function alsoAffectedText(a: AlsoAffected | null, now: number = Date.now()): string {
  if (!a) return `Also affected: ${UNKNOWN_TEXT} ${VIEWERS_TEXT}`;
  const others = a.otherSignIns ?? [];
  const n = others.length;
  const clauses: string[] = [];
  if (n > 0) {
    const ms = now - Date.parse(others[0].lastActive);
    const when = Number.isFinite(ms) ? ` (${n === 1 ? 'active' : 'one active'} ${agoText(ms)})` : '';
    clauses.push(`the admin is signed in on ${n === 1 ? '1 other browser' : `${n} other browsers`}${when}`);
  }
  const elsewhere = (a.editing ?? []).filter((e) => !e.here).map((e) => e.dashboardName || e.dashboardId);
  const here = (a.editing ?? []).filter((e) => e.here).map((e) => e.dashboardName || e.dashboardId);
  const be = (names: string[]) => (names.length === 1 ? 'is' : 'are');
  if (elsewhere.length > 0) {
    const where = n === 0 ? 'another browser' : n === 1 ? 'that browser' : 'one of them';
    clauses.push(`${quoted(elsewhere)} ${be(elsewhere)} being edited in ${where}`);
  }
  if (here.length > 0) clauses.push(`${quoted(here)} ${be(here)} being edited in this browser`);
  if (clauses.length === 0) return `Also affected: anyone viewing a dashboard will see it reload.`;
  const edited = elsewhere.length + here.length;
  const lost = edited === 0 ? '' : `; ${edited === 1 ? 'its' : 'their'} unsaved changes will be lost`;
  return `Also affected: ${clauses.join(', and ')}${lost}. ${VIEWERS_TEXT}`;
}

/** Ask the server, then the line (never throws: a failure is said in the line). */
export async function readAlsoAffected(load?: () => Promise<AlsoAffected>): Promise<string> {
  let a: AlsoAffected | null = null;
  try {
    a = await (load ?? getAlsoAffected)();
  } catch {
    a = null;
  }
  return alsoAffectedText(a);
}
